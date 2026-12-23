import { describe, it, expect, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { setActivePinia, createPinia } from 'pinia'
import ModalTransferDryRun from './ModalTransferDryRun.vue'
import { useTransfersStore } from '../stores/transfers'

const DialogStub = {
  props: ['visible', 'closable', 'closeOnEscape', 'header'],
  emits: ['update:visible'],
  template: `<div v-if="visible" data-testid="dialog" :data-closable="String(closable)" :data-escape="String(closeOnEscape)"><slot /><slot name="footer" /></div>`,
}

describe('ModalTransferDryRun.vue', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('renders total_transfers, total_bytes, and pendingRequest remote suffixes', () => {
    const store = useTransfersStore()
    store.pendingRequest = {
      operation: 'movefile',
      src_fs: 'gdrive:inbox',
      dst_fs: 'gdrive:archive',
      src_remote: 'report.pdf',
      dst_remote: '2026/report.pdf',
    }
    store.dryRunPreview = {
      ticket_id: 'tkt-1',
      expires_at: new Date(Date.now() + 60_000).toISOString(),
      operation: 'movefile',
      src_fs: 'gdrive:inbox',
      dst_fs: 'gdrive:archive',
      counts: {
        total_transfers: 3,
        total_bytes: 2048,
        deletes: 0,
        deleted_dirs: 0,
        renames: 0,
        server_side_moves: 1,
        listed: 3,
      },
      stats: {} as any,
    }
    store.isPreviewModalOpen = true

    const wrapper = mount(ModalTransferDryRun, {
      global: { stubs: { Dialog: DialogStub } },
    })

    const text = wrapper.text()
    expect(text).toContain('3')
    expect(text).toContain('2.0 KB')
    expect(text).toContain('gdrive:inbox/report.pdf')
    expect(text).toContain('gdrive:archive/2026/report.pdf')
  })

  it('blocks cancel and dismissal while submitting', async () => {
    const store = useTransfersStore()
    store.dryRunPreview = {
      ticket_id: 'tkt-2',
      expires_at: new Date(Date.now() + 60_000).toISOString(),
      operation: 'sync',
      src_fs: 'a:',
      dst_fs: 'b:',
      counts: {
        total_transfers: 1,
        total_bytes: 10,
        deletes: 0,
        deleted_dirs: 0,
        renames: 0,
        server_side_moves: 0,
        listed: 1,
      },
      stats: {} as any,
    }
    store.isPreviewModalOpen = true
    store.submitting = true

    const wrapper = mount(ModalTransferDryRun, {
      global: { stubs: { Dialog: DialogStub } },
    })

    const dialog = wrapper.get('[data-testid="dialog"]')
    expect(dialog.attributes('data-closable')).toBe('false')
    expect(dialog.attributes('data-escape')).toBe('false')

    const cancelBtn = wrapper.findAll('button').find((b) => b.text().trim() === 'Cancel')
    expect(cancelBtn?.attributes('disabled')).toBeDefined()

    wrapper.findComponent(DialogStub).vm.$emit('update:visible', false)
    await wrapper.vm.$nextTick()
    expect(store.isPreviewModalOpen).toBe(true)
  })
})
