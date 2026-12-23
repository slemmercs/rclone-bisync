import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import ModalTransferDock from './ModalTransferDock.vue'
import { useTransfersStore } from '../stores/transfers'
import { useProfilesStore } from '../stores/profiles'
import { api } from '../api/client'

vi.mock('../api/client', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
  },
}))

const DialogStub = {
  props: ['visible', 'header'],
  emits: ['update:visible'],
  template: `<div v-if="visible" data-testid="dialog"><slot /></div>`,
}

describe('ModalTransferDock.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('safely renders job when stats is missing/undefined', () => {
    const store = useTransfersStore()
    store.isDockOpen = true
    store.jobs = [
      {
        id: 'xfer-no-stats',
        operation: 'copy',
        status: 'running',
        src_fs: 'src:',
        dst_fs: 'dst:',
        rc_group: 'grp-1',
        stats: undefined as any,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
    ]

    const wrapper = mount(ModalTransferDock, {
      global: { stubs: { Dialog: DialogStub } },
    })

    expect(wrapper.text()).toContain('0 / 0 files')
  })

  it('disables Refresh button and shows spinner while loading', () => {
    const store = useTransfersStore()
    store.isDockOpen = true
    store.loading = true

    const wrapper = mount(ModalTransferDock, {
      global: { stubs: { Dialog: DialogStub } },
    })

    const refreshBtn = wrapper.findAll('button').find((b) => b.text().includes('Refresh'))
    expect(refreshBtn?.attributes('disabled')).toBeDefined()
    expect(refreshBtn?.find('i.pi-spin.pi-spinner').exists()).toBe(true)
  })

  it('disables Cancel button and shows Cancelling… while cancelJob is in flight', async () => {
    let resolveCancel!: (val: any) => void
    vi.mocked(api.post).mockImplementationOnce(() => new Promise((r) => { resolveCancel = r }))
    vi.mocked(api.get).mockResolvedValueOnce({ jobs: [] })

    const store = useTransfersStore()
    store.isDockOpen = true
    store.jobs = [
      {
        id: 'xfer-cancel-me',
        operation: 'copy',
        status: 'running',
        src_fs: 'src:',
        dst_fs: 'dst:',
        rc_group: 'grp-2',
        stats: { transfers: 1, total_transfers: 2 } as any,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
    ]

    const wrapper = mount(ModalTransferDock, {
      global: { stubs: { Dialog: DialogStub } },
    })

    const cancelBtn = wrapper.findAll('button').find((b) => b.text().trim() === 'Cancel')
    expect(cancelBtn).toBeDefined()
    await cancelBtn!.trigger('click')
    await wrapper.vm.$nextTick()

    expect(cancelBtn!.text()).toBe('Cancelling…')
    expect(cancelBtn!.attributes('disabled')).toBeDefined()

    resolveCancel({ id: 'xfer-cancel-me', status: 'cancelled' })
    await Promise.resolve()
  })

  it('resolves blocking_profile_id to friendly profile name with raw ID fallback', () => {
    const store = useTransfersStore()
    const profilesStore = useProfilesStore()
    profilesStore.profiles = [{ id: 'prof_sandbox', name: 'Sandbox Primary Sync' } as any]
    store.isDockOpen = true
    store.jobs = [
      {
        id: 'xfer-blocked-known',
        operation: 'copy',
        status: 'waiting_for_sync',
        blocking_profile_id: 'prof_sandbox',
        src_fs: 'src:',
        dst_fs: 'dst:',
        rc_group: 'grp-3',
        stats: { transfers: 0, total_transfers: 0 } as any,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
      {
        id: 'xfer-blocked-unknown',
        operation: 'copy',
        status: 'waiting_for_sync',
        blocking_profile_id: 'prof_deleted',
        src_fs: 'src:',
        dst_fs: 'dst:',
        rc_group: 'grp-4',
        stats: { transfers: 0, total_transfers: 0 } as any,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
    ]

    const wrapper = mount(ModalTransferDock, {
      global: { stubs: { Dialog: DialogStub } },
    })

    expect(wrapper.text()).toContain('blocked by Sandbox Primary Sync')
    expect(wrapper.text()).toContain('blocked by prof_deleted')
  })
})
