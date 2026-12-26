<script setup lang="ts">
import { ref, computed, watch, onBeforeUnmount } from 'vue'
import Dialog from 'primevue/dialog'
import { useReviewStore } from '../stores/review'
import { useTelemetryStore } from '../stores/telemetry'
import { useProfilesStore } from '../stores/profiles'
import { useFSMStore } from '../stores/fsm'
import { useLogsStore } from '../stores/logs'
import { useAuditStore } from '../stores/audit'
import { useExplorerStore } from '../stores/explorer'
import { useToastNotification } from '../composables/useToastNotification'
import { formatBytes } from '../composables/useFormatters'
import ModalCompare from './ModalCompare.vue'
import ModalFilePreview from './ModalFilePreview.vue'
import {
  formatConflictModTime,
  formatShortHash,
  formatSuggestedAction,
  getHashDelta,
  getLargerSide,
  getNewerSide,
  joinRemotePath,
  normalizeProfileRemote,
} from '../utils/conflict-metadata'
import type { ActionDecision, ConflictCandidate, DeletionCandidate } from '../types/models'
import type { FileCompareResponse, FilePreviewResponse } from '../types/explorer'

const props = defineProps<{
  visible: boolean
  initialTab?: 'conflicts' | 'deletions' | 'resync'
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'dismiss'): void
}>()

const reviewStore = useReviewStore()
const telemetryStore = useTelemetryStore()
const logsStore = useLogsStore()
const auditStore = useAuditStore()
const profilesStore = useProfilesStore()
const fsmStore = useFSMStore()
const explorerStore = useExplorerStore()
const toast = useToastNotification()

// Inline compare & preview modal state (non-destructive; never clears staged selections)
interface CachedConflictHashes {
  localHash?: string
  remoteHash?: string
  algorithm?: string
  matches?: boolean
}
const compareModalVisible = ref<boolean>(false)
const compareLoading = ref<boolean>(false)
const compareError = ref<string | null>(null)
const compareData = ref<FileCompareResponse | null>(null)
const conflictHashes = ref<Record<string, CachedConflictHashes>>({})
let compareSeq = 0

const previewModalVisible = ref<boolean>(false)
const previewLoading = ref<boolean>(false)
const previewError = ref<string | null>(null)
const previewData = ref<FilePreviewResponse | null>(null)
const previewProfileId = ref<string | undefined>(undefined)
let previewSeq = 0

function resolveConflictProfileContext(c: ConflictCandidate) {
  const profileId = c.profile_id || session.value?.profile_id || reviewStore.targetProfileId || profilesStore.selectedProfileId || undefined
  const profile = profileId ? profilesStore.profiles.find((p) => p.id === profileId) : undefined
  const remote = normalizeProfileRemote(profile?.remote)
  const remotePath = joinRemotePath(profile?.remote_path, c.path)
  return { profileId, remote, remotePath }
}

async function openCompareModal(c: ConflictCandidate) {
  const { profileId, remote, remotePath } = resolveConflictProfileContext(c)
  if (!remote || !remotePath) {
    toast.warn('Remote endpoint or path is unavailable for this conflict profile.', 'Compare Unavailable')
    return
  }
  const reqId = ++compareSeq
  compareModalVisible.value = true
  compareLoading.value = true
  compareError.value = null
  compareData.value = null
  try {
    const res = await explorerStore.compareFiles([
      { remote: 'local', path: c.path, profile_id: profileId },
      { remote, path: remotePath, profile_id: profileId },
    ], profileId)
    if (isUnmounted || reqId !== compareSeq) return
    if (res.status === 'error') {
      compareError.value = res.error || 'Checksum comparison failed'
      return
    }
    compareData.value = res
    const localItem = res.items?.find((item) => item.remote === 'local')
    const remoteItem = res.items?.find((item) => item.remote !== 'local')
    conflictHashes.value = {
      ...conflictHashes.value,
      [c.id]: {
        localHash: localItem?.primary_hash || undefined,
        remoteHash: remoteItem?.primary_hash || undefined,
        algorithm: res.algorithm,
        matches: res.matches,
      },
    }
  } catch (err: any) {
    if (!isUnmounted && reqId === compareSeq) {
      compareError.value = err?.message || 'Checksum comparison failed'
    }
  } finally {
    if (!isUnmounted && reqId === compareSeq) {
      compareLoading.value = false
    }
  }
}

async function openPreviewModal(c: ConflictCandidate, side: 'local' | 'remote') {
  const { profileId, remote, remotePath } = resolveConflictProfileContext(c)
  const targetRemote = side === 'local' ? 'local' : remote
  const targetPath = side === 'local' ? c.path : remotePath
  if (!targetRemote || !targetPath) {
    toast.warn('Remote endpoint or path is unavailable for this conflict profile.', 'Preview Unavailable')
    return
  }
  const reqId = ++previewSeq
  previewProfileId.value = profileId
  previewModalVisible.value = true
  previewLoading.value = true
  previewError.value = null
  previewData.value = null
  try {
    const res = await explorerStore.previewFile(targetRemote, targetPath, profileId)
    if (isUnmounted || reqId !== previewSeq) return
    previewData.value = res
  } catch (err: any) {
    if (!isUnmounted && reqId === previewSeq) {
      previewError.value = err?.message || 'Failed to load file preview'
    }
  } finally {
    if (!isUnmounted && reqId === previewSeq) {
      previewLoading.value = false
    }
  }
}

const activeTab = ref<'conflicts' | 'deletions' | 'resync'>(props.initialTab || 'conflicts')
const searchQuery = ref<string>('')
const confirmingExecution = ref<boolean>(false)
const authorizingForce = ref<boolean>(false)
const showRollbackConfirm = ref<boolean>(false)
const rollingBack = ref<boolean>(false)

// Multi-select tracking per tab
const selectedConflictIds = ref<Set<string>>(new Set())
const selectedDeletionIds = ref<Set<string>>(new Set())
const selectedResyncIds = ref<Set<string>>(new Set())

// Poll while awaiting async resync dry-run preview token
let resyncPollTimer: ReturnType<typeof setInterval> | null = null
let resyncPollAttempts = 0
let pollInFlight = false
let isUnmounted = false
const MAX_RESYNC_POLL_ATTEMPTS = 20 // 30s at 1.5s interval
const awaitingResyncPreview = ref<boolean>(false)
const resyncPollTimedOut = ref<boolean>(false)
const retryingResyncPreview = ref<boolean>(false)

function stopResyncPolling(timedOut = false) {
  if (resyncPollTimer !== null) {
    clearInterval(resyncPollTimer)
    resyncPollTimer = null
  }
  awaitingResyncPreview.value = false
  resyncPollTimedOut.value = timedOut
}

function startResyncPolling() {
  if (resyncPollTimer !== null || isUnmounted || !props.visible) return
  resyncPollAttempts = 0
  resyncPollTimedOut.value = false
  awaitingResyncPreview.value = true
  resyncPollTimer = setInterval(async () => {
    if (isUnmounted || !props.visible || resyncConfirmationToken.value) {
      stopResyncPolling(false)
      return
    }
    if (pollInFlight) return
    resyncPollAttempts++
    if (resyncPollAttempts >= MAX_RESYNC_POLL_ATTEMPTS) {
      stopResyncPolling(true)
      return
    }
    pollInFlight = true
    try {
      await Promise.all([
        reviewStore.fetchActiveReview(reviewStore.targetProfileId),
        telemetryStore.fetchPendingDeletions(),
      ])
    } finally {
      pollInFlight = false
    }
  }, 1500)
}

async function retryResyncPreview() {
  if (retryingResyncPreview.value) return
  const targetProfileId = reviewStore.targetProfileId || profilesStore.selectedProfileId
  if (!targetProfileId) {
    toast.error('No profile selected for resync preview.', 'Resync Preview Error')
    return
  }
  retryingResyncPreview.value = true
  try {
    await profilesStore.triggerResyncPreview(targetProfileId)
    if (isUnmounted || !props.visible) return
    startResyncPolling()
  } catch (err: any) {
    if (!isUnmounted) {
      toast.error(err?.message || 'Failed to enqueue --resync dry-run preview', 'Resync Preview Error')
    }
  } finally {
    retryingResyncPreview.value = false
  }
}

