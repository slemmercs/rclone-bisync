import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useReviewStore } from './review'
import { api } from '../api/client'

describe('useReviewStore (FINDING-FE-08)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.restoreAllMocks()
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('retains in-memory review session when fetchActiveReview encounters a transient network error', async () => {
    const reviewStore = useReviewStore()

    // 1. Arrange: Staged review session active in memory
    const existingSession = {
      id: 'session-xyz-123',
      profile_id: 'prod-sync',
      status: 'REVIEWING',
      created_at: '2026-12-18T10:00:00Z',
      conflicts: [
        {
          id: 'conf-1',
          path: 'important-doc.pdf',
          resolved: false,
        },
      ],
      deletions: [],
    }
    reviewStore.session = existingSession as any

    // 2. Act: Transient network error (e.g. 504 Gateway Timeout or connection drop)
    vi.spyOn(api, 'get').mockRejectedValueOnce(new Error('504 Gateway Timeout'))

    await reviewStore.fetchActiveReview('prod-sync')

    // 3. Assert: Existing session state MUST be retained, not wiped to null
    expect(reviewStore.error).toBe('504 Gateway Timeout')
    expect(reviewStore.session).not.toBeNull()
    expect(reviewStore.session?.id).toBe('session-xyz-123')
    expect(reviewStore.session?.conflicts).toHaveLength(1)
  })

  it('clears session when backend explicitly responds that active is false', async () => {
    const reviewStore = useReviewStore()
    reviewStore.session = {
      id: 'session-xyz-123',
      profile_id: 'prod-sync',
      status: 'REVIEWING',
    } as any

    vi.spyOn(api, 'get').mockResolvedValueOnce({
      active: false,
      session: null,
    })

    await reviewStore.fetchActiveReview('prod-sync')

    expect(reviewStore.error).toBeNull()
    expect(reviewStore.session).toBeNull()
  })

  it('dismissSession calls /api/review/dismiss, clears session, and transitions fsmStore to IDLE (FINDING-FE-26)', async () => {
    const reviewStore = useReviewStore()
    const { useFSMStore } = await import('./fsm')
    const fsmStore = useFSMStore()

    fsmStore.setActiveProfile('prod-sync')
    fsmStore.transitionState('prod-sync', 'REVIEW_REQUIRED', 'safety check tripped')

    reviewStore.session = {
      id: 'sess-to-dismiss-1',
      profile_id: 'prod-sync',
      status: 'REVIEWING',
    } as any

    const postSpy = vi.spyOn(api, 'post').mockResolvedValueOnce({
      status: 'success',
      msg: 'Review session dismissed',
    })

    await reviewStore.dismissSession('sess-to-dismiss-1')

    expect(postSpy).toHaveBeenCalledWith('/api/review/dismiss', {
      session_id: 'sess-to-dismiss-1',
    })
    expect(reviewStore.session).toBeNull()
    expect(fsmStore.currentState).toBe('IDLE')
  })

  it('dismissSession gracefully clears local state and transitions fsmStore even on server error', async () => {
    const reviewStore = useReviewStore()
    const { useFSMStore } = await import('./fsm')
    const fsmStore = useFSMStore()

    fsmStore.setActiveProfile('prod-sync')
    fsmStore.transitionState('prod-sync', 'REVIEW_REQUIRED', 'safety check tripped')

    reviewStore.session = {
      id: 'sess-to-dismiss-2',
      profile_id: 'prod-sync',
      status: 'REVIEWING',
    } as any

    vi.spyOn(api, 'post').mockRejectedValueOnce(new Error('Server unavailable'))

    await reviewStore.dismissSession('sess-to-dismiss-2')

    expect(reviewStore.session).toBeNull()
    expect(fsmStore.currentState).toBe('IDLE')
  })

  it('ignores stale out-of-order fetchActiveReview responses', async () => {
    const reviewStore = useReviewStore()
    let resolveFirst!: (val: any) => void
    let resolveSecond!: (val: any) => void

    vi.spyOn(api, 'get')
      .mockImplementationOnce(() => new Promise((r) => { resolveFirst = r }))
      .mockImplementationOnce(() => new Promise((r) => { resolveSecond = r }))

    const first = reviewStore.fetchActiveReview('prof_sandbox')
    const second = reviewStore.fetchActiveReview('prof_backup')

    resolveSecond({ active: false, session: null })
    await second
    expect(reviewStore.session).toBeNull()

    resolveFirst({
      active: true,
      session: { id: 'stale-sess', profile_id: 'prof_sandbox', status: 'REVIEWING' },
    })
    await first

    expect(reviewStore.session).toBeNull()
  })
})
