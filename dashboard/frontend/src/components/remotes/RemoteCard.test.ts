import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import RemoteCard from './RemoteCard.vue'

vi.mock('../../api/client', () => ({
  api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() },
}))

function mountCard(remote: Record<string, any>, extraProps: Record<string, any> = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  return mount(RemoteCard, {
    props: { remote, ...extraProps },
    global: { plugins: [pinia] },
  })
}

describe('RemoteCard quota visualization', () => {
  it('renders capacity bar and hides trash badge when trashed is zero', () => {
    const wrapper = mountCard({
      name: 'gdrive',
      type: 'drive',
      quota_status: 'ok',
      about: { total: 1000, used: 400, free: 600, trashed: 0 },
    })
    expect(wrapper.find('[data-testid="remote-quota-bar"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="remote-trash-badge"]').exists()).toBe(false)
  })

  it('shows trash badge conditionally when trashed > 0', () => {
    const wrapper = mountCard({
      name: 'gdrive',
      type: 'drive',
      quota_status: 'ok',
      about: { total: 1000, used: 400, free: 600, trashed: 120 },
    })
    expect(wrapper.find('[data-testid="remote-trash-badge"]').exists()).toBe(true)
  })

  it('shows unmetered state for backends without quota limits', () => {
    const wrapper = mountCard({
      name: 's3bucket',
      type: 's3',
      quota_status: 'unsupported',
      about: {},
    })
    expect(wrapper.find('[data-testid="remote-quota-unmetered"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('Quota: Unmetered')
  })

  it('shows subtle error indicator when quota lookup fails', () => {
    const wrapper = mountCard({
      name: 'broken',
      type: 'drive',
      quota_status: 'error',
      quota_error: 'rate limited',
      about: {},
    })
    expect(wrapper.find('[data-testid="remote-quota-error"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('Quota unavailable')
  })

  it('emits cleanup event when Empty Trash is clicked and disables while cleaning', async () => {
    const wrapper = mountCard({
      name: 'gdrive',
      type: 'drive',
      can_cleanup: true,
      quota_status: 'ok',
      about: { total: 1000, used: 400, free: 600, trashed: 120 },
    })
    const btn = wrapper.find('[data-testid="remote-cleanup-btn"]')
    expect(btn.exists()).toBe(true)
    await btn.trigger('click')
    expect(wrapper.emitted('cleanup')).toEqual([['gdrive']])

    const busy = mountCard(
      {
        name: 'gdrive',
        type: 'drive',
        can_cleanup: true,
        quota_status: 'ok',
        about: { total: 1000, used: 400, free: 600, trashed: 120 },
      },
      { cleaning: true }
    )
    expect(busy.find('[data-testid="remote-cleanup-btn"]').attributes('disabled')).toBeDefined()
  })

  it('hides Empty Trash button when backend reports can_cleanup=false', () => {
    const wrapper = mountCard({
      name: 'boxremote',
      type: 'box',
      can_cleanup: false,
      quota_status: 'ok',
      about: { total: 1000, used: 400, free: 600, trashed: 120 },
    })
    expect(wrapper.find('[data-testid="remote-trash-badge"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="remote-cleanup-btn"]').exists()).toBe(false)
  })
})
