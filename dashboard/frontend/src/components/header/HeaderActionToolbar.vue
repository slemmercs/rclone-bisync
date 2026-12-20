<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import BandwidthPopover from '../BandwidthPopover.vue'
import { useAppStore } from '../../stores/app'
import { useProfilesStore } from '../../stores/profiles'
import { useFSMStore } from '../../stores/fsm'
import { useTelemetryStore } from '../../stores/telemetry'
import { useLogsStore } from '../../stores/logs'
import { useHelpStore } from '../../stores/help'
import { useSettingsStore } from '../../stores/settings'
import { useQueueStore } from '../../stores/queue'
import { useBandwidthStore } from '../../stores/bandwidth'
import { useReviewStore } from '../../stores/review'
import { formatSpeed } from '../../composables/useFormatters'
import { useToastNotification } from '../../composables/useToastNotification'

const props = defineProps<{
  activeTab: string
}>()

const emit = defineEmits<{
  (e: 'openReview'): void
  (e: 'openProfiles'): void
  (e: 'openRemoteWizard'): void
}>()

const appStore = useAppStore()
const profilesStore = useProfilesStore()
const fsmStore = useFSMStore()
const telemetryStore = useTelemetryStore()
const logsStore = useLogsStore()
const helpStore = useHelpStore()
const settingsStore = useSettingsStore()
const queueStore = useQueueStore()
const bandwidthStore = useBandwidthStore()
const reviewStore = useReviewStore()
const toast = useToastNotification()

const bandwidthPopoverRef = ref<InstanceType<typeof BandwidthPopover> | null>(null)

onMounted(() => {
  bandwidthStore.startPolling(5000)
})

onUnmounted(() => {
  bandwidthStore.stopPolling()
})

function handleToggleBandwidth(event: Event) {
  bandwidthPopoverRef.value?.toggle(event)
}

function handleQuickNewProfile() {
  appStore.setQuickCreate(false)
  emit('openProfiles')
}

function handleQuickNewRemote() {
  appStore.setQuickCreate(false)
  emit('openRemoteWizard')
}

function handleOpenShortcuts() {
  appStore.setQuickCreate(false)
  appStore.openShortcutsModal()
}

const activeContext = computed(() => {
  switch (props.activeTab) {
    case 'telemetry':
      return { id: 'view_telemetry', title: 'Engine & Telemetry' }
    case 'remotes':
      return { id: 'view_remotes', title: 'Storage Remotes' }
    case 'explorer':
      return { id: 'view_explorer', title: 'File Explorer' }
    case 'audit':
      return { id: 'view_audit', title: 'Audit Trail' }
    case 'fleet':
    default:
      return { id: 'global', title: 'Fleet Overview' }
  }
})

async function handleRunSync() {
  if (!fsmStore.canTrigger) return
  try {
    await profilesStore.triggerSync({ dryRun: false })
  } catch (err: any) {
    console.error('Failed to run sync:', err)
    toast.error(err?.message || 'Failed to start sync', 'Sync Trigger Failed')
  }
}

const hasSafetyAlert = computed(() => {
  return telemetryStore.hasReview || fsmStore.pendingReview || reviewStore.hasActiveReview || telemetryStore.hasPendingDeletions
})

const safetyAlertDetails = computed(() => {
  const isResync = reviewStore.session?.condition === 'RESYNC_BASELINE' || telemetryStore.pendingDeletions?.condition === 'RESYNC_BASELINE'
  if (isResync) {
    return {
      tab: 'resync' as const,
      label: 'Resync Review',
      badgeClass: 'bg-cyan-950 border-cyan-600 text-cyan-300 hover:bg-cyan-900',
      icon: 'pi pi-shield',
      title: 'Resync baseline review barrier active'
    }
  }
  const hasDeletions = telemetryStore.hasPendingDeletions
  const hasConflicts = telemetryStore.hasReview || fsmStore.pendingReview || reviewStore.pendingConflictsCount > 0
  if (hasConflicts && hasDeletions) {
    const total = (reviewStore.pendingConflictsCount || 1) + (telemetryStore.pendingDeletions?.total_count || 0)
    return {
      tab: 'conflicts' as const,
      label: `Safety Review (${total})`,
      badgeClass: 'bg-amber-950 border-amber-600 text-amber-300 hover:bg-amber-900',
      icon: 'pi pi-exclamation-triangle',
      title: 'Active conflicts and pending deletions require review'
    }
  }
  if (hasDeletions) {
    return {
      tab: 'deletions' as const,
      label: `Review Deletions (${telemetryStore.pendingDeletions?.total_count || 0})`,
      badgeClass: 'bg-rose-950 border-rose-600 text-rose-300 hover:bg-rose-900',
      icon: 'pi pi-shield',
      title: 'Inspect and authorize pending mass deletions'
    }
  }
  return {
    tab: 'conflicts' as const,
    label: 'Review Required',
    badgeClass: 'bg-amber-950 border-amber-600 text-amber-300 hover:bg-amber-900',
    icon: 'pi pi-exclamation-triangle',
    title: 'Open Safety & Conflict Review Modal'
  }
})

