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

  it('renders side-by-side local/remote metadata with Newer/Larger badges and missing hash fallback (#222)', async () => {
    const reviewStore = useReviewStore()
    reviewStore.session = {
      id: 'session-meta-222',
      profile_id: 'prof_docs',
      status: 'REVIEWING',
      conflicts: [
        {
          id: 'cand-meta-1',
          profile_id: 'prof_docs',
          name: 'report.md',
          path: 'docs/report.md',
          local_size: 4096,
          local_mod_time: '2026-12-26T12:00:00Z',
          remote_size: 1024,
          remote_mod_time: '2026-12-25T10:00:00Z',
          condition: 'BOTH_MODIFIED',
          resolved: false,
        },
      ],
      deletions: [],
    } as any

    const wrapper = mount(ConflictReviewModal, {
      props: {
        visible: true,
        initialTab: 'conflicts',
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

    const localMeta = wrapper.get('[data-testid="conflict-meta-local"]')
    const remoteMeta = wrapper.get('[data-testid="conflict-meta-remote"]')

    expect(localMeta.text()).toContain('4.0 KB')
    expect(localMeta.text()).toContain('Newer')
    expect(localMeta.text()).toContain('Larger')
    expect(localMeta.text()).toContain('Unavailable')

    expect(remoteMeta.text()).toContain('1.0 KB')
    expect(remoteMeta.text()).not.toContain('Newer')
    expect(remoteMeta.text()).not.toContain('Larger')
    expect(remoteMeta.text()).toContain('Unavailable')

    wrapper.unmount()
  })

  it('launches Compare Hashes and Preview modals via Explorer APIs while preserving staged selections (#222)', async () => {
    const reviewStore = useReviewStore()
    const { useProfilesStore } = await import('../stores/profiles')
    const { useExplorerStore } = await import('../stores/explorer')
    const profilesStore = useProfilesStore()
    const explorerStore = useExplorerStore()

    profilesStore.profiles = [
      { id: 'prof_docs', name: 'Docs Sync', remote: 'gdrive', local_path: '/tmp/docs' } as any,
    ]
    profilesStore.selectedProfileId = 'prof_docs'

    reviewStore.session = {
      id: 'session-inspect-222',
      profile_id: 'prof_docs',
      status: 'REVIEWING',
      conflicts: [
        {
          id: 'cand-inspect-1',
          profile_id: 'prof_docs',
          name: 'notes.txt',
          path: 'notes.txt',
          local_size: 2048,
          local_mod_time: '2026-12-26T12:00:00Z',
          remote_size: 2048,
          remote_mod_time: '2026-12-26T11:00:00Z',
          condition: 'BOTH_MODIFIED',
          decision: 'keep-local',
          resolved: false,
        },
      ],
      deletions: [],
    } as any

    const compareSpy = vi.spyOn(explorerStore, 'compareFiles').mockResolvedValue({
      algorithm: 'md5',
      matches: false,
      clusters: [[0], [1]],
      items: [
        { remote: 'local', path: 'notes.txt', name: 'notes.txt', size: 2048, primary_hash: '11112222333344445555666677778888' },
        { remote: 'gdrive:', path: 'notes.txt', name: 'notes.txt', size: 2048, primary_hash: 'aaaabbbbccccddddeeeeffff00001111' },
      ],
    } as any)

    const previewSpy = vi.spyOn(explorerStore, 'previewFile').mockResolvedValue({
      remote: 'local',
      path: 'notes.txt',
      name: 'notes.txt',
      size: 2048,
      mime_type: 'text/plain',
      content: 'hello local',
      truncated: false,
      is_binary: false,
      is_pdf: false,
    } as any)

    const wrapper = mount(ConflictReviewModal, {
      props: {
        visible: true,
        initialTab: 'conflicts',
      },
      global: {
        plugins: [pinia, PrimeVue],
        stubs: {
          Dialog: {
            template: '<div class="dialog-stub"><slot name="header" /><slot /></div>',
          },
          ModalCompare: {
            props: ['visible', 'comparison'],
            template: '<div v-if="visible" data-testid="modal-compare-stub">{{ comparison?.algorithm }}</div>',
          },
          ModalFilePreview: {
            props: ['visible', 'preview'],
            template: '<div v-if="visible" data-testid="modal-preview-stub">{{ preview?.content }}</div>',
          },
        },
      },
    })

    await wrapper.vm.$nextTick()

    ;(wrapper.vm as any).selectedConflictIds.add('cand-inspect-1')

    await wrapper.get('[data-testid="compare-hashes-btn"]').trigger('click')
    await wrapper.vm.$nextTick()
    await Promise.resolve()

    expect(compareSpy).toHaveBeenCalledWith([
      { remote: 'local', path: 'notes.txt', profile_id: 'prof_docs' },
      { remote: 'gdrive:', path: 'notes.txt', profile_id: 'prof_docs' },
    ], 'prof_docs')
    expect(wrapper.find('[data-testid="modal-compare-stub"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="conflict-hash-delta"]').text()).toContain('Hashes Differ (MD5)')

    await wrapper.get('[data-testid="preview-local-btn"]').trigger('click')
    await wrapper.vm.$nextTick()
    await Promise.resolve()
    expect(previewSpy).toHaveBeenCalledWith('local', 'notes.txt', 'prof_docs')
    expect(wrapper.find('[data-testid="modal-preview-stub"]').exists()).toBe(true)

    await wrapper.get('[data-testid="preview-remote-btn"]').trigger('click')
    await wrapper.vm.$nextTick()
    await Promise.resolve()
    expect(previewSpy).toHaveBeenCalledWith('gdrive:', 'notes.txt', 'prof_docs')

    expect((wrapper.vm as any).selectedConflictIds.has('cand-inspect-1')).toBe(true)
    expect(reviewStore.session?.conflicts[0].decision).toBe('keep-local')

    wrapper.unmount()
  })

  it('handles HTTP 200 compare error envelopes without caching empty hashes and joins remote_path (BUG-2, BUG-5)', async () => {
    const reviewStore = useReviewStore()
    const { useProfilesStore } = await import('../stores/profiles')
    const { useExplorerStore } = await import('../stores/explorer')
    const profilesStore = useProfilesStore()
    const explorerStore = useExplorerStore()

    profilesStore.profiles = [
      { id: 'prof_sub', name: 'Subfolder', remote: 'gdrive', remote_path: 'Backups/Work', local_path: '/tmp/work' } as any,
    ]
    profilesStore.selectedProfileId = 'prof_sub'
    reviewStore.session = {
      id: 'session-err-222',
      profile_id: 'prof_sub',
      status: 'REVIEWING',
      conflicts: [
        {
          id: 'cand-err-1',
          profile_id: 'prof_sub',
          name: 'report.md',
          path: 'docs/report.md',
          local_size: 100,
          local_mod_time: '2026-12-26T12:00:00Z',
          remote_size: 100,
          remote_mod_time: '2026-12-26T11:00:00Z',
          condition: 'BOTH_MODIFIED',
          resolved: false,
        },
      ],
      deletions: [],
    } as any

    const compareSpy = vi.spyOn(explorerStore, 'compareFiles').mockResolvedValue({
      status: 'error',
      error: 'access denied',
    } as any)

    const wrapper = mount(ConflictReviewModal, {
      props: { visible: true, initialTab: 'conflicts' },
      global: {
        plugins: [pinia, PrimeVue],
        stubs: {
          Dialog: { template: '<div class="dialog-stub"><slot name="header" /><slot /></div>' },
          ModalCompare: {
            props: ['visible', 'error'],
            template: '<div v-if="visible" data-testid="modal-compare-err">{{ error }}</div>',
          },
          ModalFilePreview: true,
        },
      },
    })

    await wrapper.vm.$nextTick()
    await wrapper.get('[data-testid="compare-hashes-btn"]').trigger('click')
    await wrapper.vm.$nextTick()
    await Promise.resolve()

    expect(compareSpy).toHaveBeenCalledWith([
      { remote: 'local', path: 'docs/report.md', profile_id: 'prof_sub' },
      { remote: 'gdrive:', path: 'Backups/Work/docs/report.md', profile_id: 'prof_sub' },
    ], 'prof_sub')
    expect(wrapper.get('[data-testid="modal-compare-err"]').text()).toContain('access denied')
    expect(wrapper.find('[data-testid="conflict-hash-delta"]').exists()).toBe(false)

    wrapper.unmount()
  })

  it('ignores stale out-of-order preview responses (BUG-3)', async () => {
    const reviewStore = useReviewStore()
    const { useProfilesStore } = await import('../stores/profiles')
    const { useExplorerStore } = await import('../stores/explorer')
    const profilesStore = useProfilesStore()
    const explorerStore = useExplorerStore()

    profilesStore.profiles = [{ id: 'prof_race', name: 'Race', remote: 'gdrive', local_path: '/tmp/race' } as any]
    reviewStore.session = {
      id: 'session-race-222',
      profile_id: 'prof_race',
      status: 'REVIEWING',
      conflicts: [
        { id: 'c1', profile_id: 'prof_race', name: 'a.txt', path: 'a.txt', local_size: 10, local_mod_time: '', remote_size: 10, remote_mod_time: '', condition: 'BOTH_MODIFIED', resolved: false },
        { id: 'c2', profile_id: 'prof_race', name: 'b.txt', path: 'b.txt', local_size: 20, local_mod_time: '', remote_size: 20, remote_mod_time: '', condition: 'BOTH_MODIFIED', resolved: false },
      ],
      deletions: [],
    } as any

    let resolveFirst!: (val: any) => void
    const previewSpy = vi.spyOn(explorerStore, 'previewFile')
      .mockImplementationOnce(() => new Promise((res) => { resolveFirst = res }))
      .mockResolvedValueOnce({ remote: 'local', path: 'b.txt', name: 'b.txt', content: 'NEW_B' } as any)

    const wrapper = mount(ConflictReviewModal, {
      props: { visible: true, initialTab: 'conflicts' },
      global: {
        plugins: [pinia, PrimeVue],
        stubs: {
          Dialog: { template: '<div class="dialog-stub"><slot name="header" /><slot /></div>' },
          ModalCompare: true,
          ModalFilePreview: {
            props: ['visible', 'preview'],
            template: '<div v-if="visible" data-testid="modal-preview-race">{{ preview?.content }}</div>',
          },
        },
      },
    })

    await wrapper.vm.$nextTick()
    const btns = wrapper.findAll('[data-testid="preview-local-btn"]')
    await btns[0].trigger('click')
    await btns[1].trigger('click')
    await wrapper.vm.$nextTick()
    await Promise.resolve()

    expect(previewSpy).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[data-testid="modal-preview-race"]').text()).toBe('NEW_B')

    resolveFirst({ remote: 'local', path: 'a.txt', name: 'a.txt', content: 'STALE_A' })
    await Promise.resolve()
    await wrapper.vm.$nextTick()
    expect(wrapper.get('[data-testid="modal-preview-race"]').text()).toBe('NEW_B')

    wrapper.unmount()
  })

  it('renders clear Suggested label, reason, formatted size, and Overrides suggestion badge for pending deletions', async () => {
    const reviewStore = useReviewStore()
    reviewStore.session = {
      id: 'session-del-clarity',
      profile_id: 'prof_sandbox',
      status: 'REVIEWING',
      conflicts: [],
      deletions: [
        {
          id: 'del-1',
          name: 'legacy_specs_2024.pdf',
          path: 'documents/legacy_specs_2024.pdf',
          source: 'remote',
          size: 158290,
          decision: 'accept-delete',
          resolved: false,
          recommendation: {
            suggested_action: 'restore-item',
            confidence: 0.75,
            risk: 'MEDIUM',
            primary_reason: 'Large document deleted remotely; consider keeping local copy.',
          },
        },
      ],
    } as any

    const wrapper = mount(ConflictReviewModal, {
      props: { visible: true, initialTab: 'deletions' },
      global: {
        plugins: [pinia, PrimeVue],
        stubs: {
          Dialog: { template: '<div class="dialog-stub"><slot name="header" /><slot /></div>' },
        },
      },
    })

    await wrapper.vm.$nextTick()

    expect(wrapper.get('[data-testid="deletion-recommendation-badge"]').text()).toContain('Suggested: Restore Item · 75% conf')
    expect(wrapper.get('[data-testid="deletion-override-badge"]').text()).toContain('Overrides suggestion')
    expect(wrapper.text()).toContain('154.6 KB')
    expect(wrapper.text()).toContain('Large document deleted remotely; consider keeping local copy.')
    expect(wrapper.text()).toContain('MEDIUM RISK')

    wrapper.unmount()
  })
})
