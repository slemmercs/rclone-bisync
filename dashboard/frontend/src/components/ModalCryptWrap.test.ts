import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import ModalCryptWrap from './ModalCryptWrap.vue'
import ModalRemoteWizard from './ModalRemoteWizard.vue'
import { useRemotesStore } from '../stores/remotes'

describe('Plaintext Secrets Lifecycle Memory Erasure (FINDING-FE-22)', () => {
  let pinia: ReturnType<typeof createPinia>

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    vi.restoreAllMocks()
    vi.clearAllMocks()
  })

  it('zeroes password and salt state in ModalCryptWrap when unmounted', async () => {
    const remotesStore = useRemotesStore()
    remotesStore.cryptModal.show = true
    remotesStore.cryptModal.remote = 'base_drive'

    const wrapper = mount(ModalCryptWrap, {
      global: {
        plugins: [pinia, PrimeVue],
      },
    })

    // Set plaintext password and salt
    ;(wrapper.vm as any).password = 'fixture-test-crypt-token'
    ;(wrapper.vm as any).password2 = 'fixture-test-salt-token'

    expect((wrapper.vm as any).password).toBe('fixture-test-crypt-token')
    expect((wrapper.vm as any).password2).toBe('fixture-test-salt-token')

    // Unmount component
    wrapper.unmount()

    // Assert reactive state is zeroed out
    expect((wrapper.vm as any).password).toBe('')
    expect((wrapper.vm as any).password2).toBe('')
  })

  it('zeroes password and salt in ModalCryptWrap immediately after successful wrap submission', async () => {
    const remotesStore = useRemotesStore()
    remotesStore.cryptModal.show = true
    remotesStore.cryptModal.remote = 'base_drive'
    remotesStore.remotes = [{ name: 'base_drive', type: 'drive' } as any]

    const wrapCryptSpy = vi.spyOn(remotesStore, 'wrapCrypt').mockResolvedValue(undefined as any)

    const wrapper = mount(ModalCryptWrap, {
      global: {
        plugins: [pinia, PrimeVue],
      },
    })

    ;(wrapper.vm as any).baseRemote = 'base_drive'
    ;(wrapper.vm as any).cryptName = 'base_drive_crypt'
    ;(wrapper.vm as any).password = 'fixture-test-wrap-token'
    ;(wrapper.vm as any).password2 = 'fixture-test-wrap-salt'

    await (wrapper.vm as any).handleWrap()

    expect(wrapCryptSpy).toHaveBeenCalled()
    // State should be immediately cleared post-dispatch
    expect((wrapper.vm as any).password).toBe('')
    expect((wrapper.vm as any).password2).toBe('')
  })

  it('zeroes passwords and custom oauth client secrets in ModalRemoteWizard on unmount', async () => {
    const remotesStore = useRemotesStore()
    remotesStore.wizardOpen = true

    const wrapper = mount(ModalRemoteWizard, {
      global: {
        plugins: [pinia, PrimeVue],
      },
    })

    const vm = wrapper.vm as any
    expect(vm.form).toBeDefined()

    // Operator enters encryption credentials and custom OAuth secrets
    vm.form.cryptPassword = 'fixture-test-master-token'
    vm.form.cryptPassword2 = 'fixture-test-secondary-token'
    vm.form.customClientSecret = 'fixture-test-oauth-token'
    vm.form.providerParams = { pass: 'fixture-test-provider-token', token: 'fixture-test-raw-token' }

    // Unmount modal
    wrapper.unmount()

    // Assert sensitive credentials are completely scrubbed from form state
    expect(vm.form.cryptPassword).toBe('')
    expect(vm.form.cryptPassword2).toBe('')
    expect(vm.form.customClientSecret).toBe('')
    expect(vm.form.providerParams).toEqual({})
  })

  it('zeroes sensitive fields in ModalRemoteWizard immediately after deployment', async () => {
    const remotesStore = useRemotesStore()
    remotesStore.wizardOpen = true

    const createRemoteSpy = vi.spyOn(remotesStore, 'createRemote').mockResolvedValue(undefined as any)
    vi.spyOn(remotesStore, 'fetchRemotes').mockResolvedValue(undefined as any)
    vi.spyOn(remotesStore, 'reconnectRemote').mockResolvedValue(undefined as any)

    const wrapper = mount(ModalRemoteWizard, {
      global: {
        plugins: [pinia, PrimeVue],
      },
    })

    const vm = wrapper.vm as any
    vm.selectedProvider = { name: 'drive', description: 'Google Drive' }
    vm.form.remoteName = 'my_drive'
    vm.form.createProfile = false
    vm.form.encryptRemote = true
    vm.form.cryptPassword = 'fixture-test-deploy-token'
    vm.form.cryptPassword2 = 'fixture-test-deploy-salt'
    vm.form.customClientSecret = 'fixture-test-client-token'

    await vm.handleDeploy()

    expect(createRemoteSpy).toHaveBeenCalled()
    expect(vm.form.cryptPassword).toBe('')
    expect(vm.form.cryptPassword2).toBe('')
    expect(vm.form.customClientSecret).toBe('')
  })
})
