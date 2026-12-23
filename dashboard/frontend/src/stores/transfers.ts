import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { api } from '../api/client'
import {
  isTerminalStatus,
  requiresDryRun,
  type TransferDryRunPreview,
  type TransferJob,
  type TransferRequest,
} from '../types/transfer'

export const useTransfersStore = defineStore('transfers', () => {
  const jobs = ref<TransferJob[]>([])
  const loading = ref(false)
  const submitting = ref(false)
  const dryRunning = ref(false)
  const error = ref<string | null>(null)
  const isDockOpen = ref(false)

  const pendingRequest = ref<TransferRequest | null>(null)
  const dryRunPreview = ref<TransferDryRunPreview | null>(null)
  const isPreviewModalOpen = ref(false)
  const cancellingIds = ref<Record<string, boolean>>({})

  let pollTimer: ReturnType<typeof setInterval> | null = null
  let fetchSeq = 0

  const activeJobs = computed(() => jobs.value.filter((j) => !isTerminalStatus(j.status)))
  const activeCount = computed(() => activeJobs.value.length)
  const deferredCount = computed(
    () => jobs.value.filter((j) => j.status === 'waiting_for_sync').length
  )

  function isCancelling(id: string): boolean {
    return Boolean(cancellingIds.value[id])
  }

  async function fetchJobs(limit = 50) {
    const seq = ++fetchSeq
    loading.value = true
    try {
      const resp = await api.get<{ jobs: TransferJob[] }>(`/api/transfers?limit=${limit}`)
      if (seq !== fetchSeq) return
      jobs.value = resp?.jobs ?? []
      error.value = null
    } catch (e: any) {
      if (seq !== fetchSeq) return
      error.value = e?.message || 'Failed to fetch transfers'
      if (e?.status === 401 || e?.status === 403) {
        stopPolling()
      }
    } finally {
      if (seq === fetchSeq) {
        loading.value = false
      }
    }
  }

  async function startTransfer(req: TransferRequest): Promise<TransferJob | null> {
    error.value = null
    if (requiresDryRun(req.operation) && !req.ticket_id) {
      dryRunning.value = true
      try {
        const preview = await api.post<TransferDryRunPreview>('/api/transfers/dry-run', req)
        pendingRequest.value = { ...req }
        dryRunPreview.value = preview
        isPreviewModalOpen.value = true
        return null
      } catch (e: any) {
        error.value = e?.message || 'Dry-run preview failed'
        throw e
      } finally {
        dryRunning.value = false
      }
    }
    return submitJob(req)
  }

  async function confirmDryRun(): Promise<TransferJob> {
    if (submitting.value) {
      throw new Error('Transfer submission already in progress')
    }
    if (!pendingRequest.value || !dryRunPreview.value?.ticket_id) {
      throw new Error('No dry-run preview available to confirm')
    }
    const req: TransferRequest = {
      ...pendingRequest.value,
      ticket_id: dryRunPreview.value.ticket_id,
    }
    const job = await submitJob(req)
    clearPreview()
    return job
  }

  async function submitJob(req: TransferRequest): Promise<TransferJob> {
    if (submitting.value) {
      throw new Error('Transfer submission already in progress')
    }
    submitting.value = true
    error.value = null
    try {
      const job = await api.post<TransferJob>('/api/transfers', req)
      await fetchJobs()
      return job
    } catch (e: any) {
      error.value = e?.message || 'Failed to submit transfer'
      throw e
    } finally {
      submitting.value = false
    }
  }

  async function cancelJob(id: string): Promise<TransferJob | null> {
    if (cancellingIds.value[id]) {
      return null
    }
    cancellingIds.value = { ...cancellingIds.value, [id]: true }
    error.value = null
    try {
      const job = await api.post<TransferJob>(`/api/transfers/${encodeURIComponent(id)}/cancel`)
      await fetchJobs()
      return job
    } catch (e: any) {
      error.value = e?.message || `Failed to cancel transfer ${id}`
      throw e
    } finally {
      const next = { ...cancellingIds.value }
      delete next[id]
      cancellingIds.value = next
    }
  }

  function clearPreview() {
    isPreviewModalOpen.value = false
    dryRunPreview.value = null
    pendingRequest.value = null
    error.value = null
  }

  function openDock() {
    isDockOpen.value = true
    void fetchJobs()
  }

  function closeDock() {
    isDockOpen.value = false
  }

  function startPolling(intervalMs = 3000) {
    stopPolling()
    void fetchJobs()
    pollTimer = setInterval(() => {
      if (loading.value) return
      if (typeof document !== 'undefined' && document.hidden) return
      void fetchJobs()
    }, intervalMs)
  }

  function stopPolling() {
    if (pollTimer !== null) {
      clearInterval(pollTimer)
      pollTimer = null
    }
  }

  return {
    jobs,
    loading,
    submitting,
    dryRunning,
    error,
    isDockOpen,
    pendingRequest,
    dryRunPreview,
    isPreviewModalOpen,
    activeJobs,
    activeCount,
    deferredCount,
    isCancelling,
    fetchJobs,
    startTransfer,
    confirmDryRun,
    cancelJob,
    clearPreview,
    openDock,
    closeDock,
    startPolling,
    stopPolling,
  }
})
