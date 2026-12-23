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

const safetyMenuOpen = ref(false)
const safetyMenuRef = ref<HTMLElement | null>(null)

interface SafetyAlertItem {
  key: string
  profileId?: string
  profileName: string
  isOtherProfile: boolean
  tab: 'conflicts' | 'deletions' | 'resync'
  label: string
  badgeLabel: string
  count: number
  badgeClass: string
  icon: string
  title: string
}

function resolveProfileName(profileId?: string): string {
  if (!profileId) return 'Active Profile'
  return profilesStore.profiles.find((p) => p.id === profileId)?.name || profileId
}

const safetyAlerts = computed<SafetyAlertItem[]>(() => {
  const alerts: SafetyAlertItem[] = []
  const selectedId = profilesStore.selectedProfileId || fsmStore.activeProfileId || ''

  const hasActiveReviewSession =
    reviewStore.hasActiveReview || telemetryStore.hasReview || fsmStore.pendingReview
  if (hasActiveReviewSession) {
    const profileId =
      reviewStore.session?.profile_id ||
      telemetryStore.telemetry?.review_profile_id ||
      selectedId ||
      undefined
    const isResync = reviewStore.session?.condition === 'RESYNC_BASELINE'
    const count = reviewStore.pendingConflictsCount || 0
    const isOtherProfile = !!profileId && !!selectedId && profileId !== selectedId
    alerts.push({
      key: `review:${profileId || 'default'}:${isResync ? 'resync' : 'conflicts'}`,
      profileId,
      profileName: resolveProfileName(profileId),
      isOtherProfile,
      tab: isResync ? 'resync' : 'conflicts',
      label: isResync
        ? 'Resync Review'
        : count > 0
          ? `Safety Review (${count})`
          : 'Review Required',
      badgeLabel: isResync ? 'Resync Baseline' : 'Conflict Review',
      count,
      badgeClass: isResync
        ? 'bg-cyan-950 border-cyan-600 text-cyan-300 hover:bg-cyan-900'
        : 'bg-amber-950 border-amber-600 text-amber-300 hover:bg-amber-900',
      icon: isResync ? 'pi pi-shield' : 'pi pi-exclamation-triangle',
      title: isResync
        ? 'Resync baseline review barrier active'
        : 'Open Safety & Conflict Review Modal',
    })
  }

  if (telemetryStore.hasPendingDeletions) {
    const pd = telemetryStore.pendingDeletions
    const profileId = pd?.profile_id || undefined
    const isResync = pd?.condition === 'RESYNC_BASELINE'
    const count = pd?.total_count || pd?.files?.length || 0
    const isOtherProfile = !!profileId && !!selectedId && profileId !== selectedId
    const key = `deletions:${profileId || 'default'}:${isResync ? 'resync' : 'deletions'}`
    // Avoid duplicating an identical resync alert already emitted from the active review session
    const dupResync =
      isResync && alerts.some((a) => a.tab === 'resync' && a.profileId === profileId)
    if (!dupResync) {
      alerts.push({
        key,
        profileId,
        profileName: resolveProfileName(profileId),
        isOtherProfile,
        tab: isResync ? 'resync' : 'deletions',
        label: isResync ? 'Resync Review' : `Review Deletions (${count})`,
        badgeLabel: isResync ? 'Resync Baseline' : 'Mass Deletions',
        count,
        badgeClass: isResync
          ? 'bg-cyan-950 border-cyan-600 text-cyan-300 hover:bg-cyan-900'
          : 'bg-rose-950 border-rose-600 text-rose-300 hover:bg-rose-900',
        icon: 'pi pi-shield',
        title: isResync
          ? 'Resync baseline review barrier active'
          : 'Inspect and authorize pending mass deletions',
      })
    }
  }

  return alerts
})

const hasSafetyAlert = computed(() => safetyAlerts.value.length > 0)

const safetyAlertDetails = computed(() => {
  const alerts = safetyAlerts.value
  if (alerts.length === 0) {
    return {
      tab: 'conflicts' as const,
      label: 'Review Required',
      badgeClass: 'bg-amber-950 border-amber-600 text-amber-300 hover:bg-amber-900',
      icon: 'pi pi-exclamation-triangle',
      title: 'Open Safety & Conflict Review Modal',
    }
  }
  if (alerts.length === 1) {
    const a = alerts[0]
    return {
      tab: a.tab,
      label: a.isOtherProfile ? `${a.label} · ${a.profileName}` : a.label,
      badgeClass: a.badgeClass,
      icon: a.icon,
      title: a.isOtherProfile
        ? `${a.title} (profile: ${a.profileName})`
        : a.title,
    }
  }
  return {
    tab: alerts[0].tab,
    label: `Safety Reviews (${alerts.length})`,
    badgeClass: 'bg-amber-950 border-amber-600 text-amber-300 hover:bg-amber-900',
    icon: 'pi pi-exclamation-triangle',
    title: 'Multiple profiles have pending safety reviews — click to select one',
  }
})

