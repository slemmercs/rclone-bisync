<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import AppHeader from './components/AppHeader.vue'
import ViewFleet from './views/ViewFleet.vue'
import ViewTelemetry from './views/ViewTelemetry.vue'
import ViewRemotes from './views/ViewRemotes.vue'
import ViewExplorer from './views/ViewExplorer.vue'
import ViewAudit from './views/ViewAudit.vue'
import LogDock from './components/LogDock.vue'
import ConflictReviewModal from './components/ConflictReviewModal.vue'
import ProfileManagerModal from './components/ProfileManagerModal.vue'
import ModalDaemonLogs from './components/ModalDaemonLogs.vue'
import HelpDrawer from './components/HelpDrawer.vue'
import ModalSystemHealth from './components/ModalSystemHealth.vue'
import ModalGlobalSettings from './components/ModalGlobalSettings.vue'
import ModalMcp from './components/ModalMcp.vue'
import ModalRemoteWizard from './components/ModalRemoteWizard.vue'
import ModalQueueManager from './components/ModalQueueManager.vue'
import ModalPendingDeletions from './components/ModalPendingDeletions.vue'
import ModalKeyboardShortcuts from './components/ModalKeyboardShortcuts.vue'
import ModalIntegrityVerify from './components/ModalIntegrityVerify.vue'
import ModalTransferDock from './components/ModalTransferDock.vue'
import ModalTransferDryRun from './components/ModalTransferDryRun.vue'
import FirstRunOnboardingModal from './components/FirstRunOnboardingModal.vue'
import Dialog from 'primevue/dialog'
import Toast from 'primevue/toast'


import { useAppStore } from './stores/app'
import { useProfilesStore } from './stores/profiles'
import { useTelemetryStore } from './stores/telemetry'
import { useRemotesStore } from './stores/remotes'
import { useDedupeStore } from './stores/dedupe'
import { useQueueStore } from './stores/queue'
import { useReviewStore } from './stores/review'
import { useLogsStore } from './stores/logs'
import { useTransfersStore } from './stores/transfers'
import { useKeyboardShortcuts } from './composables/useKeyboardShortcuts'


const appStore = useAppStore()
const remotesStore = useRemotesStore()
const dedupeStore = useDedupeStore()
const reviewStore = useReviewStore()
const logsStore = useLogsStore()
const activeTab = computed({
  get: () => appStore.activeTab,
  set: (val: string) => appStore.switchTab(val)
})
const profilesStore = useProfilesStore()
const telemetryStore = useTelemetryStore()
const queueStore = useQueueStore()
const transfersStore = useTransfersStore()
const confirmingInitialResync = ref(false)

const ONBOARDING_DISMISSED_KEY = 'bisync_onboarding_dismissed'
const initialProfilesChecked = ref(false)
const onboardingDismissed = ref(
  typeof window !== 'undefined' && window.localStorage.getItem(ONBOARDING_DISMISSED_KEY) === '1'
)

const showFirstRunOnboarding = computed(
  () =>
    initialProfilesChecked.value &&
    !profilesStore.error &&
    profilesStore.profiles.length === 0 &&
    !onboardingDismissed.value &&
    !remotesStore.wizardOpen &&
    !profilesStore.profileManagerOpen
)

function dismissFirstRunOnboarding() {
  onboardingDismissed.value = true
  if (typeof window !== 'undefined') {
    window.localStorage.setItem(ONBOARDING_DISMISSED_KEY, '1')
  }
}

watch(
  () => profilesStore.profiles.length,
  (len) => {
    if (len > 0 && initialProfilesChecked.value) {
      onboardingDismissed.value = true
    }
  }
)

async function handleConfirmInitialResync() {
  const prompt = profilesStore.pendingResyncPrompt
  if (!prompt || confirmingInitialResync.value) return
  confirmingInitialResync.value = true
  const profileId = prompt.profileId
  profilesStore.clearPendingResyncPrompt()
  try {
    const res = await profilesStore.triggerSync({ resync: true, profileId })
    if (res?.status === 'resync_preview_required') {
      await telemetryStore.fetchPendingDeletions()
      reviewStore.openModal(profileId, 'resync')
    }
  } catch (err) {
    console.error('Failed to start resync preview:', err)
  } finally {
    confirmingInitialResync.value = false
  }
}

watch(
  () => appStore.activeTab,
  (tab) => {
    logsStore.autoCollapseForTelemetry(tab === 'telemetry')
  },
  { immediate: true }
)

useKeyboardShortcuts({
  onOpenProfiles: () => {
    profilesStore.openProfileManager('list')
  },
  onOpenRemoteWizard: () => {
    remotesStore.openWizard()
  },
  onOpenReview: () => {
    reviewStore.openModal()
  },
})

onMounted(async () => {
  appStore.initPolling()
  await profilesStore.fetchProfiles()
  if (!profilesStore.error && profilesStore.profiles.length === 0 && !onboardingDismissed.value) {
    await remotesStore.fetchRemotes()
  }
  initialProfilesChecked.value = true
  if (!appStore.isPollingPaused) {
    telemetryStore.startPolling(3000)
    queueStore.startPolling(3000)
    transfersStore.startPolling(3000)
  }
})

