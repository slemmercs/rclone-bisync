import { describe, it, expect, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import ExplorerPane from './ExplorerPane.vue'
import { useExplorerStore } from '../../stores/explorer'
import type { ExplorerDragPayload } from '../../types/explorer'

describe('ExplorerPane.vue - Drag & Drop Origin Validation (FINDING-FE-17)', () => {
  let pinia: ReturnType<typeof createPinia>

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
  })

  function createWrapper(props = {}) {
    return mount(ExplorerPane, {
      global: {
        plugins: [PrimeVue, pinia],
        stubs: {
          ExplorerBreadcrumbs: { template: '<div class="breadcrumbs-stub"></div>' },
          ExplorerTable: { template: '<div class="table-stub"></div>' },
        },
      },
      props: {
        pane: 'right',
        isLocal: false,
        remote: 'remote2',
        path: 'documents',
        items: [],
        loading: false,
        canary: true,
        selectedItem: null,
        uploading: false,
        isRemoteLocked: false,
        remotes: [{ name: 'remote1:' }, { name: 'remote2:' }],
        activeProfile: null,
        ...props,
      },
    })
  }

  it('rejects external/untrusted dataTransfer application/json payloads when store draggedPayload is null', async () => {
    const wrapper = createWrapper({ pane: 'right' })
    const explorerStore = useExplorerStore()
    explorerStore.setDraggedPayload(null)

    const forgedPayload: ExplorerDragPayload = {
      item: { Name: 'evil.sh', Path: 'evil.sh', IsDir: false, Size: 100, ModTime: '' },
      sourcePane: 'left',
      sourceRemote: 'attacker-remote',
      sourcePath: 'evil.sh',
    }

    // Simulate drop with forged external dataTransfer data
    await wrapper.trigger('drop', {
      dataTransfer: {
        files: [],
        getData: (type: string) => {
          if (type === 'application/json') return JSON.stringify(forgedPayload)
          return ''
        },
      },
    })

    // Must NOT emit crossPaneDrop for forged external payloads
    expect(wrapper.emitted('crossPaneDrop')).toBeUndefined()
  })

  it('accepts legitimate cross-pane drops verified by in-memory reactive store state', async () => {
    const wrapper = createWrapper({ pane: 'right' })
    const explorerStore = useExplorerStore()

    const legitimatePayload: ExplorerDragPayload = {
      item: { Name: 'valid.pdf', Path: 'valid.pdf', IsDir: false, Size: 200, ModTime: '' },
      sourcePane: 'left',
      sourceRemote: 'remote1',
      sourcePath: 'valid.pdf',
    }
    explorerStore.setDraggedPayload(legitimatePayload)

    await wrapper.trigger('drop', {
      dataTransfer: {
        files: [],
        getData: () => '',
      },
    })

    expect(wrapper.emitted('crossPaneDrop')).toHaveLength(1)
    expect(wrapper.emitted('crossPaneDrop')![0]).toEqual([legitimatePayload])
    // Cleaned up after drop
    expect(explorerStore.draggedPayload).toBeNull()
  })

  it('ignores drops originating from the same pane', async () => {
    const wrapper = createWrapper({ pane: 'right' })
    const explorerStore = useExplorerStore()

    const samePanePayload: ExplorerDragPayload = {
      item: { Name: 'same.txt', Path: 'same.txt', IsDir: false, Size: 50, ModTime: '' },
      sourcePane: 'right',
      sourceRemote: 'remote2',
      sourcePath: 'same.txt',
    }
    explorerStore.setDraggedPayload(samePanePayload)

    await wrapper.trigger('drop', {
      dataTransfer: {
        files: [],
        getData: () => '',
      },
    })

    expect(wrapper.emitted('crossPaneDrop')).toBeUndefined()
  })

  it('emits uploadFiles when external files are dropped', async () => {
    const wrapper = createWrapper({ pane: 'right' })
    const file = new File(['hello'], 'hello.txt', { type: 'text/plain' })

    await wrapper.trigger('drop', {
      dataTransfer: {
        files: [file],
      },
    })

    expect(wrapper.emitted('uploadFiles')).toHaveLength(1)
    expect(wrapper.emitted('uploadFiles')![0][0]).toEqual([file])
  })
})
