import { describe, it, expect, beforeEach, vi } from 'vitest'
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

  it('requires dry-run preview before executing sync/move/movefile', async () => {
    const store = useTransfersStore()
    const preview = {
      ticket_id: 'dry-ticket-123',
      expires_at: new Date(Date.now() + 60_000).toISOString(),
      operation: 'move' as const,
      src_fs: 'gdrive:inbox',
      dst_fs: 'gdrive:archive',
      counts: {
        transfers: 2,
        bytes: 2048,
        deletes: 0,
        deleted_dirs: 0,
        renames: 0,
        server_side_moves: 2,
        server_side_move_bytes: 2048,
      },
      stats: {} as any,
      duration_ms: 42,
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
})