function openSafetyAlert(alert: SafetyAlertItem) {
  safetyMenuOpen.value = false
  reviewStore.openModal(alert.profileId, alert.tab)
}

function handleOpenSafetyReview() {
  if (safetyAlerts.value.length === 1) {
    openSafetyAlert(safetyAlerts.value[0])
    return
  }
  if (safetyAlerts.value.length > 1) {
    safetyMenuOpen.value = !safetyMenuOpen.value
    return
  }
  reviewStore.openModal(undefined, 'conflicts')
}

function handleSafetyClickOutside(event: MouseEvent) {
  if (!safetyMenuOpen.value) return
  if (safetyMenuRef.value && !safetyMenuRef.value.contains(event.target as Node)) {
    safetyMenuOpen.value = false
  }
}

function handleSafetyKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && safetyMenuOpen.value) {
    safetyMenuOpen.value = false
  }
}

onMounted(() => {
  document.addEventListener('mousedown', handleSafetyClickOutside)
  document.addEventListener('keydown', handleSafetyKeydown)
})

onUnmounted(() => {
  document.removeEventListener('mousedown', handleSafetyClickOutside)
  document.removeEventListener('keydown', handleSafetyKeydown)
})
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

    <!-- Unified Safety & Review Alert Trigger (Direct or Multi-Profile Dropdown) -->
    <div v-if="hasSafetyAlert" ref="safetyMenuRef" class="relative">
      <button
        type="button"
        @click="handleOpenSafetyReview"
        class="flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-xs font-semibold transition-colors animate-pulse cursor-pointer"
        :class="safetyAlertDetails.badgeClass"
        :title="safetyAlertDetails.title"
        :aria-haspopup="safetyAlerts.length > 1 ? 'menu' : undefined"
        :aria-expanded="safetyAlerts.length > 1 ? safetyMenuOpen : undefined"
      >
        <i :class="safetyAlertDetails.icon"></i>
        <span class="max-w-[200px] truncate">{{ safetyAlertDetails.label }}</span>
        <i
          v-if="safetyAlerts.length > 1"
          class="pi pi-chevron-down text-[10px] transition-transform duration-200"
          :class="safetyMenuOpen ? 'rotate-180' : ''"
        ></i>
      </button>

      <!-- Pending Safety CTAs Dropdown -->
      <div
        v-if="safetyMenuOpen && safetyAlerts.length > 1"
        class="absolute right-0 mt-2 w-72 bg-carbon-900 border border-carbon-700 rounded-xl shadow-2xl z-50 overflow-hidden text-xs py-1"
      >
        <div class="px-3 py-1.5 text-[10px] uppercase font-bold text-carbon-400 border-b border-carbon-800 tracking-wider flex items-center justify-between">
          <span>Pending Safety Reviews</span>
          <span class="text-carbon-500 font-mono">{{ safetyAlerts.length }}</span>
        </div>
        <button
          v-for="alert in safetyAlerts"
          :key="alert.key"
          type="button"
          @click="openSafetyAlert(alert)"
          class="w-full px-3 py-2 text-left hover:bg-carbon-800 text-carbon-100 flex items-center justify-between gap-2 cursor-pointer transition-colors"
        >
          <div class="flex items-start gap-2 min-w-0">
            <i
              :class="[
                alert.icon,
                'text-xs mt-0.5 shrink-0',
                alert.tab === 'resync'
                  ? 'text-cyan-400'
                  : alert.tab === 'deletions'
                    ? 'text-rose-400'
                    : 'text-amber-400',
              ]"
            ></i>
            <div class="min-w-0">
              <div class="font-semibold text-carbon-100 truncate">
                {{ alert.profileName }}
              </div>
              <div class="text-[10px] text-carbon-400 flex items-center gap-1.5">
                <span>{{ alert.badgeLabel }}</span>
                <span v-if="alert.isOtherProfile" class="px-1 py-0.2 rounded bg-carbon-800 border border-carbon-700 text-carbon-300 font-mono">
                  other profile
                </span>
              </div>
            </div>
          </div>
          <span
            v-if="alert.count > 0"
            class="px-1.5 py-0.5 rounded bg-carbon-950 border border-carbon-700 text-[10px] font-mono text-carbon-300 shrink-0"
          >
            {{ alert.count }}
          </span>
        </button>
      </div>
    </div>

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
