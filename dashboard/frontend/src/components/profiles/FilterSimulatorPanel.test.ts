import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import FilterSimulatorPanel from './FilterSimulatorPanel.vue'

const simulateFiltersMock = vi.fn()
const openModalMock = vi.fn()

vi.mock('../../stores/profiles', () => ({
  useProfilesStore: () => ({
    simulateFilters: simulateFiltersMock,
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
    await wrapper.get('[data-testid="simulator-resync-preview-btn"]').trigger('click')
    expect(openModalMock).toHaveBeenCalledWith('prof_1', 'resync')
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
})
