import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import FilterSimulatorPanel from './FilterSimulatorPanel.vue'

const simulateFiltersMock = vi.fn()
const triggerResyncPreviewMock = vi.fn()
const openModalMock = vi.fn()

vi.mock('../../stores/profiles', () => ({
  useProfilesStore: () => ({
    simulateFilters: simulateFiltersMock,
    triggerResyncPreview: triggerResyncPreviewMock,
  }),
}))

vi.mock('../../stores/review', () => ({
  useReviewStore: () => ({
    openModal: openModalMock,
  }),
}))

describe('FilterSimulatorPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    simulateFiltersMock.mockResolvedValue({
      valid: true,
      included_count: 2,
      excluded_count: 1,
      skipped_count: 0,
      items: [],
    })
    triggerResyncPreviewMock.mockResolvedValue({
      status: 'resync_preview_scheduled',
      profile_id: 'prof_1',
      msg: 'Resync preview dry-run enqueued',
    })
  })

  it('inserts preset rules without duplicating existing excludes and runs simulation', async () => {
    const wrapper = mount(FilterSimulatorPanel, {
      props: {
        profileId: 'prof_1',
        initialExcludes: ['*.tmp', 'custom.log'],
      },
    })

    await wrapper.get('[data-testid="preset-chip-office-lockfiles"]').trigger('click')
    await flushPromises()

    const textarea = wrapper.get('[data-testid="simulator-exclude-input"]').element as HTMLTextAreaElement
    const lines = textarea.value.split('\n')
    expect(lines.filter((l) => l === '*.tmp')).toHaveLength(1)
    expect(lines).toContain('custom.log')
    expect(lines).toContain('~$*.docx')
    expect(simulateFiltersMock).toHaveBeenCalledTimes(1)
    expect(simulateFiltersMock).toHaveBeenCalledWith(
      expect.objectContaining({
        profile_id: 'prof_1',
        exclude_patterns: expect.arrayContaining(['*.tmp', 'custom.log', '~$*.docx']),
      })
    )
  })

  it('removes preset rules cleanly when toggled off', async () => {
    const wrapper = mount(FilterSimulatorPanel, {
      props: {
        profileId: 'prof_1',
        initialExcludes: ['custom.log', '.DS_Store', 'Thumbs.db', 'desktop.ini', '._*', '.Spotlight-V100/**', '.Trashes/**'],
      },
    })

    await wrapper.get('[data-testid="preset-chip-os-metadata"]').trigger('click')
    await flushPromises()

    const textarea = wrapper.get('[data-testid="simulator-exclude-input"]').element as HTMLTextAreaElement
    expect(textarea.value).toBe('custom.log')
  })

  it('shows --resync warning when baseline profile excludes change and opens preview modal', async () => {
    const wrapper = mount(FilterSimulatorPanel, {
      props: {
        profileId: 'prof_1',
        initialExcludes: ['*.bak'],
        baselineExcludes: ['*.bak'],
        hasSyncBaseline: true,
      },
    })

    expect(wrapper.find('[data-testid="simulator-resync-warning"]').exists()).toBe(false)

    await wrapper.get('[data-testid="preset-chip-git-build"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="simulator-resync-warning"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="simulator-resync-warning"]').text()).toContain('Save configuration first')
    await wrapper.get('[data-testid="simulator-resync-preview-btn"]').trigger('click')
    await flushPromises()
    expect(triggerResyncPreviewMock).toHaveBeenCalledWith('prof_1')
    expect(openModalMock).toHaveBeenCalledWith('prof_1', 'resync')
    expect(triggerResyncPreviewMock.mock.invocationCallOrder[0]).toBeLessThan(
      openModalMock.mock.invocationCallOrder[0]
    )
  })

  it('shows error and does not open review modal when triggerResyncPreview fails', async () => {
    triggerResyncPreviewMock.mockRejectedValueOnce(new Error('sync already in progress'))
    const wrapper = mount(FilterSimulatorPanel, {
      props: {
        profileId: 'prof_1',
        initialExcludes: ['*.bak'],
        baselineExcludes: ['*.bak'],
        hasSyncBaseline: true,
      },
    })

    await wrapper.get('[data-testid="preset-chip-git-build"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="simulator-resync-preview-btn"]').trigger('click')
    await flushPromises()

    expect(triggerResyncPreviewMock).toHaveBeenCalledWith('prof_1')
    expect(openModalMock).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('sync already in progress')
  })

  it('hides --resync warning for profiles without sync baseline', async () => {
    const wrapper = mount(FilterSimulatorPanel, {
      props: {
        profileId: 'prof_new',
        initialExcludes: [],
        baselineExcludes: [],
        hasSyncBaseline: false,
      },
    })

    await wrapper.get('[data-testid="preset-chip-git-build"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="simulator-resync-warning"]').exists()).toBe(false)
  })

  it('SEC-P2-01: ignores stale out-of-order simulation responses and disables chips while loading', async () => {
    let resolveFirst!: (val: any) => void
    let resolveSecond!: (val: any) => void
    simulateFiltersMock
      .mockImplementationOnce(() => new Promise((r) => { resolveFirst = r }))
      .mockImplementationOnce(() => new Promise((r) => { resolveSecond = r }))

    const wrapper = mount(FilterSimulatorPanel, {
      props: {
        profileId: 'prof_1',
        initialExcludes: [],
      },
    })

    const firstRun = wrapper.get('button.bg-electric-600').trigger('click')
    await wrapper.vm.$nextTick()
    expect((wrapper.get('[data-testid="preset-chip-office-lockfiles"]').element as HTMLButtonElement).disabled).toBe(true)

    const secondRun = (wrapper.vm as any).runSimulation()
    resolveSecond({ valid: true, included_count: 9, excluded_count: 0, skipped_count: 0, items: [] })
    await secondRun
    await flushPromises()
    expect(wrapper.text()).toContain('9 Inc')

    resolveFirst({ valid: true, included_count: 1, excluded_count: 0, skipped_count: 0, items: [] })
    await firstRun
    await flushPromises()
    expect(wrapper.text()).toContain('9 Inc')
    expect(wrapper.text()).not.toContain('1 Inc')
  })

  it('SEC-P2-02: resets excludes and clears stale results when profileId or initialExcludes change', async () => {
    const wrapper = mount(FilterSimulatorPanel, {
      props: {
        profileId: 'prof_1',
        initialExcludes: ['*.tmp'],
      },
    })

    await wrapper.get('[data-testid="preset-chip-office-lockfiles"]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('2 Inc')

    await wrapper.setProps({ profileId: 'prof_2', initialExcludes: ['*.bak'] })
    await flushPromises()

    const textarea = wrapper.get('[data-testid="simulator-exclude-input"]').element as HTMLTextAreaElement
    expect(textarea.value).toBe('*.bak')
    expect(wrapper.text()).not.toContain('2 Inc')

    await wrapper.setProps({ initialExcludes: ['*.bak', '*.log'] })
    await flushPromises()
    expect(textarea.value).toBe('*.bak\n*.log')
  })
})
