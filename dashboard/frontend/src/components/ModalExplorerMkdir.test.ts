import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ModalExplorerMkdir from './ModalExplorerMkdir.vue'

describe('ModalExplorerMkdir.vue (FINDING-FE-16)', () => {
  function createWrapper(props = {}) {
    return mount(ModalExplorerMkdir, {
      global: {
        plugins: [PrimeVue],
        stubs: {
          Dialog: {
            props: ['visible'],
            template: '<div v-if="visible" class="p-dialog"><slot></slot></div>',
          },
        },
      },
      props: {
        visible: true,
        remote: 'drive',
        currentPath: 'docs',
        ...props,
      },
    })
  }

  it('rejects path traversal attempts and displays validation error without emitting create', async () => {
    const wrapper = createWrapper()
    const input = wrapper.find('input[type="text"]')
    expect(input.exists()).toBe(true)

    await input.setValue('../../escape/path')
    const createBtn = wrapper.findAll('button').find((b) => b.text().includes('Create Folder'))
    expect(createBtn).toBeDefined()
    await createBtn!.trigger('click')

    expect(wrapper.emitted('create')).toBeUndefined()
    expect(wrapper.text()).toContain('Directory name cannot')
  })

  it('rejects subdirectories with slashes', async () => {
    const wrapper = createWrapper()
    const input = wrapper.find('input[type="text"]')
    expect(input.exists()).toBe(true)

    await input.setValue('sub/folder')
    await input.trigger('keydown.enter')

    expect(wrapper.emitted('create')).toBeUndefined()
    expect(wrapper.text()).toContain('separators')
  })

  it('emits sanitized create event on valid directory name', async () => {
    const wrapper = createWrapper()
    const input = wrapper.find('input[type="text"]')
    expect(input.exists()).toBe(true)

    await input.setValue('  valid-folder-name  ')
    const createBtn = wrapper.findAll('button').find((b) => b.text().includes('Create Folder'))
    await createBtn!.trigger('click')

    expect(wrapper.emitted('create')).toBeDefined()
    expect(wrapper.emitted('create')![0]).toEqual(['valid-folder-name'])
  })
})