onBeforeUnmount(() => {
  isUnmounted = true
  stopResyncPolling()
})

watch(
  () => props.initialTab,
  (tab) => {
    if (tab) activeTab.value = tab
  },
  { immediate: true }
)

watch(
  () => props.visible,
  async (val) => {
    if (val) {
      confirmingExecution.value = false
      searchQuery.value = ''
      selectedConflictIds.value.clear()
      selectedDeletionIds.value.clear()
      selectedResyncIds.value.clear()
      conflictHashes.value = {}
      await Promise.all([
        reviewStore.fetchActiveReview(reviewStore.targetProfileId),
        telemetryStore.fetchPendingDeletions(),
      ])

      if (props.initialTab) {
        activeTab.value = props.initialTab
      } else if (isResyncBaseline.value) {
        activeTab.value = 'resync'
      } else if (normalConflicts.value.length > 0) {
        activeTab.value = 'conflicts'
      } else if (normalDeletions.value.length > 0 || (telemetryStore.pendingDeletions?.total_count || 0) > 0) {
        activeTab.value = 'deletions'
      }
    } else {
      stopResyncPolling()
    }
  }
)

const session = computed(() => reviewStore.session)

watch(
  () => session.value?.id,
  () => {
    conflictHashes.value = {}
  }
)

const isResyncBaseline = computed(() => {
  return session.value?.condition === 'RESYNC_BASELINE' || telemetryStore.pendingDeletions?.condition === 'RESYNC_BASELINE'
})

const resyncConfirmationToken = computed<string | undefined>(() => {
  const fromPending = telemetryStore.pendingDeletions?.condition === 'RESYNC_BASELINE'
    ? (telemetryStore.pendingDeletions?.ticket_id || telemetryStore.pendingDeletions?.confirmation_token)
    : undefined
  return fromPending || session.value?.resync_confirmation_token
})

const resyncZeroDelta = computed<boolean>(() => {
  return telemetryStore.pendingDeletions?.condition === 'RESYNC_BASELINE' && telemetryStore.pendingDeletions?.zero_delta === true
})

watch(
  [() => props.visible, activeTab, isResyncBaseline, resyncConfirmationToken],
  ([visible, tab, resync, token]) => {
    if (visible && (tab === 'resync' || resync) && !token) {
      startResyncPolling()
    } else {
      stopResyncPolling()
    }
  },
  { immediate: true }
)

// Normal conflicts
const normalConflicts = computed<ConflictCandidate[]>(() => {
  if (isResyncBaseline.value) return []
  return (session.value?.conflicts || []).filter((c) => c.condition !== 'RESYNC_BASELINE')
})

// Normal deletions
const normalDeletions = computed<DeletionCandidate[]>(() => {
  if (isResyncBaseline.value) return []
  return (session.value?.deletions || []).filter((d) => d.condition !== 'RESYNC_BASELINE')
})

// Resync items
const resyncItems = computed<Array<{ id: string; name: string; path: string; type: 'conflict' | 'deletion'; decision?: ActionDecision; size?: number; recommendation?: any; isSynthetic?: boolean }>>(() => {
  const list: Array<{ id: string; name: string; path: string; type: 'conflict' | 'deletion'; decision?: ActionDecision; size?: number; recommendation?: any; isSynthetic?: boolean }> = []
  for (const c of session.value?.conflicts || []) {
    if (isResyncBaseline.value || c.condition === 'RESYNC_BASELINE') {
      list.push({ id: c.id, name: c.name || c.path, path: c.path, type: 'conflict', decision: c.decision, size: c.local_size || c.remote_size, recommendation: c.recommendation, isSynthetic: false })
    }
  }
  for (const d of session.value?.deletions || []) {
    if (isResyncBaseline.value || d.condition === 'RESYNC_BASELINE') {
      list.push({ id: d.id, name: d.name || d.path, path: d.path, type: 'deletion', decision: d.decision, size: d.size, recommendation: d.recommendation, isSynthetic: false })
    }
  }

  if (list.length === 0 && telemetryStore.pendingDeletions?.files) {
    const seen = new Set<string>()
    for (let i = 0; i < telemetryStore.pendingDeletions.files.length; i++) {
      const f = telemetryStore.pendingDeletions.files[i]?.trim()
      if (!f || seen.has(f)) continue
      seen.add(f)
      list.push({
        id: `resync-file-${seen.size - 1}`,
        name: f,
        path: f,
        type: 'conflict',
        isSynthetic: true,
      })
    }
  }
  return list
})

const hasSyntheticResync = computed<boolean>(() => {
  return resyncItems.value.some((r) => r.isSynthetic)
})

// Search filtered lists
const filteredConflicts = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return normalConflicts.value
  return normalConflicts.value.filter((c) => (c.path && c.path.toLowerCase().includes(q)) || (c.name && c.name.toLowerCase().includes(q)))
})

const filteredDeletions = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return normalDeletions.value
  return normalDeletions.value.filter((d) => (d.path && d.path.toLowerCase().includes(q)) || (d.name && d.name.toLowerCase().includes(q)))
})

const filteredRawDeletions = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const files = telemetryStore.pendingDeletions?.files || []
  if (!q) return files
  return files.filter((f) => f.toLowerCase().includes(q))
})

const filteredResyncItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return resyncItems.value
  return resyncItems.value.filter((item) => (item.path && item.path.toLowerCase().includes(q)) || (item.name && item.name.toLowerCase().includes(q)))
})

// Counts
const conflictsCount = computed(() => normalConflicts.value.length)
const deletionsCount = computed(() => normalDeletions.value.length || (telemetryStore.pendingDeletions?.total_count || 0))
const resyncCount = computed(() => resyncItems.value.length)

const stagedCount = computed(() => {
  const cCount = (session.value?.conflicts || []).filter((c) => !!c.decision).length
  const dCount = (session.value?.deletions || []).filter((d) => !!d.decision).length
  return cCount + dCount
})

const canRollback = computed<boolean>(() => {
  if (!session.value) return false
  const status = (session.value.status || '').toUpperCase()
  const hasWal = Array.isArray((session.value as any).wal_actions) && (session.value as any).wal_actions.length > 0
  return status === 'APPLIED' || status === 'RESOLVED' || hasWal
})

// Multi-select helpers
function toggleSelect(set: Set<string>, id: string) {
  if (set.has(id)) {
    set.delete(id)
  } else {
    set.add(id)
  }
}

function toggleSelectAllConflicts() {
  if (selectedConflictIds.value.size === filteredConflicts.value.length) {
    selectedConflictIds.value.clear()
  } else {
    selectedConflictIds.value = new Set(filteredConflicts.value.map((c) => c.id))
  }
}

function toggleSelectAllDeletions() {
  if (selectedDeletionIds.value.size === filteredDeletions.value.length) {
    selectedDeletionIds.value.clear()
  } else {
    selectedDeletionIds.value = new Set(filteredDeletions.value.map((d) => d.id))
  }
}

function toggleSelectAllResync() {
  if (selectedResyncIds.value.size === filteredResyncItems.value.length) {
    selectedResyncIds.value.clear()
  } else {
    selectedResyncIds.value = new Set(filteredResyncItems.value.map((r) => r.id))
  }
}

async function stageCandidateDecision(type: 'deletion' | 'conflict', id: string, decision: ActionDecision) {
  if (id.startsWith('resync-file-') || !session.value) {
    toast.warn('Cannot stage decisions on preview items without an active server review session.', 'Session Required')
    return
  }
  await reviewStore.stageDecision(type, id, decision)
}

async function batchDecideConflicts(decision: ActionDecision) {
  const targets = selectedConflictIds.value.size > 0
    ? normalConflicts.value.filter((c) => selectedConflictIds.value.has(c.id))
    : normalConflicts.value

  for (const c of targets) {
    await reviewStore.stageDecision('conflict', c.id, decision)
  }
  selectedConflictIds.value.clear()
}

