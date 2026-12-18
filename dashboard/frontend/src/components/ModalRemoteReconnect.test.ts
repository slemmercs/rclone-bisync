import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import ModalRemoteReconnect from './ModalRemoteReconnect.vue'
import { useRemotesStore } from '../stores/remotes'

// Mock PrimeVue Dialog
vi.mock('primevue/dialog', () => ({
  default: {
    name: 'Dialog',
    props: ['visible'],
    emits: ['update:visible'],
    template: `
      <div v-if="visible" class="p-dialog-mock" data-testid="dialog">
        <slot name="header"></slot>
        <slot></slot>
      </div>
    `,
  },
}))

describe('ModalRemoteReconnect.vue (FINDING-FE-23)', () => {
  let pinia: ReturnType<typeof createPinia>

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
  })

  it('cancelling authorization calls cancelReconnect and immediately closes modal', async () => {
    const remotesStore = useRemotesStore()
    remotesStore.reconnectModal = {
      show: true,
      remote: 'my-drive',
      loading: true,
      error: null,
      msg: 'Waiting for authorization...',
      authUrl: 'http://localhost:53682/auth',
    }

    const cancelSpy = vi.spyOn(remotesStore, 'cancelReconnect').mockResolvedValue()

    const wrapper = mount(ModalRemoteReconnect, {
      global: {
        plugins: [pinia],
      },
    })

    const cancelBtn = wrapper.findAll('button').find((b) => b.text().includes('Cancel Authorization'))
    expect(cancelBtn).toBeDefined()
    await cancelBtn!.trigger('click')

    expect(cancelSpy).toHaveBeenCalledWith('my-drive')
    expect(remotesStore.reconnectModal.show).toBe(false)
  })

  it('cancelling authorization when remote is empty calls stopOAuth and closes modal', async () => {
    const remotesStore = useRemotesStore()
    remotesStore.reconnectModal = {
      show: true,
      remote: '',
      loading: true,
      error: null,
      msg: 'Authorizing...',
      authUrl: null,
    }

    const stopSpy = vi.spyOn(remotesStore, 'stopOAuth').mockResolvedValue()

    const wrapper = mount(ModalRemoteReconnect, {
      global: {
        plugins: [pinia],
      },
    })

    const cancelBtn = wrapper.findAll('button').find((b) => b.text().includes('Cancel Authorization'))
    expect(cancelBtn).toBeDefined()
    await cancelBtn!.trigger('click')

    expect(stopSpy).toHaveBeenCalled()
    expect(remotesStore.reconnectModal.show).toBe(false)
  })

  it('closes modal even if cancelReconnect throws an error (finally safety)', async () => {
    const remotesStore = useRemotesStore()
    remotesStore.reconnectModal = {
      show: true,
      remote: 'failing-remote',
      loading: true,
      error: null,
      msg: 'Waiting...',
      authUrl: null,
    }

    vi.spyOn(remotesStore, 'cancelReconnect').mockRejectedValue(new Error('Network glitch'))

    const wrapper = mount(ModalRemoteReconnect, {
      global: {
        plugins: [pinia],
      },
    })

    const cancelBtn = wrapper.findAll('button').find((b) => b.text().includes('Cancel Authorization'))
    expect(cancelBtn).toBeDefined()
    await cancelBtn!.trigger('click')

    expect(remotesStore.reconnectModal.show).toBe(false)
  })
})
