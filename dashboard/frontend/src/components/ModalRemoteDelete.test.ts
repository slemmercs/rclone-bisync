import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import ModalRemoteDelete from './ModalRemoteDelete.vue'
import { useRemotesStore } from '../stores/remotes'
import { useProfilesStore } from '../stores/profiles'
import type { Profile } from '../types/models'

describe('ModalRemoteDelete.vue - Active Sync Profile Reference Safeguards (FINDING-FE-24)', () => {
  let pinia: ReturnType<typeof createPinia>

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    vi.clearAllMocks()
  })

  function createWrapper(propsData: {
    visible?: boolean
    remote?: any
    descendants?: any[]
  } = {}) {
    return mount(ModalRemoteDelete, {
      props: {
        visible: propsData.visible ?? true,
        remote: propsData.remote ?? { name: 'gdrive', type: 'drive', underlying_path: 'root/folder' },
        descendants: propsData.descendants ?? [],
      },
      global: {
        plugins: [PrimeVue, pinia],
        stubs: {
          Dialog: {
            props: ['visible'],
            template: `
              <div v-if="visible" class="p-dialog-mock">
                <div class="header-slot"><slot name="header" /></div>
                <div class="content-slot"><slot /></div>
              </div>
            `,
          },
        },
      },
    })
  }

  it('allows remote deletion when no sync profiles reference the target remote', async () => {
    const profilesStore = useProfilesStore()
    const remotesStore = useRemotesStore()
    profilesStore.profiles = [
      { id: 'prof-1', name: 'Work sync', remote: 's3_backup', local_path: '/data', enabled: true } as Profile,
    ]

    const deleteRemoteSpy = vi.spyOn(remotesStore, 'deleteRemote').mockResolvedValue({} as any)
    const wrapper = createWrapper({ remote: { name: 'gdrive', type: 'drive' } })

    expect(wrapper.text()).not.toContain('Deletion Blocked: Active Profile Reference')
    expect(wrapper.text()).toContain('Permanent Removal Safeguard')

    const deleteBtn = wrapper.findAll('button').find(b => b.text().includes('Permanently Delete Remote'))
    expect(deleteBtn).toBeDefined()
    expect(deleteBtn!.attributes('disabled')).toBeUndefined()

    await deleteBtn!.trigger('click')
    expect(deleteRemoteSpy).toHaveBeenCalledWith('gdrive')
    expect(wrapper.emitted('deleted')).toEqual([['gdrive']])
    expect(wrapper.emitted('update:visible')).toEqual([[false]])
  })

  it('blocks deletion when an active sync profile references the remote', async () => {
    const profilesStore = useProfilesStore()
    const remotesStore = useRemotesStore()
    profilesStore.profiles = [
      { id: 'prof-1', name: 'Drive Backup', remote: 'gdrive:', local_path: '/home/user/docs', enabled: true } as Profile,
      { id: 'prof-2', name: 'Other Sync', remote: 's3', local_path: '/other', enabled: false } as Profile,
    ]

    const deleteRemoteSpy = vi.spyOn(remotesStore, 'deleteRemote').mockResolvedValue({} as any)
    const wrapper = createWrapper({ remote: { name: 'gdrive', type: 'drive' } })

    expect(wrapper.text()).toContain('Deletion Blocked: Active Profile Reference')
    expect(wrapper.text()).toContain('1 bound profile')
    expect(wrapper.text()).toContain('Drive Backup')
    expect(wrapper.text()).toContain('/home/user/docs')

    const deleteBtn = wrapper.findAll('button').find(b => b.text().includes('Permanently Delete Remote'))
    expect(deleteBtn).toBeDefined()
    expect(deleteBtn!.attributes('disabled')).toBeDefined()

    await deleteBtn!.trigger('click')
    expect(deleteRemoteSpy).not.toHaveBeenCalled()
    expect(wrapper.emitted('deleted')).toBeUndefined()
  })

  it('blocks deletion when a sync profile references a descendant overlay of the remote', async () => {
    const profilesStore = useProfilesStore()
    const remotesStore = useRemotesStore()
    profilesStore.profiles = [
      { id: 'prof-crypt', name: 'Secure Docs', remote: 'gdrive_crypt:', local_path: '/vault', enabled: true } as Profile,
    ]

    const deleteRemoteSpy = vi.spyOn(remotesStore, 'deleteRemote').mockResolvedValue({} as any)
    const wrapper = createWrapper({
      remote: { name: 'gdrive', type: 'drive' },
      descendants: [{ name: 'gdrive_crypt', type: 'crypt' }],
    })

    expect(wrapper.text()).toContain('Deletion Blocked: Active Profile Reference')
    expect(wrapper.text()).toContain('Secure Docs')
    expect(wrapper.text()).toContain('Cascade Warning')
    expect(wrapper.text()).toContain('gdrive_crypt')

    const deleteBtn = wrapper.findAll('button').find(b => b.text().includes('Permanently Delete Remote'))
    expect(deleteBtn!.attributes('disabled')).toBeDefined()

    await deleteBtn!.trigger('click')
    expect(deleteRemoteSpy).not.toHaveBeenCalled()
  })

  it('handles remote deletion API errors gracefully', async () => {
    const remotesStore = useRemotesStore()
    vi.spyOn(remotesStore, 'deleteRemote').mockRejectedValue(new Error('Remote is locked'))

    const wrapper = createWrapper({ remote: { name: 'unlocked_remote', type: 'drive' } })
    const deleteBtn = wrapper.findAll('button').find(b => b.text().includes('Permanently Delete Remote'))
    await deleteBtn!.trigger('click')

    expect(wrapper.text()).toContain('Remote is locked')
    expect(wrapper.emitted('update:visible')).toBeUndefined()
  })
})