function handleOpenSafetyReview() {
  reviewStore.openModal(undefined, safetyAlertDetails.value.tab)
  emit('openReview')
}
</script>

<template>
  <div class="flex items-center gap-3">
    <!-- Execution Queue Manager Pill -->
    <button
      type="button"
      @click="queueStore.openModal()"
      class="flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-xs font-mono transition-colors cursor-pointer"
      :class="queueStore.isPaused
        ? 'bg-amber-950/80 border-amber-600 text-amber-300'
        : (queueStore.queuedCount > 0 || queueStore.runningCount > 0)
          ? 'bg-electric-950/80 border-electric-500 text-electric-300'
          : 'bg-carbon-850 hover:bg-carbon-800 border-carbon-700 text-carbon-300'"
      title="Open Execution Queue Manager"
    >
      <i class="pi pi-list text-xs"></i>
      <span>Queue</span>
      <span
        v-if="queueStore.isPaused"
        class="px-1 py-0.2 rounded bg-amber-900/60 border border-amber-700/80 text-[10px] text-amber-300"
      >
        PAUSED
      </span>
      <span
        v-else-if="queueStore.runningCount > 0 || queueStore.queuedCount > 0"
        class="px-1 py-0.2 rounded bg-carbon-900 border border-carbon-700 text-[10px] text-electric-300"
      >
        {{ queueStore.runningCount }}/{{ queueStore.queuedCount }}
      </span>
    </button>

    <!-- Bandwidth Throttling & Live Transfer Button -->
    <button
      type="button"
      @click="handleToggleBandwidth"
      class="flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-xs font-mono transition-colors cursor-pointer"
      :class="bandwidthStore.currentLimit !== 'off' && bandwidthStore.currentLimit !== ''
        ? 'bg-amber-950/80 border-amber-600 text-amber-300'
        : 'bg-carbon-850 hover:bg-carbon-800 border-carbon-700 text-carbon-300'"
      title="Toggle Bandwidth Throttling & Live Transfer Rates"
    >
      <i class="pi pi-gauge text-xs"></i>
      <span>BW:</span>
      <span class="text-white font-bold">{{ bandwidthStore.rateFormatted }}</span>
      <span
        v-if="bandwidthStore.speed > 0"
        class="px-1 py-0.2 rounded bg-electric-950/80 border border-electric-700/80 text-[10px] text-electric-300 font-sans"
      >
        {{ formatSpeed(bandwidthStore.speed) }}
      </span>
    </button>

    <!-- Log Dock Stream Toggle Button -->
    <button
      type="button"
      @click="logsStore.toggleDock()"
      class="flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-carbon-850 hover:bg-carbon-800 border border-carbon-700 text-carbon-300 hover:text-white text-xs font-mono transition-colors cursor-pointer"
      title="Toggle Streaming Log Dock"
    >
      <i class="pi pi-terminal text-xs text-electric-blue"></i>
      <span>Logs</span>
    </button>

    <!-- Help & Diagnostics Drawer Button -->
    <button
      type="button"
      @click="helpStore.openDrawer(undefined, '', activeContext)"
      class="flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-carbon-850 hover:bg-carbon-800 border border-carbon-700 text-carbon-300 hover:text-white text-xs font-mono transition-colors cursor-pointer"
      title="Open Reference Manual & Diagnostics Drawer"
    >
      <i class="pi pi-question-circle text-xs text-electric-blue"></i>
      <span>Help</span>
    </button>

    <!-- Parity & Integrity Verification Button -->
    <button
      type="button"
      @click="profilesStore.openIntegrityModal()"
      class="flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-carbon-850 hover:bg-carbon-800 border border-carbon-700 text-carbon-300 hover:text-emerald-300 text-xs font-mono transition-colors cursor-pointer"
      title="Open Deep Parity & Cryptographic Verification"
    >
      <i class="pi pi-shield text-xs text-emerald-400"></i>
      <span>Verify</span>
    </button>

    <!-- Global Fleet Settings Button -->
    <button
      type="button"
      @click="settingsStore.openGlobalSettingsModal()"
      class="flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-carbon-850 hover:bg-carbon-800 border border-carbon-700 text-carbon-300 hover:text-white text-xs font-mono transition-colors cursor-pointer"
      title="Open Global Fleet Settings"
    >
      <i class="pi pi-cog text-xs"></i>
      <span>Settings</span>
    </button>

    <!-- Keyboard Shortcuts Dialog Trigger -->
    <button
      type="button"
      @click="appStore.openShortcutsModal()"
      class="flex items-center gap-1 px-2 py-1 rounded-md bg-carbon-850 hover:bg-carbon-800 border border-carbon-700 text-carbon-400 hover:text-white text-xs font-mono transition-colors cursor-pointer"
      title="Open Keyboard Shortcuts Reference (?)"
    >
      <i class="pi pi-compass text-xs"></i>
    </button>
    <!-- Global Quick-Create Menu -->
    <div class="relative">
      <button
        type="button"
        @click="appStore.toggleQuickCreate()"
        class="flex items-center gap-1.5 px-3 py-1 rounded-md bg-electric-600 hover:bg-electric-500 text-white text-xs font-semibold shadow-sm transition-all cursor-pointer"
        title="Global Quick Action (C / Ctrl+K)"
      >
        <i class="pi pi-plus text-xs"></i>
        <span>Create</span>
        <i class="pi pi-chevron-down text-[10px] transition-transform duration-200" :class="appStore.quickCreateOpen ? 'rotate-180' : ''"></i>
      </button>

      <!-- Quick Create Dropdown Menu -->
      <div
        v-if="appStore.quickCreateOpen"
        class="absolute right-0 mt-2 w-56 bg-carbon-900 border border-carbon-700 rounded-xl shadow-2xl z-50 overflow-hidden text-xs py-1"
      >
        <div class="px-3 py-1.5 text-[10px] uppercase font-bold text-carbon-400 border-b border-carbon-800 tracking-wider">
          Quick Actions
        </div>
        <button
          type="button"
          @click="handleQuickNewProfile"
          class="w-full px-3 py-2 text-left hover:bg-carbon-800 text-carbon-100 flex items-center justify-between cursor-pointer transition-colors"
        >
          <div class="flex items-center gap-2">
            <i class="pi pi-folder-plus text-electric-400"></i>
            <span class="font-medium">New Sync Profile</span>
          </div>
          <kbd class="px-1.5 py-0.5 rounded bg-carbon-850 text-carbon-400 border border-carbon-700 text-[10px] font-mono">N</kbd>
        </button>
        <button
          type="button"
          @click="handleQuickNewRemote"
          class="w-full px-3 py-2 text-left hover:bg-carbon-800 text-carbon-100 flex items-center justify-between cursor-pointer transition-colors"
        >
          <div class="flex items-center gap-2">
            <i class="pi pi-cloud-upload text-emerald-400"></i>
            <span class="font-medium">Connect Remote</span>
          </div>
          <kbd class="px-1.5 py-0.5 rounded bg-carbon-850 text-carbon-400 border border-carbon-700 text-[10px] font-mono">R</kbd>
        </button>
        <div class="border-t border-carbon-800 my-1"></div>
        <button
          type="button"
          @click="handleOpenShortcuts"
          class="w-full px-3 py-1.5 text-left hover:bg-carbon-800 text-carbon-400 hover:text-carbon-200 flex items-center justify-between cursor-pointer transition-colors"
        >
          <div class="flex items-center gap-2">
            <i class="pi pi-compass text-carbon-400"></i>
            <span>Keyboard Shortcuts</span>
          </div>
          <kbd class="px-1.5 py-0.5 rounded bg-carbon-850 text-carbon-400 border border-carbon-700 text-[10px] font-mono">?</kbd>
        </button>
      </div>
    </div>

    <!-- Unified Safety & Review Alert Trigger -->
    <button
      v-if="hasSafetyAlert"
      type="button"
      @click="handleOpenSafetyReview"
      class="flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-xs font-semibold transition-colors animate-pulse cursor-pointer"
      :class="safetyAlertDetails.badgeClass"
      :title="safetyAlertDetails.title"
    >
      <i :class="safetyAlertDetails.icon"></i>
      <span>{{ safetyAlertDetails.label }}</span>
    </button>

    <!-- Sync Action Button -->
    <button
      type="button"
      @click="handleRunSync"
      :disabled="!fsmStore.canTrigger"
      class="flex items-center gap-2 px-3 py-1.5 rounded-md text-xs font-bold transition-all shadow-md cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
      :class="fsmStore.canTrigger
        ? 'bg-electric-600 hover:bg-electric-500 text-white shadow-electric-900/30'
        : 'bg-carbon-800 text-carbon-500 border border-carbon-700'"
      :title="'Trigger sync for ' + (profilesStore.activeProfile?.name || 'active profile')"
    >
      <i class="pi pi-play text-xs"></i>
      <span class="truncate max-w-[140px] sm:max-w-[200px] xl:max-w-[260px]">Sync: {{ profilesStore.activeProfile?.name || 'Profile' }}</span>
    </button>

    <!-- Bandwidth Throttling Popover -->
    <BandwidthPopover ref="bandwidthPopoverRef" />

  </div>
</template>