async function batchDecideDeletions(decision: ActionDecision) {
  const targets = selectedDeletionIds.value.size > 0
    ? normalDeletions.value.filter((d) => selectedDeletionIds.value.has(d.id))
    : normalDeletions.value

  for (const d of targets) {
    await reviewStore.stageDecision('deletion', d.id, decision)
  }
  selectedDeletionIds.value.clear()
}

async function batchDecideResync(decision: ActionDecision) {
  if (!session.value || hasSyntheticResync.value) {
    toast.warn('Cannot stage decisions on preview items without an active server review session.', 'Session Required')
    return
  }
  const targets = (selectedResyncIds.value.size > 0
    ? resyncItems.value.filter((r) => selectedResyncIds.value.has(r.id))
    : resyncItems.value).filter((r) => !r.isSynthetic)

  for (const r of targets) {
    await reviewStore.stageDecision(r.type, r.id, decision)
  }
  selectedResyncIds.value.clear()
}

async function autoApplyHeuristics() {
  try {
    const staged = await reviewStore.applyBatchRecommendations(0.7, 'MEDIUM')
    toast.success(`Auto-staged recommendations for ${staged} candidate(s).`, 'Heuristics Applied')
  } catch (err: any) {
    toast.error(err.message || 'Failed to auto-apply recommendations', 'Auto-Apply Error')
  }
}

async function handleAuthorizeForceSync() {
  authorizingForce.value = true
  try {
    const profileId = profilesStore.selectedProfileId
    await telemetryStore.authorizeForceSync(profileId || undefined)
    const targetProfileId = profileId || fsmStore.activeProfileId
    if (fsmStore.currentState === 'REVIEW_REQUIRED') {
      fsmStore.transitionState(targetProfileId, 'IDLE', 'force sync authorized')
    }
    toast.success('Sync authorized with --force flag', 'Deletion Override')
    close()
  } catch (err: any) {
    toast.error(err?.message || 'Failed to authorize force sync', 'Authorization Error')
  } finally {
    authorizingForce.value = false
  }
}

async function executeResolutions() {
  try {
    if (isResyncBaseline.value && resyncConfirmationToken.value && !session.value) {
      const targetProfileId = telemetryStore.pendingDeletions?.profile_id || profilesStore.selectedProfileId || undefined
      const res = await profilesStore.triggerSync({
        resync: true,
        confirmationToken: resyncConfirmationToken.value,
        profileId: targetProfileId,
      })
      if (res?.status === 'resync_preview_required') {
        toast.warn(res.msg || 'Resync confirmation token rejected or expired. Preview re-enqueued.', 'Resync Preview Required')
        confirmingExecution.value = false
        await telemetryStore.fetchPendingDeletions()
        return
      }
      confirmingExecution.value = false
      await Promise.all([telemetryStore.fetchPendingDeletions(), telemetryStore.fetchTelemetry()])
      toast.success('Confirmed resync baseline initialization started.', 'Resync Started')
      emit('update:visible', false)
      return
    }
    await reviewStore.applyDecisions(resyncConfirmationToken.value)
    confirmingExecution.value = false
    await Promise.all([
      telemetryStore.fetchTelemetry(),
      telemetryStore.fetchPendingDeletions(),
      logsStore.fetchBisyncLogs(),
      auditStore.fetchAuditRecords(),
    ])
    toast.success('Review resolutions executed with pre-mutation backups.', 'Sync Finalized')
    emit('update:visible', false)
  } catch (err: any) {
    toast.error(err.message || 'Failed to execute resolutions', 'Resolution Error')
  }
}

async function handleDismiss() {
  try {
    if (session.value?.id) {
      await reviewStore.dismissSession(session.value.id)
      toast.info('Review session dismissed.', 'Review Dismissed')
    } else {
      if (fsmStore.currentState === 'REVIEW_REQUIRED') {
        fsmStore.transitionState(fsmStore.activeProfileId, 'IDLE', 'review dismissed by operator')
      }
    }
    emit('dismiss')
    close()
  } catch (err: any) {
    toast.error(err?.message || 'Failed to dismiss review session', 'Dismiss Error')
  }
}

async function handleRollback() {
  if (!session.value) return
  rollingBack.value = true
  try {
    await reviewStore.rollbackSession()
    showRollbackConfirm.value = false
    toast.success('Applied review actions rolled back from pre-mutation backups.', 'Rollback Complete')
    emit('update:visible', false)
  } catch (err: any) {
    toast.error(err?.message || 'Failed to roll back applied actions', 'Rollback Error')
  } finally {
    rollingBack.value = false
  }
}

function close() {
  confirmingExecution.value = false
  showRollbackConfirm.value = false
  if (
    !session.value &&
    !telemetryStore.hasPendingDeletions &&
    fsmStore.currentState === 'REVIEW_REQUIRED'
  ) {
    fsmStore.transitionState(fsmStore.activeProfileId, 'IDLE', 'no active review session')
  }
  emit('update:visible', false)
}

function getRiskBadgeClass(risk?: string) {
  switch (risk) {
    case 'LOW':
      return 'bg-emerald-950/80 text-emerald-300 border border-emerald-600/60'
    case 'MEDIUM':
      return 'bg-amber-950/80 text-amber-300 border border-amber-600/60'
    case 'HIGH':
      return 'bg-rose-950/80 text-rose-300 border border-rose-600/60'
    case 'CRITICAL':
      return 'bg-purple-950/80 text-purple-300 border border-purple-600/60'
    default:
      return 'bg-carbon-800 text-carbon-300 border border-carbon-700'
  }
}

function getRiskTierClass(risk?: string) {
  switch (risk) {
    case 'LOW':
      return 'text-emerald-400 border-emerald-700/50 bg-emerald-950/30'
    case 'MEDIUM':
      return 'text-amber-400 border-amber-700/50 bg-amber-950/30'
    case 'HIGH':
      return 'text-rose-400 border-rose-700/50 bg-rose-950/30'
    case 'CRITICAL':
      return 'text-purple-400 border-purple-700/50 bg-purple-950/30'
    default:
      return 'text-carbon-400 border-carbon-700 bg-carbon-900'
  }
}
</script>