onUnmounted(() => {
  telemetryStore.stopPolling()
  queueStore.stopPolling()
  transfersStore.stopPolling()
})
</script>

<template>
  <div class="min-h-screen bg-carbon-950 text-carbon-50 flex flex-col font-sans selection:bg-electric-500/30 selection:text-electric-300">
    <!-- Main Sticky Cockpit Header -->
    <AppHeader
      :activeTab="activeTab"
      @update:activeTab="(tab) => (activeTab = tab)"
      @openReview="reviewStore.openModal()"
      @openProfiles="profilesStore.openProfileManager('list')"
      @openRemoteWizard="remotesStore.openWizard()"
    />

    <!-- View Workspace Container with Dynamic Log Dock Clearance -->
    <main
      class="flex-1 p-6 max-w-7xl w-full mx-auto transition-all duration-200"
      :class="{
        'pb-16': logsStore.dockHeightPreset === 'collapsed',
        'pb-68': logsStore.dockHeightPreset === 'docked',
        'pb-[26rem]': logsStore.dockHeightPreset === 'expanded',
      }"
    >
      <ViewFleet v-if="activeTab === 'fleet'" />
      <ViewTelemetry v-else-if="activeTab === 'telemetry'" />
      <ViewRemotes v-else-if="activeTab === 'remotes'" />
      <ViewExplorer v-else-if="activeTab === 'explorer'" />
      <ViewAudit v-else-if="activeTab === 'audit'" />
    </main>

    <!-- Pinned Streaming Log Dock (Unified Bottom Bar) -->
    <LogDock />

    <!-- Interactive Modals -->
    <ConflictReviewModal
      :visible="reviewStore.modalOpen"
      :initial-tab="reviewStore.activeTab"
      @update:visible="(val) => { if (!val) reviewStore.closeModal(); else reviewStore.modalOpen = true }"
      @dismiss="reviewStore.closeModal()"
    />
    <ProfileManagerModal
      :visible="profilesStore.profileManagerOpen"
      :initial-tab="profilesStore.profileManagerTab"
      :initial-profile="profilesStore.editingProfile"
      @update:visible="(val) => { if (!val) profilesStore.closeProfileManager() }"
      @open-remote-wizard="profilesStore.closeProfileManager(); remotesStore.openWizard()"
    />
    <ModalDaemonLogs />
    <HelpDrawer />
    <ModalSystemHealth />
    <ModalGlobalSettings />
    <ModalMcp />
    <ModalRemoteWizard />
    <ModalQueueManager />
    <ModalPendingDeletions />
    <ModalKeyboardShortcuts />
    <ModalIntegrityVerify />
    <ModalTransferDock />
    <ModalTransferDryRun />
    <FirstRunOnboardingModal
      :visible="showFirstRunOnboarding"
      :remotes-count="remotesStore.remotes.length"
      @connect-remote="remotesStore.openWizard()"
      @create-profile="profilesStore.openProfileManager('create')"
      @dismiss="dismissFirstRunOnboarding"
    />
    <Dialog
      :visible="Boolean(profilesStore.pendingResyncPrompt)"
      @update:visible="(val) => { if (!val) profilesStore.clearPendingResyncPrompt() }"
      modal
      header="Initial Resync Required"
      :style="{ width: '32rem' }"
      class="bg-carbon-900 border border-carbon-800 rounded-xl text-slate-200"
    >
      <div class="space-y-3 text-xs text-slate-300">
        <div class="p-3 rounded-lg bg-amber-500/10 border border-amber-500/30 text-amber-200 flex items-start gap-2.5">
          <i class="pi pi-exclamation-triangle text-amber-400 mt-0.5 shrink-0"></i>
          <span>{{ profilesStore.pendingResyncPrompt?.msg }}</span>
        </div>
        <p class="text-carbon-400">
          Proceeding will run a safe dry-run resync preview first. No files will be overwritten until you review and confirm the baseline.
        </p>
      </div>
      <template #footer>
        <div class="flex items-center justify-end gap-2">
          <button
            type="button"
            @click="profilesStore.clearPendingResyncPrompt()"
            class="px-3 py-1.5 rounded-lg bg-carbon-850 hover:bg-carbon-800 text-carbon-300 text-xs font-semibold cursor-pointer transition-colors"
          >
            Cancel
          </button>
          <button
            type="button"
            :disabled="confirmingInitialResync"
            @click="handleConfirmInitialResync"
            class="px-3 py-1.5 rounded-lg bg-cyan-600 hover:bg-cyan-500 disabled:opacity-50 text-white text-xs font-semibold cursor-pointer transition-colors flex items-center gap-1.5"
          >
            <i class="pi pi-refresh text-xs"></i>
            <span>Start Resync Preview</span>
          </button>
        </div>
      </template>
    </Dialog>
    <Toast position="bottom-right" />



  </div>

</template>


