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
import Toast from 'primevue/toast'


import { useAppStore } from './stores/app'
import { useProfilesStore } from './stores/profiles'
import { useTelemetryStore } from './stores/telemetry'
import { useRemotesStore } from './stores/remotes'
import { useDedupeStore } from './stores/dedupe'
import { useQueueStore } from './stores/queue'
import { useReviewStore } from './stores/review'
import { useLogsStore } from './stores/logs'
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
const showReviewModal = ref<boolean>(false)
const showProfilesModal = ref<boolean>(false)
const profilesStore = useProfilesStore()
const telemetryStore = useTelemetryStore()
const queueStore = useQueueStore()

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
  if (!appStore.isPollingPaused) {
    telemetryStore.startPolling(3000)
    queueStore.startPolling(3000)
  }
})

onUnmounted(() => {
  telemetryStore.stopPolling()
  queueStore.stopPolling()
})
</script>

<template>
  <div class="min-h-screen bg-carbon-950 text-carbon-50 flex flex-col font-sans selection:bg-electric-500/30 selection:text-electric-300">
    <!-- Main Sticky Cockpit Header -->
    <AppHeader
      :activeTab="activeTab"
      @update:activeTab="(tab) => (activeTab = tab)"
      @openReview="showReviewModal = true"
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
      :visible="showReviewModal || reviewStore.modalOpen"
      :initial-tab="reviewStore.activeTab"
      @update:visible="(val) => { showReviewModal = val; reviewStore.modalOpen = val }"
    />
    <ProfileManagerModal
      :visible="showProfilesModal || profilesStore.profileManagerOpen"
      :initial-tab="profilesStore.profileManagerTab"
      :initial-profile="profilesStore.editingProfile"
      @update:visible="(val) => { showProfilesModal = val; if (!val) profilesStore.closeProfileManager() }"
      @open-remote-wizard="showProfilesModal = false; profilesStore.closeProfileManager(); remotesStore.openWizard()"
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
    <Toast position="bottom-right" />



  </div>

</template>


