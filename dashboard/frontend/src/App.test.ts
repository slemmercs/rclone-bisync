import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import App from './App.vue'
import { useReviewStore } from './stores/review'
import { useProfilesStore } from './stores/profiles'
import { useRemotesStore } from './stores/remotes'

// Mock global fetch to prevent actual network calls during mount
vi.stubGlobal('fetch', vi.fn().mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ profiles: [], status: 'ok', success: true }), {
  status: 200,
  headers: { 'Content-Type': 'application/json' },
}))))

describe('App.vue - Modal Visibility Single Source of Truth (FINDING-FE-28)', () => {
  let pinia: ReturnType<typeof createPinia>

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    vi.clearAllMocks()
  })

  function createWrapper() {
    return mount(App, {
      global: {
        plugins: [PrimeVue, ToastService, pinia],
        stubs: {
          AppHeader: {
            template: `
              <header class="app-header-stub">
                <button id="btn-open-review" @click="$emit('openReview')">Open Review</button>
                <button id="btn-open-profiles" @click="$emit('openProfiles')">Open Profiles</button>
                <button id="btn-open-wizard" @click="$emit('openRemoteWizard')">Open Wizard</button>
              </header>
            `,
          },
          ViewFleet: { template: '<div>ViewFleet</div>' },
          ViewTelemetry: { template: '<div>ViewTelemetry</div>' },
          ViewRemotes: { template: '<div>ViewRemotes</div>' },
          ViewExplorer: { template: '<div>ViewExplorer</div>' },
          ViewAudit: { template: '<div>ViewAudit</div>' },
          LogDock: { template: '<div>LogDock</div>' },
          ConflictReviewModal: {
            props: ['visible', 'initialTab'],
            template: '<div v-if="visible" class="review-modal-stub"><button id="btn-close-review" @click="$emit(\'update:visible\', false)">Close Review</button></div>',
          },
          ProfileManagerModal: {
            props: ['visible', 'initialTab', 'initialProfile'],
            template: '<div v-if="visible" class="profiles-modal-stub"><button id="btn-close-profiles" @click="$emit(\'update:visible\', false)">Close Profiles</button><button id="btn-profile-to-wizard" @click="$emit(\'open-remote-wizard\')">Switch to Wizard</button></div>',
          },
          ModalDaemonLogs: true,
          HelpDrawer: true,
          ModalSystemHealth: true,
          ModalGlobalSettings: true,
          ModalMcp: true,
          ModalRemoteWizard: true,
          ModalQueueManager: true,
          ModalPendingDeletions: true,
          ModalKeyboardShortcuts: true,
          ModalIntegrityVerify: true,
          Toast: true,
        },
      },
    })
  }

  it('coordinates ConflictReviewModal visibility solely via reviewStore', async () => {
    const wrapper = createWrapper()
    const reviewStore = useReviewStore()

    // Initially closed
    expect(reviewStore.modalOpen).toBe(false)
    expect(wrapper.find('.review-modal-stub').exists()).toBe(false)

    // Opening via AppHeader trigger
    await wrapper.find('#btn-open-review').trigger('click')
    expect(reviewStore.modalOpen).toBe(true)
    expect(wrapper.find('.review-modal-stub').exists()).toBe(true)

    // Closing via modal update:visible event
    await wrapper.find('#btn-close-review').trigger('click')
    expect(reviewStore.modalOpen).toBe(false)
    expect(wrapper.find('.review-modal-stub').exists()).toBe(false)

    // Direct store mutation reflects in template without local ref desync
    reviewStore.openModal()
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.review-modal-stub').exists()).toBe(true)

    reviewStore.closeModal()
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.review-modal-stub').exists()).toBe(false)
  })

  it('coordinates ProfileManagerModal visibility solely via profilesStore', async () => {
    const wrapper = createWrapper()
    const profilesStore = useProfilesStore()

    // Initially closed
    expect(profilesStore.profileManagerOpen).toBe(false)
    expect(wrapper.find('.profiles-modal-stub').exists()).toBe(false)

    // Opening via AppHeader trigger
    await wrapper.find('#btn-open-profiles').trigger('click')
    expect(profilesStore.profileManagerOpen).toBe(true)
    expect(wrapper.find('.profiles-modal-stub').exists()).toBe(true)

    // Closing via modal update:visible event
    await wrapper.find('#btn-close-profiles').trigger('click')
    expect(profilesStore.profileManagerOpen).toBe(false)
    expect(wrapper.find('.profiles-modal-stub').exists()).toBe(false)

    // Transitioning from Profile Manager to Remote Wizard closes profile manager and opens wizard
    const remotesStore = useRemotesStore()
    profilesStore.openProfileManager('create')
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.profiles-modal-stub').exists()).toBe(true)

    await wrapper.find('#btn-profile-to-wizard').trigger('click')
    expect(profilesStore.profileManagerOpen).toBe(false)
    expect(remotesStore.wizardOpen).toBe(true)
  })
})
