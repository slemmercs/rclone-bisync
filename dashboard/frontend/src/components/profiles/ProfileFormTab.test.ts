import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import ProfileFormTab from './ProfileFormTab.vue'

vi.mock('../../composables/useToastNotification', () => ({
  useToastNotification: () => ({
    success: vi.fn(),
    error: vi.fn(),
    warn: vi.fn(),
    info: vi.fn(),
  }),
}))

describe('ProfileFormTab sub-tabs & validation indicator (UX-P3-01)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('hides the General required-field error dot until Save is attempted on a new profile', async () => {
    const wrapper = mount(ProfileFormTab, {
      props: {
        isCreate: true,
        profile: {
          id: 'prof_new',
          name: '',
          local_path: '~/Sync',
          remote: 'gdrive',
          remote_path: '',
          flags: { provider_options: {} },
          safety: { max_delete_percent: 10, failure_threshold: 3, canary_validation: true },
          exclude_patterns: [],
        },
        normalizedRemotes: [{ name: 'gdrive', type: 'drive' }],
      },
      global: {
        stubs: {
          FlagsBuilder: true,
          FilterSimulatorPanel: true,
        },
      },
    })

    // Error dot must NOT show on untouched Create form
    expect(wrapper.find('[data-testid="tab-dot-general-error"]').exists()).toBe(false)

    // Switch to Safety & Filters tab and click Save
    await wrapper.find('[data-testid="form-section-tab-safety"]').trigger('click')
    expect(wrapper.find('[data-testid="form-section-safety"]').isVisible()).toBe(true)

    const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('Save Configuration'))
    expect(saveBtn).toBeDefined()
    await saveBtn!.trigger('click')

    // Error dot should now appear on General tab
    expect(wrapper.find('[data-testid="tab-dot-general-error"]').exists()).toBe(true)
    expect(wrapper.emitted('save')).toBeTruthy()
  })
})
