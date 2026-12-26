import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { api } from '../api/client'
import type {
  Profile,
  ProfileVersion,
  IntegrityCheckResult,
  FilterSimulationRequest,
  FilterSimulationResponse,
} from '../types/models'
import { useFSMStore } from './fsm'
import { useReviewStore } from './review'

export const useProfilesStore = defineStore('profiles', () => {
  const profiles = ref<Profile[]>([])
  const history = ref<ProfileVersion[]>([])
  const selectedProfileId = ref<string | null>(null)
  const loading = ref<boolean>(false)
  const error = ref<string | null>(null)
  const integrityModalOpen = ref<boolean>(false)
  const integrityTargetProfileId = ref<string | null>(null)
  const profileManagerOpen = ref<boolean>(false)
  const profileManagerTab = ref<'list' | 'create' | 'edit' | 'history'>('list')
  const editingProfile = ref<Profile | null>(null)
  const pendingResyncPrompt = ref<{ profileId: string; msg: string } | null>(null)

  function clearPendingResyncPrompt() {
    pendingResyncPrompt.value = null
  }

  const activeProfile = computed<Profile | null>(() => {
    if (!selectedProfileId.value && profiles.value.length > 0) {
      return profiles.value[0]
    }
    return profiles.value.find((p) => p.id === selectedProfileId.value) || null
  })

  const enabledProfiles = computed<Profile[]>(() => profiles.value.filter((p) => p.enabled && !p.archived))
  const archivedProfiles = computed<Profile[]>(() => profiles.value.filter((p) => p.archived))

  async function fetchProfiles() {
    loading.value = true
    error.value = null
    try {
      const data = await api.get('/api/profiles')
      profiles.value = Array.isArray(data) ? data : data.profiles || []
      if (!selectedProfileId.value && profiles.value.length > 0) {
        selectedProfileId.value = profiles.value[0].id
        const fsmStore = useFSMStore()
        fsmStore.setActiveProfile(profiles.value[0].id)
      }
    } catch (e: any) {
      error.value = e.message || 'Unknown error fetching profiles'
    } finally {
      loading.value = false
    }
  }

  function selectProfile(id: string) {
    selectedProfileId.value = id
    const fsmStore = useFSMStore()
    fsmStore.setActiveProfile(id)
    const reviewStore = useReviewStore()
    reviewStore.fetchActiveReview(id)
  }

  async function triggerSync(opts: { force?: boolean; dryRun?: boolean; resync?: boolean; confirmationToken?: string; profileId?: string } = {}) {
    const profileId = opts.profileId || selectedProfileId.value || 'default'
    const fsmStore = useFSMStore()
    fsmStore.transitionState(profileId, 'QUEUED', 'sync dispatch initiated')

    try {
      let action = 'start_sync'
      if (opts.dryRun) action = 'dry_run'
      else if (opts.resync) action = 'resync'
      else if (opts.force) action = 'force_sync'

      const payload: Record<string, any> = {
        action,
        profile_id: profileId,
      }
      if (opts.confirmationToken) {
        payload.ticket_id = opts.confirmationToken
        payload.confirmation_token = opts.confirmationToken
      }

      const data = await api.post('/api/action', payload)

      if (data.status === 'error') {
        fsmStore.transitionState(profileId, 'ABORTED', data.msg || data.error || 'sync failed', data.error_type)
        throw new Error(data.msg || data.error || 'Failed to trigger sync')
      }

      if (data.status === 'requires_resync') {
        fsmStore.transitionState(profileId, 'ABORTED', data.msg || 'Initial sync requires resync confirmation')
        pendingResyncPrompt.value = {
          profileId,
          msg: data.msg || `Profile "${profileId}" has never been synchronized. Initial synchronization requires --resync to establish baseline listings.`,
        }
        return data
      }

      if (data.status === 'resync_preview_required') {
        fsmStore.transitionState(profileId, 'IDLE', data.msg || 'Resync preview enqueued')
        return data
      }

      fsmStore.transitionState(profileId, 'RUNNING', 'sync job running')
      return data
    } catch (e: any) {
      fsmStore.transitionState(profileId, 'ABORTED', e.message)
      throw e
    }
  }

  async function createProfile(payload: Partial<Profile>) {
    loading.value = true
    try {
      const created = await api.post<Profile>('/api/profiles', payload)
      await fetchProfiles()
      if (created?.id) selectProfile(created.id)
      return created
    } finally {
      loading.value = false
    }
  }

  async function updateProfile(id: string, payload: Partial<Profile>) {
    loading.value = true
    try {
      const updated = await api.put<Profile>(`/api/profiles/${id}`, payload)
      await fetchProfiles()
      return updated
    } finally {
      loading.value = false
    }
  }

  async function deleteProfile(id: string) {
    loading.value = true
    try {
      await api.delete(`/api/profiles/${id}`)
      await fetchProfiles()
      if (selectedProfileId.value === id) {
        selectedProfileId.value = profiles.value[0]?.id || null
      }
    } finally {
      loading.value = false
    }
  }

  async function cloneProfile(id: string, targetId: string, name: string) {
    loading.value = true
    try {
      const cloned = await api.post<Profile>(`/api/profiles/${encodeURIComponent(id)}/clone`, {
        id: targetId,
        name,
      })
      await fetchProfiles()
      if (cloned?.id) selectProfile(cloned.id)
      return cloned
    } finally {
      loading.value = false
    }
  }

  async function rollbackProfile(id: string, version: number) {
    loading.value = true
    try {
      const rolledBack = await api.post<Profile>(`/api/profiles/${encodeURIComponent(id)}/rollback`, {
        target_version: version,
      })
      await fetchProfiles()
      return rolledBack
    } finally {
      loading.value = false
    }
  }

  async function fetchProfileHistory(id: string): Promise<ProfileVersion[]> {
    loading.value = true
    try {
      const data = await api.get<{ status: string; history: ProfileVersion[] }>(`/api/profiles/${encodeURIComponent(id)}/history`)
      history.value = data.history || []
      return history.value
    } finally {
      loading.value = false
    }
  }

  function openIntegrityModal(profileId?: string) {
    integrityTargetProfileId.value = profileId || selectedProfileId.value || profiles.value[0]?.id || null
    integrityModalOpen.value = true
  }

  function closeIntegrityModal() {
    integrityModalOpen.value = false
    integrityTargetProfileId.value = null
  }

  async function triggerIntegrityCheck(
    profileId: string,
    opts: { download?: boolean; oneWay?: boolean; force?: boolean } = {}
  ): Promise<IntegrityCheckResult> {
    return api.post<IntegrityCheckResult>(`/api/profiles/${encodeURIComponent(profileId)}/verify`, {
      download: opts.download ?? false,
      one_way: opts.oneWay ?? false,
      force: opts.force ?? false,
    })
  }

  async function fetchIntegrityStatus(profileId: string): Promise<IntegrityCheckResult> {
    return api.get<IntegrityCheckResult>(`/api/profiles/${encodeURIComponent(profileId)}/verify`)
  }

  async function simulateFilters(req: FilterSimulationRequest): Promise<FilterSimulationResponse> {
    const pId = req.profile_id || selectedProfileId.value || 'default'
    return api.post<FilterSimulationResponse>(`/api/profiles/${encodeURIComponent(pId)}/filters/simulate`, req)
  }

  async function triggerResyncPreview(
    profileId: string
  ): Promise<{ status: string; profile_id: string; msg: string }> {
    return api.post<{ status: string; profile_id: string; msg: string }>(
      `/api/profiles/${encodeURIComponent(profileId)}/resync/preview`
    )
  }

  function openProfileManager(tab: 'list' | 'create' | 'edit' | 'history' = 'list', profile: Profile | null = null) {
    profileManagerTab.value = tab
    editingProfile.value = profile
    profileManagerOpen.value = true
  }

  function closeProfileManager() {
    profileManagerOpen.value = false
    editingProfile.value = null
  }

  return {
    profiles,
    history,
    selectedProfileId,
    loading,
    error,
    integrityModalOpen,
    integrityTargetProfileId,
    profileManagerOpen,
    profileManagerTab,
    editingProfile,
    pendingResyncPrompt,
    clearPendingResyncPrompt,
    openProfileManager,
    closeProfileManager,
    activeProfile,
    enabledProfiles,
    archivedProfiles,
    fetchProfiles,
    selectProfile,
    triggerSync,
    createProfile,
    updateProfile,
    deleteProfile,
    cloneProfile,
    rollbackProfile,
    fetchProfileHistory,
    openIntegrityModal,
    closeIntegrityModal,
    triggerIntegrityCheck,
    fetchIntegrityStatus,
    simulateFilters,
    triggerResyncPreview,
  }
})
