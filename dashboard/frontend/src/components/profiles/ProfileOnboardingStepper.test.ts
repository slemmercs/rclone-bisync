import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import ProfileOnboardingStepper from './ProfileOnboardingStepper.vue'
import { api } from '../../api/client'

vi.mock('../../api/client', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
  },
}))

describe('ProfileOnboardingStepper', () => {
  const profile = {
    id: 'prof_1',
    name: 'Docs',
    local_path: '/tmp/docs',
    remote: 'gdrive',
    remote_path: 'docs',
  }

  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('guides through mkdir, canary seeding, and resync preview', async () => {
    vi.mocked(api.get).mockResolvedValueOnce({
      profile_id: 'prof_1',
      local_path: '/tmp/docs',
      local_exists: false,
      local_canary: false,
      remote: 'gdrive',
      remote_path: 'docs',
      remote_exists: false,
      remote_canary: false,
    })
    vi.mocked(api.post)
      .mockResolvedValueOnce({
        profile_id: 'prof_1',
        local_path: '/tmp/docs',
        local_exists: true,
        local_canary: false,
        remote: 'gdrive',
        remote_path: 'docs',
        remote_exists: true,
        remote_canary: false,
      })
      .mockResolvedValueOnce({
        profile_id: 'prof_1',
        local_path: '/tmp/docs',
        local_exists: true,
        local_canary: true,
        remote: 'gdrive',
        remote_path: 'docs',
        remote_exists: true,
        remote_canary: true,
      })
      .mockResolvedValueOnce({ status: 'resync_preview_scheduled' })

    const wrapper = mount(ProfileOnboardingStepper, { props: { profile } })
    await flushPromises()

    expect(api.get).toHaveBeenCalledWith('/api/profiles/prof_1/onboarding/preflight')

    await wrapper.get('[data-testid="onboarding-mkdir-btn"]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/api/profiles/prof_1/onboarding/mkdir', { side: 'both' })

    await wrapper.get('[data-testid="onboarding-seed-btn"]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/api/profiles/prof_1/onboarding/seed-canaries')

    await wrapper.get('[data-testid="onboarding-preview-btn"]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledWith('/api/profiles/prof_1/resync/preview')
    expect(wrapper.text()).toContain('Preview Scheduled')
  })
})