<template>
  <Dialog
    :visible="props.visible"
    @update:visible="(val) => emit('update:visible', val)"
    modal
    header="Safety & Sync Conflict Review"
    :style="{ width: '60rem', maxWidth: '96vw' }"
    :closable="true"
    class="bg-carbon-900 border border-carbon-700 text-carbon-50 shadow-2xl"
  >
    <div class="space-y-3.5 text-xs font-sans">
      <!-- Session Header Bar -->
      <div class="bg-carbon-950 p-3 rounded-xl border border-carbon-800 flex flex-wrap items-center justify-between gap-3">
        <div>
          <div class="flex items-center gap-2">
            <span class="font-bold text-white tracking-wide uppercase">Safety & Sync Conflict Review Cockpit</span>
            <span class="px-2 py-0.5 rounded bg-carbon-800 text-carbon-400 font-mono text-[10px]">
              Session: {{ session?.id || 'STANDBY' }}
            </span>
            <span
              v-if="session?.profile_id"
              class="px-2 py-0.5 rounded font-mono text-[10px] border"
              :class="profilesStore.selectedProfileId && session.profile_id !== profilesStore.selectedProfileId
                ? 'bg-amber-950/70 border-amber-600/70 text-amber-300 font-semibold'
                : 'bg-carbon-800 border-transparent text-electric-blue'"
            >
              {{ profilesStore.selectedProfileId && session.profile_id !== profilesStore.selectedProfileId ? 'Other Profile: ' : 'Profile: ' }}{{ profilesStore.profiles.find(p => p.id === session?.profile_id)?.name || session.profile_id }}
              <template v-if="profilesStore.selectedProfileId && session.profile_id !== profilesStore.selectedProfileId">
                ({{ session.profile_id }})
              </template>
            </span>
          </div>
          <p class="text-[11px] text-carbon-400 mt-0.5">
            Stage per-item safety decisions. All mutations create pre-mutation safety backups before execution.
          </p>
        </div>

        <div class="flex items-center gap-2 font-mono text-[11px]">
          <span v-if="isResyncBaseline" class="px-2 py-1 rounded bg-cyan-950/80 border border-cyan-600/60 text-cyan-300 font-bold">
            Resync Barrier Active
          </span>
          <span v-else class="px-2 py-1 rounded bg-carbon-850 border border-carbon-750 text-carbon-300">
            {{ stagedCount }} Staged
          </span>
        </div>
      </div>

      <!-- Unified 3-Tab Selector Bar -->
      <div class="flex items-center gap-1.5 p-1 bg-carbon-950 rounded-xl border border-carbon-800">
        <button
          type="button"
          @click="activeTab = 'conflicts'"
          class="flex-1 py-2 px-3 rounded-lg text-xs font-semibold flex items-center justify-center gap-2 transition-all cursor-pointer"
          :class="activeTab === 'conflicts'
            ? 'bg-carbon-800 text-electric-blue border border-carbon-700 shadow-sm'
            : 'text-carbon-400 hover:text-slate-200 hover:bg-carbon-900'"
        >
          <i class="pi pi-bolt text-xs" :class="conflictsCount > 0 ? 'text-amber-400' : ''"></i>
          <span>Conflicts</span>
          <span
            class="px-1.5 py-0.2 rounded-full font-mono text-[10px]"
            :class="conflictsCount > 0 ? 'bg-amber-500/20 text-amber-300 border border-amber-500/30 font-bold' : 'bg-carbon-850 text-carbon-500'"
          >
            {{ conflictsCount }}
          </span>
        </button>

        <button
          type="button"
          @click="activeTab = 'deletions'"
          class="flex-1 py-2 px-3 rounded-lg text-xs font-semibold flex items-center justify-center gap-2 transition-all cursor-pointer"
          :class="activeTab === 'deletions'
            ? 'bg-carbon-800 text-electric-blue border border-carbon-700 shadow-sm'
            : 'text-carbon-400 hover:text-slate-200 hover:bg-carbon-900'"
        >
          <i class="pi pi-trash text-xs" :class="deletionsCount > 0 ? 'text-rose-400' : ''"></i>
          <span>Pending Deletions</span>
          <span
            class="px-1.5 py-0.2 rounded-full font-mono text-[10px]"
            :class="deletionsCount > 0 ? 'bg-rose-500/20 text-rose-300 border border-rose-500/30 font-bold' : 'bg-carbon-850 text-carbon-500'"
          >
            {{ deletionsCount }}
          </span>
        </button>

        <button
          type="button"
          @click="activeTab = 'resync'"
          class="flex-1 py-2 px-3 rounded-lg text-xs font-semibold flex items-center justify-center gap-2 transition-all cursor-pointer"
          :class="activeTab === 'resync'
            ? 'bg-carbon-800 text-electric-blue border border-carbon-700 shadow-sm'
            : 'text-carbon-400 hover:text-slate-200 hover:bg-carbon-900'"
        >
          <i class="pi pi-refresh text-xs" :class="resyncCount > 0 || isResyncBaseline ? 'text-cyan-400' : ''"></i>
          <span>Resync Diff Preview</span>
          <span
            class="px-1.5 py-0.2 rounded-full font-mono text-[10px]"
            :class="resyncCount > 0 || isResyncBaseline ? 'bg-cyan-500/20 text-cyan-300 border border-cyan-500/30 font-bold' : 'bg-carbon-850 text-carbon-500'"
          >
            {{ resyncCount }}
          </span>
        </button>
      </div>

      <!-- Quick Search Bar -->
      <div class="relative">
        <i class="pi pi-search absolute left-3 top-1/2 -translate-y-1/2 text-carbon-400 text-xs"></i>
        <input
          type="text"
          v-model="searchQuery"
          :placeholder="`Filter ${activeTab} candidates (e.g. .pdf, reports, src/)...`"
          class="w-full bg-carbon-950 border border-carbon-700 rounded-lg pl-8 pr-3 py-1.5 text-xs text-carbon-100 placeholder-carbon-500 focus:outline-none focus:border-electric-blue font-mono transition-colors"
        />
      </div>

      <!-- ================= TAB 1: CONFLICTS ================= -->
      <div v-if="activeTab === 'conflicts'" class="space-y-3">
        <!-- Multi-select & Batch Bar -->
        <div v-if="normalConflicts.length > 0" class="flex flex-wrap items-center justify-between gap-2 p-2 bg-carbon-950 rounded-lg border border-carbon-800 text-[11px]">
          <div class="flex items-center gap-2">
            <input
              type="checkbox"
              :checked="selectedConflictIds.size > 0 && selectedConflictIds.size === filteredConflicts.length"
              :indeterminate="selectedConflictIds.size > 0 && selectedConflictIds.size < filteredConflicts.length"
              @change="toggleSelectAllConflicts"
              class="rounded border-carbon-600 bg-carbon-900 text-electric-blue cursor-pointer"
            />
            <span class="text-carbon-400">
              {{ selectedConflictIds.size > 0 ? `${selectedConflictIds.size} of ${filteredConflicts.length} selected` : 'Select All' }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button
              @click="autoApplyHeuristics"
              :disabled="reviewStore.loading"
              class="px-2.5 py-1 rounded bg-amber-500/20 hover:bg-amber-500/30 text-amber-300 border border-amber-500/50 font-semibold transition-colors flex items-center gap-1.5 cursor-pointer disabled:opacity-40"
              title="Auto-apply rule-based heuristic recommendations (minimum 70% confidence, medium risk ceiling)"
            >
              <i class="pi pi-bolt text-xs text-amber-400"></i>
              <span>Auto-Apply Recommendations</span>
            </button>
            <button
              @click="batchDecideConflicts('keep-local')"
              class="px-2 py-1 rounded bg-carbon-800 hover:bg-carbon-750 text-electric-blue border border-carbon-700 transition-colors cursor-pointer"
            >
              {{ selectedConflictIds.size > 0 ? 'Keep Local (Selected)' : 'Keep All Local' }}
            </button>
            <button
              @click="batchDecideConflicts('keep-remote')"
              class="px-2 py-1 rounded bg-carbon-800 hover:bg-carbon-750 text-electric-blue border border-carbon-700 transition-colors cursor-pointer"
            >
              {{ selectedConflictIds.size > 0 ? 'Keep Remote (Selected)' : 'Keep All Remote' }}
            </button>
            <button
              @click="batchDecideConflicts('keep-both')"
              class="px-2 py-1 rounded bg-carbon-800 hover:bg-carbon-750 text-indigo-300 border border-carbon-700 transition-colors cursor-pointer"
            >
              {{ selectedConflictIds.size > 0 ? 'Keep Both (Selected)' : 'Keep Both (Rename)' }}
            </button>
          </div>
        </div>
        <!-- Conflict Candidates List -->
        <div class="max-h-[350px] overflow-y-auto space-y-2 pr-1">
          <div
            v-for="c in filteredConflicts"
            :key="c.id"
            class="p-3 rounded-lg bg-carbon-950 border border-carbon-800 flex flex-col gap-2 transition-colors hover:border-carbon-700"
            :class="{ 'border-electric-500/40 bg-electric-950/10': selectedConflictIds.has(c.id) }"
          >
            <div class="flex flex-col md:flex-row md:items-center justify-between gap-3">
              <div class="flex items-start gap-2.5 min-w-0 flex-1">
                <input
                  type="checkbox"
                  :checked="selectedConflictIds.has(c.id)"
                  @change="toggleSelect(selectedConflictIds, c.id)"
                  class="mt-1 rounded border-carbon-600 bg-carbon-900 text-electric-blue cursor-pointer shrink-0"
                />
                <div class="space-y-1 min-w-0 flex-1">
                  <div class="flex items-center gap-2 flex-wrap">
                    <span class="px-1.5 py-0.2 rounded font-mono text-[10px] font-bold uppercase bg-amber-950 text-amber-400 border border-amber-800">
                      conflict
                    </span>
                    <span class="font-mono text-carbon-200 text-xs truncate" :title="c.path">{{ c.name || c.path }}</span>

                    <!-- Heuristic Badge -->
                    <div v-if="c.recommendation" class="flex items-center gap-1.5 flex-wrap">
                      <span
                        class="px-1.5 py-0.5 rounded text-[10px] font-mono font-bold uppercase flex items-center gap-1"
                        :class="getRiskBadgeClass(c.recommendation.risk || c.recommendation.risk_tier)"
                        :title="`Advisory heuristic suggestion: ${formatSuggestedAction(c.recommendation.suggested_action)} (${Math.round(c.recommendation.confidence * 100)}% confidence)`"
                      >
                        <i class="pi pi-bolt text-[9px]"></i>
                        Suggested: {{ formatSuggestedAction(c.recommendation.suggested_action) }} · {{ Math.round(c.recommendation.confidence * 100) }}% conf
                      </span>
                      <span
                        class="px-1.5 py-0.5 rounded text-[9px] font-mono border"
                        :class="getRiskTierClass(c.recommendation.risk || c.recommendation.risk_tier)"
                      >
                        {{ c.recommendation.risk || c.recommendation.risk_tier || 'LOW' }} RISK
                      </span>
                    </div>
                  </div>

                  <!-- Side-by-Side Metadata Comparison Grid (Local vs. Remote) -->
                  <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 pt-1 text-[11px] font-mono">
                    <div
                      data-testid="conflict-meta-local"
                      class="p-2 rounded bg-carbon-900/80 border border-carbon-800 space-y-1"
                    >
                      <div class="flex items-center justify-between gap-2">
                        <span class="text-[10px] font-bold uppercase tracking-wide text-indigo-300">Local</span>
                        <div class="flex items-center gap-1">
                          <span
                            v-if="getNewerSide(c.local_mod_time, c.remote_mod_time) === 'local'"
                            class="px-1.5 py-0.2 rounded text-[9px] font-bold uppercase bg-sky-950 text-sky-300 border border-sky-700/60"
                          >Newer</span>
                          <span
                            v-if="getLargerSide(c.local_size, c.remote_size) === 'local'"
                            class="px-1.5 py-0.2 rounded text-[9px] font-bold uppercase bg-indigo-950 text-indigo-300 border border-indigo-700/60"
                          >Larger</span>
                        </div>
                      </div>
                      <div class="flex items-center justify-between text-carbon-300">
                        <span class="text-carbon-500">Size</span>
                        <span>{{ formatBytes(c.local_size) }}</span>
                      </div>
                      <div class="flex items-center justify-between text-carbon-300">
                        <span class="text-carbon-500">Modified</span>
                        <span>{{ formatConflictModTime(c.local_mod_time) }}</span>
                      </div>
                      <div class="flex items-center justify-between text-carbon-300 gap-2">
                        <span class="text-carbon-500 shrink-0">Hash</span>
                        <span
                          class="truncate"
                          :class="conflictHashes[c.id]?.localHash ? 'text-carbon-200' : 'text-carbon-500'"
                          :title="conflictHashes[c.id]?.localHash || 'Not yet computed'"
                        >{{ formatShortHash(conflictHashes[c.id]?.localHash) }}</span>
                      </div>
                    </div>

                    <div
                      data-testid="conflict-meta-remote"
                      class="p-2 rounded bg-carbon-900/80 border border-carbon-800 space-y-1"
                    >
                      <div class="flex items-center justify-between gap-2">
                        <span class="text-[10px] font-bold uppercase tracking-wide text-emerald-300">Remote</span>
                        <div class="flex items-center gap-1">
                          <span
                            v-if="getNewerSide(c.local_mod_time, c.remote_mod_time) === 'remote'"
                            class="px-1.5 py-0.2 rounded text-[9px] font-bold uppercase bg-sky-950 text-sky-300 border border-sky-700/60"
                          >Newer</span>
                          <span
                            v-if="getLargerSide(c.local_size, c.remote_size) === 'remote'"
                            class="px-1.5 py-0.2 rounded text-[9px] font-bold uppercase bg-emerald-950 text-emerald-300 border border-emerald-700/60"
                          >Larger</span>
                        </div>
                      </div>
                      <div class="flex items-center justify-between text-carbon-300">
                        <span class="text-carbon-500">Size</span>
                        <span>{{ formatBytes(c.remote_size) }}</span>
                      </div>
                      <div class="flex items-center justify-between text-carbon-300">
                        <span class="text-carbon-500">Modified</span>
                        <span>{{ formatConflictModTime(c.remote_mod_time) }}</span>
                      </div>
                      <div class="flex items-center justify-between text-carbon-300 gap-2">
                        <span class="text-carbon-500 shrink-0">Hash</span>
                        <span
                          class="truncate"
                          :class="conflictHashes[c.id]?.remoteHash ? 'text-carbon-200' : 'text-carbon-500'"
                          :title="conflictHashes[c.id]?.remoteHash || 'Not yet computed'"
                        >{{ formatShortHash(conflictHashes[c.id]?.remoteHash) }}</span>
                      </div>
                    </div>
                  </div>
                  <!-- Inline Hash Delta & Safe Inspection Actions -->
                  <div class="flex flex-wrap items-center gap-2 pt-1 text-[11px] font-mono">
                    <span
                      v-if="conflictHashes[c.id]"
                      data-testid="conflict-hash-delta"
                      class="px-1.5 py-0.5 rounded text-[10px] font-bold uppercase border"
                      :class="getHashDelta(conflictHashes[c.id]?.localHash, conflictHashes[c.id]?.remoteHash) === 'match'
                        ? 'bg-emerald-950/70 text-emerald-300 border-emerald-700/60'
                        : getHashDelta(conflictHashes[c.id]?.localHash, conflictHashes[c.id]?.remoteHash) === 'differ'
                          ? 'bg-amber-950/70 text-amber-300 border-amber-700/60'
                          : 'bg-carbon-900 text-carbon-400 border-carbon-700'"
                    >
                      <template v-if="getHashDelta(conflictHashes[c.id]?.localHash, conflictHashes[c.id]?.remoteHash) === 'match'">
                        Hash Match ({{ conflictHashes[c.id]?.algorithm?.toUpperCase() || 'HASH' }})
                      </template>
                      <template v-else-if="getHashDelta(conflictHashes[c.id]?.localHash, conflictHashes[c.id]?.remoteHash) === 'differ'">
                        Hashes Differ ({{ conflictHashes[c.id]?.algorithm?.toUpperCase() || 'HASH' }})
                      </template>
                      <template v-else>
                        No Common Hash
                      </template>
                    </span>

                    <button
                      type="button"
                      data-testid="compare-hashes-btn"
                      @click="openCompareModal(c)"
                      class="px-2 py-0.5 rounded bg-carbon-900 hover:bg-carbon-800 text-electric-blue border border-carbon-700 transition-colors cursor-pointer flex items-center gap-1"
                    >
                      <i class="pi pi-arrows-h text-[10px]"></i>
                      <span>Compare Hashes</span>
                    </button>
                    <button
                      type="button"
                      data-testid="preview-local-btn"
                      @click="openPreviewModal(c, 'local')"
                      class="px-2 py-0.5 rounded bg-carbon-900 hover:bg-carbon-800 text-indigo-300 border border-carbon-700 transition-colors cursor-pointer flex items-center gap-1"
                    >
                      <i class="pi pi-eye text-[10px]"></i>
                      <span>Preview Local</span>
                    </button>
                    <button
                      type="button"
                      data-testid="preview-remote-btn"
                      @click="openPreviewModal(c, 'remote')"
                      class="px-2 py-0.5 rounded bg-carbon-900 hover:bg-carbon-800 text-emerald-300 border border-carbon-700 transition-colors cursor-pointer flex items-center gap-1"
                    >
                      <i class="pi pi-eye text-[10px]"></i>
                      <span>Preview Remote</span>
                    </button>
                    <span v-if="c.decision" class="text-electric-blue font-semibold">
                      Staged: {{ c.decision }}
                    </span>
                  </div>

                  <div v-if="c.recommendation?.primary_reason" class="text-[11px] text-amber-300/80 italic font-sans flex items-center gap-1.5 pt-0.5">
                    <i class="pi pi-info-circle text-[10px] text-amber-400 shrink-0"></i>
                    <span>{{ c.recommendation.primary_reason }}</span>
                  </div>
                </div>
              </div>

              <!-- Action Buttons -->
              <div class="flex items-center gap-1.5 shrink-0 font-mono text-[11px]">
                <button
                  type="button"
                  @click="stageCandidateDecision('conflict', c.id, 'keep-local')"
                  class="px-2 py-1 rounded border transition-colors cursor-pointer"
                  :class="c.decision === 'keep-local' ? 'bg-electric-600 text-white border-electric-400 font-bold' : 'bg-carbon-850 text-carbon-300 border-carbon-700 hover:text-white'"
                >
                  Keep Local
                </button>
                <button
                  type="button"
                  @click="stageCandidateDecision('conflict', c.id, 'keep-remote')"
                  class="px-2 py-1 rounded border transition-colors cursor-pointer"
                  :class="c.decision === 'keep-remote' ? 'bg-electric-600 text-white border-electric-400 font-bold' : 'bg-carbon-850 text-carbon-300 border-carbon-700 hover:text-white'"
                >
                  Keep Remote
                </button>
                <button
                  type="button"
                  @click="stageCandidateDecision('conflict', c.id, 'keep-both')"
                  class="px-2 py-1 rounded border transition-colors cursor-pointer"
                  :class="c.decision === 'keep-both' ? 'bg-indigo-600 text-white border-indigo-500 font-bold' : 'bg-carbon-850 text-carbon-300 border-carbon-700 hover:text-white'"
                >
                  Keep Both
                </button>
              </div>
            </div>
          </div>

          <div v-if="filteredConflicts.length === 0" class="p-8 text-center text-carbon-500">
            <i class="pi pi-check-circle text-2xl text-emerald-400 block mb-2"></i>
            No conflict candidates requiring resolution.
          </div>
        </div>
      </div>

      <!-- ================= TAB 2: PENDING DELETIONS ================= -->
      <div v-if="activeTab === 'deletions'" class="space-y-3">
        <!-- Safety Alert Banner if pending deletions exist -->
        <div v-if="telemetryStore.hasPendingDeletions" class="p-3 bg-amber-950/20 border border-amber-600/30 rounded-xl text-[11px] text-amber-200/90 flex items-center justify-between gap-3">
          <div class="flex items-center gap-2">
            <i class="pi pi-exclamation-triangle text-amber-400 shrink-0"></i>
            <span>Queued deletions exceed safe thresholds. Authorizing with <strong>--force</strong> will purge items on next run.</span>
          </div>
          <button
            type="button"
            @click="handleAuthorizeForceSync"
            :disabled="authorizingForce"
            class="px-3 py-1 bg-rose-600 hover:bg-rose-500 text-white rounded-lg text-xs font-bold transition-colors shrink-0 cursor-pointer disabled:opacity-50 flex items-center gap-1.5"
          >
            <i v-if="authorizingForce" class="pi pi-spin pi-spinner text-xs"></i>
            <i v-else class="pi pi-bolt text-xs"></i>
            <span>Authorize with --force</span>
          </button>
        </div>

        <!-- Multi-select & Batch Bar for Deletions -->
        <div v-if="normalDeletions.length > 0" class="flex flex-wrap items-center justify-between gap-2 p-2 bg-carbon-950 rounded-lg border border-carbon-800 text-[11px]">
          <div class="flex items-center gap-2">
            <input
              type="checkbox"
              :checked="selectedDeletionIds.size > 0 && selectedDeletionIds.size === filteredDeletions.length"
              :indeterminate="selectedDeletionIds.size > 0 && selectedDeletionIds.size < filteredDeletions.length"
              @change="toggleSelectAllDeletions"
              class="rounded border-carbon-600 bg-carbon-900 text-electric-blue cursor-pointer"
            />
            <span class="text-carbon-400">
              {{ selectedDeletionIds.size > 0 ? `${selectedDeletionIds.size} of ${filteredDeletions.length} selected` : 'Select All' }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button
              @click="batchDecideDeletions('accept-delete')"
              class="px-2 py-1 rounded bg-carbon-800 hover:bg-carbon-750 text-rose-400 border border-carbon-700 transition-colors cursor-pointer"
            >
              {{ selectedDeletionIds.size > 0 ? 'Confirm Delete (Selected)' : 'Confirm All Deletes' }}
            </button>
            <button
              @click="batchDecideDeletions('restore-item')"
              class="px-2 py-1 rounded bg-carbon-800 hover:bg-carbon-750 text-emerald-300 border border-carbon-700 transition-colors cursor-pointer"
            >
              {{ selectedDeletionIds.size > 0 ? 'Restore Item (Selected)' : 'Restore All Deletions' }}
            </button>
          </div>
        </div>

        <!-- Deletion Candidates List -->
        <div class="max-h-[350px] overflow-y-auto space-y-2 pr-1">
          <!-- Session Candidate Deletions -->
          <div
            v-for="d in filteredDeletions"
            :key="d.id"
            class="p-3 rounded-lg bg-carbon-950 border border-carbon-800 flex flex-col gap-2 transition-colors hover:border-carbon-700"
            :class="{ 'border-electric-500/40 bg-electric-950/10': selectedDeletionIds.has(d.id) }"
          >
            <div class="flex flex-col md:flex-row md:items-center justify-between gap-3">
              <div class="flex items-start gap-2.5 min-w-0 flex-1">
                <input
                  type="checkbox"
                  :checked="selectedDeletionIds.has(d.id)"
                  @change="toggleSelect(selectedDeletionIds, d.id)"
                  class="mt-1 rounded border-carbon-600 bg-carbon-900 text-electric-blue cursor-pointer shrink-0"
                />
                <div class="space-y-1 min-w-0 flex-1">
                  <div class="flex items-center gap-2 flex-wrap">
                    <span class="px-1.5 py-0.2 rounded font-mono text-[10px] font-bold uppercase bg-red-950 text-red-400 border border-red-800">
                      deletion
                    </span>
                    <span class="font-mono text-carbon-200 text-xs truncate" :title="d.path">{{ d.name || d.path }}</span>

                    <div v-if="d.recommendation" class="flex items-center gap-1.5 flex-wrap">
                      <span
                        data-testid="deletion-recommendation-badge"
                        class="px-1.5 py-0.5 rounded text-[10px] font-mono font-bold uppercase flex items-center gap-1"
                        :class="getRiskBadgeClass(d.recommendation.risk || d.recommendation.risk_tier)"
                        :title="`Advisory heuristic suggestion: ${formatSuggestedAction(d.recommendation.suggested_action)} (${Math.round(d.recommendation.confidence * 100)}% confidence)${d.recommendation.primary_reason ? ' — ' + d.recommendation.primary_reason : ''}`"
                      >
                        <i class="pi pi-bolt text-[9px]"></i>
                        Suggested: {{ formatSuggestedAction(d.recommendation.suggested_action) }} · {{ Math.round(d.recommendation.confidence * 100) }}% conf
                      </span>
                      <span
                        class="px-1.5 py-0.5 rounded text-[9px] font-mono border"
                        :class="getRiskTierClass(d.recommendation.risk || d.recommendation.risk_tier)"
                      >
                        {{ d.recommendation.risk || d.recommendation.risk_tier || 'LOW' }} RISK
                      </span>
                    </div>
                  </div>

                  <div class="text-[11px] text-carbon-500 font-mono flex items-center gap-3 flex-wrap">
                    <span>Source: {{ d.source }}</span>
                    <span>Size: {{ d.size ? formatBytes(d.size) : '--' }}</span>
                    <span v-if="d.decision" class="text-electric-blue font-semibold">
                      Staged: {{ d.decision }}
                    </span>
                    <span
                      v-if="d.decision && d.recommendation?.suggested_action && d.decision !== d.recommendation.suggested_action"
                      data-testid="deletion-override-badge"
                      class="px-1.5 py-0.2 rounded text-[10px] bg-amber-950/60 text-amber-300 border border-amber-700/60"
                    >
                      Overrides suggestion
                    </span>
                  </div>

                  <div v-if="d.recommendation?.primary_reason" class="text-[11px] text-amber-300/80 italic font-sans flex items-center gap-1.5 pt-0.5">
                    <i class="pi pi-info-circle text-[10px] text-amber-400 shrink-0"></i>
                    <span>{{ d.recommendation.primary_reason }}</span>
                  </div>
                </div>
              </div>

              <div class="flex items-center gap-1.5 shrink-0 font-mono text-[11px]">
                <button
                  type="button"
                  @click="stageCandidateDecision('deletion', d.id, 'accept-delete')"
                  class="px-2 py-1 rounded border transition-colors cursor-pointer"
                  :class="d.decision === 'accept-delete' ? 'bg-red-600 text-white border-red-500 font-bold' : 'bg-carbon-850 text-carbon-300 border-carbon-700 hover:text-white'"
                >
                  Confirm Delete
                </button>
                <button
                  type="button"
                  @click="stageCandidateDecision('deletion', d.id, 'restore-item')"
                  class="px-2 py-1 rounded border transition-colors cursor-pointer"
                  :class="d.decision === 'restore-item' ? 'bg-emerald-600 text-white border-emerald-500 font-bold' : 'bg-carbon-850 text-carbon-300 border-carbon-700 hover:text-white'"
                >
                  Restore Item
                </button>
              </div>
            </div>
          </div>

          <!-- Fallback raw queued files list if no session deletions parsed -->
          <template v-if="normalDeletions.length === 0 && (telemetryStore.pendingDeletions?.files?.length || 0) > 0">
            <div
              v-for="file in filteredRawDeletions"
              :key="file"
              class="px-3 py-2 rounded-lg bg-carbon-950 border border-carbon-800 text-carbon-200 flex items-center justify-between gap-2"
            >
              <span class="truncate text-rose-300 font-mono text-[11px]" :title="file">
                <span class="text-rose-500 font-bold mr-1.5">✕</span>{{ file }}
              </span>
              <span class="text-[10px] uppercase font-mono px-1.5 py-0.5 rounded bg-rose-950/60 text-rose-400 border border-rose-800">
                Queued Delete
              </span>
            </div>
          </template>

          <div v-if="normalDeletions.length === 0 && (!telemetryStore.pendingDeletions || (telemetryStore.pendingDeletions.files?.length || 0) === 0)" class="p-8 text-center text-carbon-500">
            <i class="pi pi-shield text-2xl text-emerald-400 block mb-2"></i>
            No pending deletions blocked by safety thresholds.
          </div>
        </div>
      </div>

      <!-- ================= TAB 3: RESYNC DIFF PREVIEW ================= -->
      <div v-if="activeTab === 'resync'" class="space-y-3">
        <!-- Resync Baseline Banner -->
        <div class="bg-cyan-950/70 p-3 rounded-lg border border-cyan-700/60 flex items-center justify-between gap-3 text-cyan-200">
          <div class="flex items-center gap-2.5">
            <i class="pi pi-shield text-cyan-400 text-base shrink-0"></i>
            <div>
              <span class="font-bold uppercase tracking-wide text-xs">Resync Baseline Review Barrier Active</span>
              <p class="text-[11px] text-cyan-300/80 mt-0.5">
                Live resync requires confirmation of candidate modifications before initializing bisync state. No files will be overwritten until confirmed.
              </p>
            </div>
          </div>
          <div v-if="resyncConfirmationToken" class="text-right shrink-0">
            <span class="px-2 py-1 rounded bg-cyan-900 border border-cyan-600 font-mono text-[10px] text-cyan-200 font-bold">
              Token Ready
            </span>
          </div>
        </div>

        <!-- Warning banner if synthetic preview items -->
        <div v-if="hasSyntheticResync" class="p-3 bg-amber-500/10 border border-amber-500/30 rounded-lg text-xs text-amber-300 flex items-center gap-2">
          <i class="pi pi-info-circle text-amber-400 shrink-0"></i>
          <span>Previewing pending deletions from telemetry. Items are read-only until an active review session is initialized.</span>
        </div>

        <!-- Multi-select Bar for Resync -->
        <div v-if="resyncItems.length > 0 && !hasSyntheticResync" class="flex flex-wrap items-center justify-between gap-2 p-2 bg-carbon-950 rounded-lg border border-carbon-800 text-[11px]">
          <div class="flex items-center gap-2">
            <input
              type="checkbox"
              :checked="selectedResyncIds.size > 0 && selectedResyncIds.size === filteredResyncItems.length"
              :indeterminate="selectedResyncIds.size > 0 && selectedResyncIds.size < filteredResyncItems.length"
              @change="toggleSelectAllResync"
              class="rounded border-carbon-600 bg-carbon-900 text-electric-blue cursor-pointer"
            />
            <span class="text-carbon-400">
              {{ selectedResyncIds.size > 0 ? `${selectedResyncIds.size} of ${filteredResyncItems.length} selected` : 'Select All' }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button
              @click="batchDecideResync('keep-local')"
              class="px-2 py-1 rounded bg-carbon-800 hover:bg-carbon-750 text-cyan-300 border border-carbon-700 transition-colors cursor-pointer"
            >
              {{ selectedResyncIds.size > 0 ? 'Keep Local (Selected)' : 'Keep All Local' }}
            </button>
            <button
              @click="batchDecideResync('keep-remote')"
              class="px-2 py-1 rounded bg-carbon-800 hover:bg-carbon-750 text-cyan-300 border border-carbon-700 transition-colors cursor-pointer"
            >
              {{ selectedResyncIds.size > 0 ? 'Keep Remote (Selected)' : 'Keep All Remote' }}
            </button>
          </div>
        </div>

        <!-- Resync Diff Candidates List -->
        <div class="max-h-[350px] overflow-y-auto space-y-2 pr-1">
          <div
            v-for="r in filteredResyncItems"
            :key="r.id"
            class="p-3 rounded-lg bg-carbon-950 border border-carbon-800 flex flex-col gap-2 transition-colors hover:border-carbon-700"
            :class="{ 'border-cyan-500/40 bg-cyan-950/10': selectedResyncIds.has(r.id) }"
          >
            <div class="flex flex-col md:flex-row md:items-center justify-between gap-3">
              <div class="flex items-start gap-2.5 min-w-0 flex-1">
                <input
                  v-if="!r.isSynthetic"
                  type="checkbox"
                  :checked="selectedResyncIds.has(r.id)"
                  @change="toggleSelect(selectedResyncIds, r.id)"
                  class="mt-1 rounded border-carbon-600 bg-carbon-900 text-cyan-400 cursor-pointer shrink-0"
                />
                <div class="space-y-1 min-w-0 flex-1">
                  <div class="flex items-center gap-2 flex-wrap">
                    <span class="px-1.5 py-0.2 rounded font-mono text-[10px] font-bold uppercase bg-cyan-950 text-cyan-300 border border-cyan-800">
                      baseline diff
                    </span>
                    <span class="font-mono text-carbon-200 text-xs truncate" :title="r.path">{{ r.name || r.path }}</span>
                  </div>

                  <div class="text-[11px] text-carbon-500 font-mono flex items-center gap-3 flex-wrap">
                    <span v-if="!r.isSynthetic || r.size">Size: {{ r.size ? `${r.size} B` : '--' }}</span>
                    <span v-else class="text-carbon-400">Path-only telemetry preview (size unavailable without an active review session)</span>
                    <span v-if="r.decision" class="text-cyan-300 font-semibold">
                      Staged: {{ r.decision }}
                    </span>
                  </div>
                </div>
              </div>

              <div v-if="r.isSynthetic" class="flex items-center shrink-0">
                <span
                  class="preview-only-badge px-2 py-1 rounded bg-carbon-900 border border-amber-500/30 text-[10px] text-amber-400 font-mono flex items-center gap-1"
                  title="Read-only preview from telemetry. Per-item decisions require an active server review session."
                >
                  <i class="pi pi-eye text-[9px]"></i> Preview Only
                </span>
              </div>
              <div v-else class="flex items-center gap-1.5 shrink-0 font-mono text-[11px]">
                <button
                  type="button"
                  @click="stageCandidateDecision(r.type, r.id, 'keep-local')"
                  class="px-2 py-1 rounded border transition-colors cursor-pointer"
                  :class="r.decision === 'keep-local' ? 'bg-cyan-600 text-white border-cyan-500 font-bold' : 'bg-carbon-850 text-carbon-300 border-carbon-700 hover:text-white'"
                >
                  Keep Local
                </button>
                <button
                  type="button"
                  @click="stageCandidateDecision(r.type, r.id, 'keep-remote')"
                  class="px-2 py-1 rounded border transition-colors cursor-pointer"
                  :class="r.decision === 'keep-remote' ? 'bg-cyan-600 text-white border-cyan-500 font-bold' : 'bg-carbon-850 text-carbon-300 border-carbon-700 hover:text-white'"
                >
                  Keep Remote
                </button>
              </div>
            </div>
          </div>

          <div v-if="filteredResyncItems.length === 0" class="p-8 text-center text-carbon-500">
            <i
              class="pi text-2xl block mb-2"
              :class="
                resyncZeroDelta
                  ? 'pi-check-circle text-emerald-400'
                  : awaitingResyncPreview && !resyncConfirmationToken
                    ? 'pi-spin pi-spinner text-cyan-400'
                    : 'pi-sync text-cyan-400'
              "
            ></i>
            <span v-if="resyncZeroDelta" class="text-emerald-300 font-medium">
              Zero-Delta verified: Both paths are identical. Ready to confirm baseline initialization.
            </span>
            <span v-else-if="awaitingResyncPreview && !resyncConfirmationToken" class="text-cyan-300 font-medium">
              Running baseline dry-run preview... waiting for confirmation token.
            </span>
            <div v-else-if="resyncPollTimedOut && !resyncConfirmationToken" class="space-y-2">
              <p class="text-amber-300 font-medium">
                Timed out waiting for a --resync confirmation token.
              </p>
              <button
                type="button"
                data-testid="retry-resync-preview-btn"
                :disabled="retryingResyncPreview"
                @click="retryResyncPreview"
                class="px-3 py-1 rounded bg-cyan-700 hover:bg-cyan-600 text-white text-xs font-semibold cursor-pointer disabled:opacity-50"
              >
                {{ retryingResyncPreview ? 'Starting preview...' : 'Run --resync preview' }}
              </button>
            </div>
            <span v-else>
              No active resync baseline differences detected.
            </span>
          </div>
        </div>
      </div>

      <!-- Footer & Execution -->
      <div class="border-t border-carbon-800 pt-3 flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-2">
          <button
            type="button"
            @click="handleDismiss"
            class="px-3 py-1.5 rounded-lg bg-carbon-850 hover:bg-carbon-800 text-carbon-300 text-xs font-semibold cursor-pointer transition-colors"
          >
            Dismiss
          </button>
          <button
            v-if="canRollback"
            type="button"
            data-testid="rollback-actions-btn"
            @click="showRollbackConfirm = true"
            :disabled="rollingBack || reviewStore.loading"
            class="px-3 py-1.5 rounded-lg bg-rose-600/20 hover:bg-rose-600/30 text-rose-300 border border-rose-500/40 text-xs font-semibold cursor-pointer transition-colors flex items-center gap-1.5 disabled:opacity-40"
          >
            <i class="pi pi-undo text-xs"></i>
            <span>Rollback Applied Actions</span>
          </button>
        </div>

        <div class="flex items-center gap-2">
          <template v-if="!confirmingExecution">
            <!-- If Resync Barrier Active with Token Ready -->
            <button
              v-if="isResyncBaseline && resyncConfirmationToken"
              type="button"
              @click="confirmingExecution = true"
              :disabled="reviewStore.applying"
              class="px-4 py-1.5 rounded-lg bg-cyan-600 hover:bg-cyan-500 text-white text-xs font-bold transition-all shadow-sm cursor-pointer flex items-center gap-1.5"
            >
              <i class="pi pi-check-circle text-xs"></i>
              <span>Confirm Resync Baseline {{ stagedCount > 0 ? `(${stagedCount} Staged)` : '' }}</span>
            </button>

            <!-- Standard Resolutions Button -->
            <button
              v-else
              type="button"
              @click="confirmingExecution = true"
              :disabled="stagedCount === 0 || reviewStore.applying"
              class="px-4 py-1.5 rounded-lg bg-electric-600 hover:bg-electric-500 text-white text-xs font-semibold transition-all shadow-sm disabled:opacity-40 disabled:cursor-not-allowed cursor-pointer flex items-center gap-1.5"
            >
              <i class="pi pi-check text-xs"></i>
              <span>Apply Resolutions ({{ stagedCount }} Staged)</span>
            </button>
          </template>

          <template v-else>
            <span class="text-amber-300 text-[11px] font-medium mr-1">
              {{ isResyncBaseline ? 'Confirm and apply resync baseline initialization?' : `Apply ${stagedCount} staged resolution(s) with pre-mutation backups?` }}
            </span>
            <button
              type="button"
              @click="confirmingExecution = false"
              class="px-3 py-1.5 rounded-lg bg-carbon-800 hover:bg-carbon-750 text-carbon-300 text-xs font-medium cursor-pointer"
            >
              Cancel
            </button>
            <button
              type="button"
              @click="executeResolutions"
              :disabled="reviewStore.applying"
              class="px-4 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-bold transition-all shadow-sm cursor-pointer flex items-center gap-1.5"
            >
              <i v-if="reviewStore.applying" class="pi pi-spin pi-spinner text-xs"></i>
              <span>Confirm & Apply</span>
            </button>
          </template>
        </div>
      </div>
    </div>
  </Dialog>

  <Dialog
    v-model:visible="showRollbackConfirm"
    modal
    header="Confirm Rollback"
    :style="{ width: '28rem', maxWidth: '94vw' }"
    :closable="!rollingBack"
    class="bg-carbon-900 border border-rose-500/40 text-carbon-50 shadow-2xl"
  >
    <div class="space-y-4 text-xs">
      <div class="flex items-start gap-2.5 p-3 rounded-lg bg-rose-950/30 border border-rose-500/30 text-rose-200">
        <i class="pi pi-exclamation-triangle text-rose-400 text-sm shrink-0 mt-0.5"></i>
        <p class="leading-relaxed">
          This destructive action will revert applied mutations for session
          <span class="font-mono font-semibold text-white">{{ session?.id }}</span>
          using pre-mutation safety backups. Continue?
        </p>
      </div>
      <div class="flex items-center justify-end gap-2">
        <button
          type="button"
          data-testid="cancel-rollback-btn"
          @click="showRollbackConfirm = false"
          :disabled="rollingBack"
          class="px-3 py-1.5 rounded-lg bg-carbon-800 hover:bg-carbon-750 text-carbon-300 text-xs font-medium cursor-pointer disabled:opacity-40"
        >
          Cancel
        </button>
        <button
          type="button"
          data-testid="confirm-rollback-btn"
          @click="handleRollback"
          :disabled="rollingBack"
          class="px-4 py-1.5 rounded-lg bg-rose-600 hover:bg-rose-500 text-white text-xs font-bold cursor-pointer flex items-center gap-1.5 disabled:opacity-40"
        >
          <i v-if="rollingBack" class="pi pi-spin pi-spinner text-xs"></i>
          <span>Confirm Rollback</span>
        </button>
      </div>
    </div>
  </Dialog>

  <ModalCompare
    :visible="compareModalVisible"
    @update:visible="(val) => (compareModalVisible = val)"
    :comparison="compareData"
    :loading="compareLoading"
    :error="compareError"
  />

  <ModalFilePreview
    :visible="previewModalVisible"
    @update:visible="(val) => (previewModalVisible = val)"
    :preview="previewData"
    :loading="previewLoading"
    :error="previewError"
    :profile-id="previewProfileId"
  />
</template>
