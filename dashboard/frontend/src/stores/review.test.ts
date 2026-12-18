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
})
