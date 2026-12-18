import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import ConflictReviewModal from './ConflictReviewModal.vue'
import { useReviewStore } from '../stores/review'
import { useTelemetryStore } from '../stores/telemetry'

const mockToast = {
  success: vi.fn(),
  error: vi.fn(),
  warn: vi.fn(),
  info: vi.fn(),
}

vi.mock('../composables/useToastNotification', () => ({
  useToastNotification: () => mockToast,
}))

describe('ConflictReviewModal (FINDING-FE-21)', () => {
  let pinia: ReturnType<typeof createPinia>

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    vi.restoreAllMocks()
    vi.clearAllMocks()
  })

  it('renders synthetic resync fallback items as read-only preview and forbids staging decisions without a server session', async () => {
    const reviewStore = useReviewStore()
    const telemetryStore = useTelemetryStore()

    // 1. Arrange: No active server session, but telemetry has pending deletions
    reviewStore.session = null
    telemetryStore.pendingDeletions = {
      count: 2,
      total_count: 2,
      files: ['folder/file1.txt', 'folder/file2.txt'],
      condition: 'RESYNC_BASELINE',
    } as any

    const stageDecisionSpy = vi.spyOn(reviewStore, 'stageDecision')

    const wrapper = mount(ConflictReviewModal, {
      props: {
        visible: true,
        initialTab: 'resync',
      },
      global: {
        plugins: [pinia, PrimeVue],
        stubs: {
          Dialog: {
            template: '<div class="dialog-stub"><slot name="header" /><slot /></div>',
          },
        },
      },
    })

    // Allow watch handler on visible to resolve
    await wrapper.vm.$nextTick()

    // Assert that the items are rendered as read-only preview
    const previewBadges = wrapper.findAll('.preview-only-badge')
    expect(previewBadges.length).toBe(2)

    // Ensure action triage buttons (Keep Local / Keep Remote) are NOT rendered for synthetic items
    const keepLocalButtons = wrapper.findAll('button').filter(b => b.text().includes('Keep Local'))
    expect(keepLocalButtons.length).toBe(0)

    // Direct invocation guard check (e.g. if invoked programmatically)
    await (wrapper.vm as any).stageCandidateDecision('conflict', 'resync-file-0', 'keep-local')
    expect(mockToast.warn).toHaveBeenCalled()
    expect(stageDecisionSpy).not.toHaveBeenCalled()
  })

  it('permits interactive triage when candidate items belong to an active server review session', async () => {
    const reviewStore = useReviewStore()
    const telemetryStore = useTelemetryStore()

    // Arrange: Valid server review session with conflict item
    reviewStore.session = {
      id: 'session-valid-999',
      profile_id: 'prod-profile',
      status: 'REVIEWING',
      condition: 'RESYNC_BASELINE',
      conflicts: [
        {
          id: 'server-cand-1',
          name: 'active-conflict.txt',
          path: 'active-conflict.txt',
          condition: 'RESYNC_BASELINE',
        },
      ],
      deletions: [],
    } as any
    telemetryStore.pendingDeletions = null

    const stageDecisionSpy = vi.spyOn(reviewStore, 'stageDecision').mockResolvedValue()

    const wrapper = mount(ConflictReviewModal, {
      props: {
        visible: true,
        initialTab: 'resync',
      },
      global: {
        plugins: [pinia, PrimeVue],
        stubs: {
          Dialog: {
            template: '<div class="dialog-stub"><slot name="header" /><slot /></div>',
          },
        },
      },
    })

    await wrapper.vm.$nextTick()

    // Assert: No preview badges rendered
    expect(wrapper.findAll('.preview-only-badge').length).toBe(0)

    // Assert: Keep Local and Keep Remote buttons exist
    const keepLocalButtons = wrapper.findAll('button').filter(b => b.text().includes('Keep Local'))
    expect(keepLocalButtons.length).toBeGreaterThan(0)

    // Act: Click Keep Local
    await keepLocalButtons[0].trigger('click')

    // Assert: stageDecision was invoked with server-issued ID
    expect(stageDecisionSpy).toHaveBeenCalledWith('conflict', 'server-cand-1', 'keep-local')
  })
})
