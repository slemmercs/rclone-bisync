import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { api } from '../api/client'
import type { ReviewSession, ActionDecision, BatchReviewActionResponse } from '../types/models'
import { useFSMStore } from './fsm'

export const useReviewStore = defineStore('review', () => {
  const modalOpen = ref<boolean>(false)
  const activeTab = ref<'conflicts' | 'deletions' | 'resync'>('conflicts')
  const targetProfileId = ref<string | undefined>(undefined)
  const session = ref<ReviewSession | null>(null)
  const loading = ref<boolean>(false)
  const applying = ref<boolean>(false)
  const error = ref<string | null>(null)
  let fetchSeq = 0

  const hasActiveReview = computed<boolean>(() => {
    return !!session.value && session.value.status === 'REVIEWING'
  })

  const pendingDeletionsCount = computed<number>(() => {
    if (!session.value || !Array.isArray(session.value.deletions)) return 0
    return session.value.deletions.filter((d) => !d.resolved).length
  })

  const pendingConflictsCount = computed<number>(() => {
    if (!session.value || !Array.isArray(session.value.conflicts)) return 0
    return session.value.conflicts.filter((c) => !c.resolved).length
  })

  const allResolved = computed<boolean>(() => {
    if (!session.value) return true
    return pendingDeletionsCount.value === 0 && pendingConflictsCount.value === 0
  })

  async function fetchActiveReview(profileId?: string) {
    const seq = ++fetchSeq
    loading.value = true
    error.value = null
    const fsmStore = useFSMStore()
    const targetProfileId = profileId || fsmStore.activeProfileId
    try {
      const url = targetProfileId
        ? `/api/review/session?profile_id=${encodeURIComponent(targetProfileId)}`
        : '/api/review/session'
      const data = await api.get<any>(url)
      if (seq !== fetchSeq) return
      if (data && data.active && data.session) {
        session.value = data.session
        const sessionProfileId = data.session.profile_id || ''
        const matchesTarget = !targetProfileId
          || (sessionProfileId ? sessionProfileId === targetProfileId : targetProfileId === 'default')
        if (matchesTarget) {
          fsmStore.transitionState(sessionProfileId || targetProfileId, 'REVIEW_REQUIRED', 'active conflict review session detected')
        }
      } else {
        session.value = null
        if (targetProfileId && fsmStore.currentState === 'REVIEW_REQUIRED') {
          fsmStore.transitionState(targetProfileId, 'IDLE', 'no active review session')
        }
      }
    } catch (e: any) {
      if (seq !== fetchSeq) return
      error.value = e.message || 'Error fetching review session'
      // FINDING-FE-08: Retain existing in-memory session on transient network error
      // to preserve operator triage state. Only clear session when server explicitly returns active: false.
    } finally {
      if (seq === fetchSeq) {
        loading.value = false
      }
    }
  }

  async function stageDecision(_type: 'deletion' | 'conflict', id: string, decision: ActionDecision) {
    if (!session.value) return
    try {
      const res = await api.post<any>('/api/review/action', {
        session_id: session.value.id,
        candidate_id: id,
        decision,
      })
      if (res && res.session) {
        session.value = res.session
      }
    } catch (e: any) {
      error.value = e.message
      throw e
    }
  }

  async function applyDecisions(confirmationToken?: string) {
    if (!session.value) return
    applying.value = true
    error.value = null
    const fsmStore = useFSMStore()
    fsmStore.transitionState(fsmStore.activeProfileId, 'RESOLVING', 'applying review resolutions')

    try {
      const data = await api.post<any>('/api/review/execute', {
        session_id: session.value.id,
        confirmation_token: confirmationToken,
      })
      if (data.status === 'error') {
        fsmStore.transitionState(fsmStore.activeProfileId, 'ABORTED', data.error || 'resolution apply failed')
        throw new Error(data.error || 'Failed to apply review decisions')
      }
      fsmStore.transitionState(fsmStore.activeProfileId, 'COMPLETED', 'review resolutions applied successfully')
      session.value = null
      return data
    } catch (e: any) {
      fsmStore.transitionState(fsmStore.activeProfileId, 'ABORTED', e.message)
      throw e
    } finally {
      applying.value = false
    }
  }


  async function applyBatchRecommendations(
    minConfidence: number = 0.7,
    maxRisk: 'LOW' | 'MEDIUM' | 'HIGH' = 'MEDIUM'
  ): Promise<number> {
    if (!session.value) return 0
    loading.value = true
    error.value = null
    try {
      const res = await api.post<BatchReviewActionResponse>('/api/review/action-batch', {
        session_id: session.value.id,
        min_confidence: minConfidence,
        max_allowed_risk: maxRisk,
      })
      if (res && res.status === 'error') {
        error.value = res.error || 'Batch recommendation failed'
        throw new Error(res.error || 'Batch recommendation failed')
      }
      if (res && res.session) {
        session.value = res.session
      }
      return res?.staged_count || 0
    } catch (e: any) {
      error.value = e.message
      throw e
    } finally {
      loading.value = false
    }
  }

  async function rollbackSession(): Promise<void> {
    if (!session.value) return
    loading.value = true
    error.value = null
    try {
      await api.post('/api/review/rollback', {
        session_id: session.value.id,
      })
      session.value = null
    } catch (e: any) {
      error.value = e.message
      throw e
    } finally {
      loading.value = false
    }
  }

  async function dismissSession(sessionId?: string): Promise<void> {
    const targetSessionId = sessionId || session.value?.id
    loading.value = true
    error.value = null
    const fsmStore = useFSMStore()
    const targetProfileId = session.value?.profile_id || fsmStore.activeProfileId
    try {
      if (targetSessionId) {
        await api.post('/api/review/dismiss', {
          session_id: targetSessionId,
        })
      }
    } catch (e: any) {
      console.warn('Error dismissing review session on server:', e)
    } finally {
      session.value = null
      if (targetProfileId && fsmStore.currentState === 'REVIEW_REQUIRED') {
        fsmStore.transitionState(targetProfileId, 'IDLE', 'review session dismissed')
      }
      loading.value = false
    }
  }

  function openModal(profileId?: string, tab: 'conflicts' | 'deletions' | 'resync' = 'conflicts') {
    targetProfileId.value = profileId
    activeTab.value = tab
    modalOpen.value = true
  }

  function closeModal() {
    modalOpen.value = false
    targetProfileId.value = undefined
    const fsmStore = useFSMStore()
    if (!session.value && fsmStore.currentState === 'REVIEW_REQUIRED') {
      fsmStore.transitionState(fsmStore.activeProfileId, 'IDLE', 'modal closed without active session')
    }
  }

  if (typeof window !== 'undefined') {
    const win = window as any
    win.openReviewModal = openModal
  }

  return {
    modalOpen,
    activeTab,
    targetProfileId,
    session,
    loading,
    applying,
    error,
    hasActiveReview,
    pendingDeletionsCount,
    pendingConflictsCount,
    allResolved,
    openModal,
    closeModal,
    dismissSession,
    fetchActiveReview,
    stageDecision,
    applyDecisions,
    applyBatchRecommendations,
    rollbackSession,
  }
})
