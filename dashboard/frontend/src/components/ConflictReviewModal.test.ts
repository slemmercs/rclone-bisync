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

  it('dismissing modal via Dismiss button invokes reviewStore.dismissSession and emits dismiss (FINDING-FE-26)', async () => {
    const reviewStore = useReviewStore()
    const { useFSMStore } = await import('../stores/fsm')
    const fsmStore = useFSMStore()

    fsmStore.setActiveProfile('prod-profile')
    fsmStore.transitionState('prod-profile', 'REVIEW_REQUIRED', 'review requested')

    reviewStore.session = {
      id: 'session-to-dismiss-abc',
      profile_id: 'prod-profile',
      status: 'REVIEWING',
      conflicts: [],
      deletions: [],
    } as any

    const dismissSpy = vi.spyOn(reviewStore, 'dismissSession').mockImplementation(async () => {
      reviewStore.session = null
      fsmStore.transitionState('prod-profile', 'IDLE', 'review session dismissed')
    })

    const wrapper = mount(ConflictReviewModal, {
      props: {
        visible: true,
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

    // Find Dismiss button
    const dismissButton = wrapper.findAll('button').find(b => b.text() === 'Dismiss')
    expect(dismissButton).toBeDefined()

    await dismissButton!.trigger('click')

    expect(dismissSpy).toHaveBeenCalledWith('session-to-dismiss-abc')
    expect(wrapper.emitted('dismiss')).toBeTruthy()
    expect(wrapper.emitted('update:visible')?.[0]).toEqual([false])
    expect(fsmStore.currentState).toBe('IDLE')
  })

  it('closing modal when no active session exists cleans up dangling REVIEW_REQUIRED FSM state', async () => {
    const reviewStore = useReviewStore()
    const { useFSMStore } = await import('../stores/fsm')
    const fsmStore = useFSMStore()

    fsmStore.setActiveProfile('default')
    fsmStore.transitionState('default', 'REVIEW_REQUIRED', 'orphaned state')

    reviewStore.session = null

    const wrapper = mount(ConflictReviewModal, {
      props: {
        visible: true,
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

    // Close modal via close() method
    ;(wrapper.vm as any).close()

    expect(wrapper.emitted('update:visible')?.[0]).toEqual([false])
    expect(fsmStore.currentState).toBe('IDLE')
  })

  it('displays Token Ready and dispatches confirmed live resync via profilesStore.triggerSync for zero-delta RESYNC_BASELINE', async () => {
    const reviewStore = useReviewStore()
    const telemetryStore = useTelemetryStore()
    const { useProfilesStore } = await import('../stores/profiles')
    const profilesStore = useProfilesStore()

    reviewStore.session = null
    telemetryStore.pendingDeletions = {
      has_deletions: false,
      total_count: 0,
      source: 'resync_preview',
      target_action: 'resync',
      condition: 'RESYNC_BASELINE',
      profile_id: 'prof_sandbox',
      zero_delta: true,
      confirmation_token: 'abc123def456',
      files: [],
    }

    const triggerSyncSpy = vi.spyOn(profilesStore, 'triggerSync').mockResolvedValue({ status: 'ok' })
    vi.spyOn(telemetryStore, 'fetchPendingDeletions').mockResolvedValue(telemetryStore.pendingDeletions)
    vi.spyOn(telemetryStore, 'fetchTelemetry').mockResolvedValue(null as any)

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

    expect(wrapper.text()).toContain('Token Ready')
    expect(wrapper.text()).toContain('Zero-Delta verified')

    const confirmBaselineBtn = wrapper.findAll('button').find(b => b.text().includes('Confirm Resync Baseline'))
    expect(confirmBaselineBtn).toBeDefined()

    await confirmBaselineBtn!.trigger('click')
    await wrapper.vm.$nextTick()

    const confirmApplyBtn = wrapper.findAll('button').find(b => b.text().includes('Confirm & Apply'))
    expect(confirmApplyBtn).toBeDefined()

    await confirmApplyBtn!.trigger('click')
    await wrapper.vm.$nextTick()

    expect(triggerSyncSpy).toHaveBeenCalledWith({
      resync: true,
      confirmationToken: 'abc123def456',
      profileId: 'prof_sandbox',
    })
    expect(mockToast.success).toHaveBeenCalledWith('Confirmed resync baseline initialization started.', 'Resync Started')
    expect(wrapper.emitted('update:visible')?.[0]).toEqual([false])
  })

  it('guards Rollback Applied Actions behind confirmation dialog and invokes reviewStore.rollbackSession on confirm (UX-04)', async () => {
    const reviewStore = useReviewStore()

    reviewStore.session = {
      id: 'session-applied-42',
      profile_id: 'prod-profile',
      status: 'APPLIED',
      conflicts: [],
      deletions: [],
      wal_actions: [{ id: 'wal-1', action: 'delete', path: 'old.txt' }],
    } as any

    const rollbackSpy = vi.spyOn(reviewStore, 'rollbackSession').mockImplementation(async () => {
      reviewStore.session = null
    })

    const wrapper = mount(ConflictReviewModal, {
      props: {
        visible: true,
      },
      global: {
        plugins: [pinia, PrimeVue],
        stubs: {
          Dialog: {
            props: ['visible', 'header'],
            template: '<div v-if="visible" class="dialog-stub" :data-header="header"><slot /></div>',
          },
        },
      },
    })

    await wrapper.vm.$nextTick()

    const rollbackBtn = wrapper.find('[data-testid="rollback-actions-btn"]')
    expect(rollbackBtn.exists()).toBe(true)

    await rollbackBtn.trigger('click')
    await wrapper.vm.$nextTick()

    // Confirmation dialog must be open; rollbackSession must NOT have been called yet
    expect(rollbackSpy).not.toHaveBeenCalled()
    const confirmBtn = wrapper.find('[data-testid="confirm-rollback-btn"]')
    expect(confirmBtn.exists()).toBe(true)

    await confirmBtn.trigger('click')
    await wrapper.vm.$nextTick()

    expect(rollbackSpy).toHaveBeenCalledTimes(1)
    expect(mockToast.success).toHaveBeenCalledWith(
      'Applied review actions rolled back from pre-mutation backups.',
      'Rollback Complete'
    )
    expect(wrapper.emitted('update:visible')?.[0]).toEqual([false])
  })

  it('polls pendingDeletions while waiting for async resync confirmation token and enables Confirm button once ready', async () => {
    vi.useFakeTimers()
    try {
      const reviewStore = useReviewStore()
      const telemetryStore = useTelemetryStore()

      reviewStore.session = null
      telemetryStore.pendingDeletions = null

      vi.spyOn(reviewStore, 'fetchActiveReview').mockResolvedValue(undefined as any)
      const fetchPendingSpy = vi.spyOn(telemetryStore, 'fetchPendingDeletions').mockImplementation(async () => {
        const data = {
          condition: 'RESYNC_BASELINE',
          profile_id: 'prof_backup',
          zero_delta: true,
          confirmation_token: 'tok-ready-123',
          ticket_id: 'tok-ready-123',
          files: [],
          total_count: 0,
        } as any
        telemetryStore.pendingDeletions = data
        return data
      })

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
      expect(wrapper.text()).toContain('Running baseline dry-run preview... waiting for confirmation token.')

      await vi.advanceTimersByTimeAsync(1500)
      await wrapper.vm.$nextTick()

      expect(fetchPendingSpy).toHaveBeenCalled()
      expect(wrapper.text()).toContain('Zero-Delta verified')
      const confirmBaselineBtn = wrapper.findAll('button').find(b => b.text().includes('Confirm Resync Baseline'))
      expect(confirmBaselineBtn).toBeDefined()

      // Polling stops once token arrives
      const callsAfterToken = fetchPendingSpy.mock.calls.length
      await vi.advanceTimersByTimeAsync(3000)
      expect(fetchPendingSpy.mock.calls.length).toBe(callsAfterToken)

      wrapper.unmount()
    } finally {
      vi.useRealTimers()
    }
  })

  it('deduplicates synthetic resync fallback items and displays full relative paths without misleading Size: --', async () => {
    const reviewStore = useReviewStore()
    const telemetryStore = useTelemetryStore()

    reviewStore.session = null
    telemetryStore.pendingDeletions = {
      count: 4,
      total_count: 4,
      files: [
        'archive/obsolete_metrics.csv',
        'archive/obsolete_metrics.csv',
        '  ',
        'documents/legacy_specs_2024.pdf',
      ],
      condition: 'RESYNC_BASELINE',
    } as any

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

    const badges = wrapper.findAll('.preview-only-badge')
    expect(badges.length).toBe(2)
    expect(badges[0].attributes('title')).toContain('Read-only preview from telemetry')
    expect(wrapper.text()).toContain('archive/obsolete_metrics.csv')
    expect(wrapper.text()).toContain('documents/legacy_specs_2024.pdf')
    expect(wrapper.text()).toContain('Path-only telemetry preview')
    expect(wrapper.text()).not.toContain('Size: --')
  })

  it('does not start polling if modal closes while retryResyncPreview is pending (SEC-P2-01)', async () => {
    vi.useFakeTimers()
    try {
      const reviewStore = useReviewStore()
      const telemetryStore = useTelemetryStore()
      const { useProfilesStore } = await import('../stores/profiles')
      const profilesStore = useProfilesStore()

      reviewStore.session = null
      reviewStore.targetProfileId = 'prof_sandbox'
      telemetryStore.pendingDeletions = null

      let resolvePreview!: () => void
      vi.spyOn(profilesStore, 'triggerResyncPreview').mockImplementation(
        () =>
          new Promise((resolve) => {
            resolvePreview = () => resolve({ status: 'ok', profile_id: 'prof_sandbox', msg: 'queued' })
          })
      )
      const fetchReviewSpy = vi.spyOn(reviewStore, 'fetchActiveReview').mockResolvedValue(undefined as any)
      const fetchPendingSpy = vi.spyOn(telemetryStore, 'fetchPendingDeletions').mockResolvedValue(null as any)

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
      const retryPromise = (wrapper.vm as any).retryResyncPreview()
      await wrapper.setProps({ visible: false })
      await wrapper.vm.$nextTick()

      fetchReviewSpy.mockClear()
      fetchPendingSpy.mockClear()

      resolvePreview()
      await retryPromise
      await vi.advanceTimersByTimeAsync(4500)

      expect(fetchReviewSpy).not.toHaveBeenCalled()
      expect(fetchPendingSpy).not.toHaveBeenCalled()
      wrapper.unmount()
    } finally {
      vi.useRealTimers()
    }
  })

  it('skips overlapping poll ticks while a previous resync poll is still in flight (SEC-P2-02)', async () => {
    vi.useFakeTimers()
    try {
      const reviewStore = useReviewStore()
      const telemetryStore = useTelemetryStore()

      reviewStore.session = null
      telemetryStore.pendingDeletions = null

      let resolvePoll!: () => void
      vi.spyOn(reviewStore, 'fetchActiveReview').mockResolvedValue(undefined as any)
      const fetchPendingSpy = vi.spyOn(telemetryStore, 'fetchPendingDeletions').mockImplementation(
        () =>
          new Promise((resolve) => {
            resolvePoll = () => resolve(null as any)
          })
      )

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
      await vi.advanceTimersByTimeAsync(1500)
      expect(fetchPendingSpy).toHaveBeenCalledTimes(1)

      // Advance two more ticks while first request is still pending
      await vi.advanceTimersByTimeAsync(3000)
      expect(fetchPendingSpy).toHaveBeenCalledTimes(1)

      resolvePoll()
      await Promise.resolve()
      await Promise.resolve()
      wrapper.unmount()
    } finally {
      vi.useRealTimers()
    }
  })
})
