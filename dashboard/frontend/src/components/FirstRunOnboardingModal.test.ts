import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import FirstRunOnboardingModal from './FirstRunOnboardingModal.vue'

describe('FirstRunOnboardingModal', () => {
  const DialogStub = {
    props: ['visible', 'header'],
    emits: ['update:visible'],
    template: '<div v-if="visible" class="dialog-stub"><slot /><slot name="footer" /></div>',
  }

  it('disables Step 2 when no remotes exist and emits connectRemote', async () => {
    const wrapper = mount(FirstRunOnboardingModal, {
      props: { visible: true, remotesCount: 0 },
      global: { stubs: { Dialog: DialogStub } },
    })

    const connectBtn = wrapper.find('[data-testid="onboarding-connect-remote"]')
    const createBtn = wrapper.find('[data-testid="onboarding-create-profile"]')

    expect(createBtn.attributes('disabled')).toBeDefined()
    await connectBtn.trigger('click')
    expect(wrapper.emitted('connectRemote')).toHaveLength(1)
  })

  it('enables Step 2 when remotes exist and emits createProfile', async () => {
    const wrapper = mount(FirstRunOnboardingModal, {
      props: { visible: true, remotesCount: 2 },
      global: { stubs: { Dialog: DialogStub } },
    })

    expect(wrapper.text()).toContain('(2 configured)')
    const createBtn = wrapper.find('[data-testid="onboarding-create-profile"]')
    expect(createBtn.attributes('disabled')).toBeUndefined()
    await createBtn.trigger('click')
    expect(wrapper.emitted('createProfile')).toHaveLength(1)
  })

  it('emits dismiss when Skip / Dismiss is clicked', async () => {
    const wrapper = mount(FirstRunOnboardingModal, {
      props: { visible: true, remotesCount: 0 },
      global: { stubs: { Dialog: DialogStub } },
    })

    await wrapper.find('[data-testid="onboarding-dismiss"]').trigger('click')
    expect(wrapper.emitted('dismiss')).toHaveLength(1)
  })

  it('does not render when visible is false', () => {
    const wrapper = mount(FirstRunOnboardingModal, {
      props: { visible: false, remotesCount: 0 },
      global: { stubs: { Dialog: DialogStub } },
    })

    expect(wrapper.find('[data-testid="first-run-onboarding-modal"]').exists()).toBe(false)
  })
})
