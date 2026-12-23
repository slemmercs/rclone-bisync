import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useTransfersStore } from './transfers'
import { api } from '../api/client'

vi.mock('../api/client', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
  },
}))

describe('useTransfersStore', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('requires dry-run preview using Go schema fields before executing sync/move/movefile', async () => {
    const store = useTransfersStore()
    const preview = {
      ticket_id: 'dry-ticket-123',
      expires_at: new Date(Date.now() + 60_000).toISOString(),
      operation: 'move' as const,
      src_fs: 'gdrive:inbox',
      dst_fs: 'gdrive:archive',
      counts: {
        total_transfers: 2,
        total_bytes: 2048,
        deletes: 0,
        deleted_dirs: 0,
        renames: 0,
        server_side_moves: 2,
        listed: 2,
      },
      stats: {} as any,
    }
    vi.mocked(api.post).mockResolvedValueOnce(preview)

    const res = await store.startTransfer({
      operation: 'move',
      src_fs: 'gdrive:inbox',
      dst_fs: 'gdrive:archive',
    })

    expect(res).toBeNull()
    expect(api.post).toHaveBeenCalledWith('/api/transfers/dry-run', {
      operation: 'move',
      src_fs: 'gdrive:inbox',
      dst_fs: 'gdrive:archive',
    })
    expect(store.isPreviewModalOpen).toBe(true)
    expect(store.dryRunPreview?.ticket_id).toBe('dry-ticket-123')

    const createdJob = { id: 'xfer-1', operation: 'move', status: 'running', stats: {} }
    vi.mocked(api.post).mockResolvedValueOnce(createdJob)
    vi.mocked(api.get).mockResolvedValueOnce({ jobs: [createdJob] })

    await store.confirmDryRun()
    expect(api.post).toHaveBeenCalledWith('/api/transfers', {
      operation: 'move',
      src_fs: 'gdrive:inbox',
      dst_fs: 'gdrive:archive',
      ticket_id: 'dry-ticket-123',
    })
    expect(store.isPreviewModalOpen).toBe(false)
    expect(store.jobs).toHaveLength(1)
  })

  it('submits copy directly without dry-run and supports cancel', async () => {
    const store = useTransfersStore()
    const createdJob = { id: 'xfer-2', operation: 'copy', status: 'running', stats: {} }
    vi.mocked(api.post).mockResolvedValueOnce(createdJob)
    vi.mocked(api.get).mockResolvedValueOnce({ jobs: [createdJob] })

    await store.startTransfer({
      operation: 'copy',
      src_fs: 'local:/a',
      dst_fs: 'gdrive:b',
    })
    expect(api.post).toHaveBeenCalledWith('/api/transfers', {
      operation: 'copy',
      src_fs: 'local:/a',
      dst_fs: 'gdrive:b',
    })

    vi.mocked(api.post).mockResolvedValueOnce({ ...createdJob, status: 'cancelled' })
    vi.mocked(api.get).mockResolvedValueOnce({ jobs: [{ ...createdJob, status: 'cancelled' }] })
    await store.cancelJob('xfer-2')
    expect(api.post).toHaveBeenCalledWith('/api/transfers/xfer-2/cancel')
    expect(store.activeCount).toBe(0)
  })

  it('ignores stale out-of-order fetchJobs responses', async () => {
    const store = useTransfersStore()
    let resolveFirst!: (val: any) => void
    let resolveSecond!: (val: any) => void
    vi.mocked(api.get)
      .mockImplementationOnce(() => new Promise((r) => { resolveFirst = r }))
      .mockImplementationOnce(() => new Promise((r) => { resolveSecond = r }))

    const p1 = store.fetchJobs()
    const p2 = store.fetchJobs()

    resolveSecond({ jobs: [{ id: 'xfer-new', status: 'cancelled', operation: 'copy', stats: {} }] })
    await p2
    expect(store.jobs[0].id).toBe('xfer-new')

    resolveFirst({ jobs: [{ id: 'xfer-stale', status: 'running', operation: 'copy', stats: {} }] })
    await p1
    expect(store.jobs[0].id).toBe('xfer-new')
    expect(store.jobs[0].status).toBe('cancelled')
  })

  it('deduplicates concurrent cancelJob calls for the same job id', async () => {
    const store = useTransfersStore()
    let resolveCancel!: (val: any) => void
    vi.mocked(api.post).mockImplementationOnce(() => new Promise((r) => { resolveCancel = r }))
    vi.mocked(api.get).mockResolvedValueOnce({ jobs: [{ id: 'xfer-1', status: 'cancelled', operation: 'copy', stats: {} }] })

    const first = store.cancelJob('xfer-1')
    expect(store.isCancelling('xfer-1')).toBe(true)
    const second = await store.cancelJob('xfer-1')
    expect(second).toBeNull()
    expect(api.post).toHaveBeenCalledTimes(1)

    resolveCancel({ id: 'xfer-1', status: 'cancelled' })
    await first
    expect(store.isCancelling('xfer-1')).toBe(false)
  })

  it('clears stale error when clearPreview is called', () => {
    const store = useTransfersStore()
    store.error = 'expired ticket'
    store.isPreviewModalOpen = true
    store.clearPreview()
    expect(store.error).toBeNull()
    expect(store.isPreviewModalOpen).toBe(false)
  })

  it('starts and stops polling cleanly', async () => {
    vi.useFakeTimers()
    vi.mocked(api.get).mockResolvedValue({ jobs: [] })
    const store = useTransfersStore()
    store.startPolling(1000)
    expect(api.get).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1000)
    expect(api.get).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(2000)
    expect(api.get).toHaveBeenCalledTimes(4)
    store.stopPolling()
    await vi.advanceTimersByTimeAsync(3000)
    expect(api.get).toHaveBeenCalledTimes(4)
  })

  it('skips overlapping poll ticks while a fetch is in flight', async () => {
    vi.useFakeTimers()
    let resolveFirst!: (val: any) => void
    vi.mocked(api.get).mockImplementationOnce(
      () => new Promise((resolve) => { resolveFirst = resolve })
    )
    const store = useTransfersStore()
    store.startPolling(1000)
    expect(api.get).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(3000)
    expect(api.get).toHaveBeenCalledTimes(1)
    resolveFirst({ jobs: [] })
    await Promise.resolve()
    store.stopPolling()
  })

  it.each([401, 403])('stops polling on %i response', async (status) => {
    vi.useFakeTimers()
    vi.mocked(api.get).mockRejectedValue({ status, message: `HTTP ${status}` })
    const store = useTransfersStore()
    store.startPolling(1000)
    await Promise.resolve()
    await Promise.resolve()
    expect(api.get).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(3000)
    expect(api.get).toHaveBeenCalledTimes(1)
  })

  it('rejects duplicate concurrent confirmDryRun submissions', async () => {
    let resolvePost!: (val: any) => void
    vi.mocked(api.post).mockImplementationOnce(
      () => new Promise((resolve) => { resolvePost = resolve })
    )
    vi.mocked(api.get).mockResolvedValue({ jobs: [] })
    const store = useTransfersStore()
    store.pendingRequest = { operation: 'sync', src_fs: '/a', dst_fs: 'remote:b' }
    store.dryRunPreview = {
      ticket_id: 'tok-1',
      expires_at: '2026-12-23T00:00:00Z',
      operation: 'sync',
      src_fs: '/a',
      dst_fs: 'remote:b',
      counts: { total_bytes: 0, total_transfers: 0, deletes: 0, deleted_dirs: 0, renames: 0, server_side_moves: 0, listed: 0 },
      stats: { bytes: 0, total_bytes: 0, transfers: 0, total_transfers: 0, checks: 0, total_checks: 0, deletes: 0, deleted_dirs: 0, listed: 0, renames: 0, server_side_copies: 0, server_side_moves: 0, server_side_move_bytes: 0, errors: 0, fatal_error: false, retry_error: false, speed: 0 },
    }
    const first = store.confirmDryRun()
    await expect(store.confirmDryRun()).rejects.toThrow(/already in progress/i)
    expect(api.post).toHaveBeenCalledTimes(1)
    resolvePost({ id: 'xfer-1', status: 'running' })
    await first
  })
})
