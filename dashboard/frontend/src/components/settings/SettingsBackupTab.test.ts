import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import SettingsBackupTab from './SettingsBackupTab.vue'

vi.mock('../../api/client', () => ({
  api: { post: vi.fn() },
}))

describe('SettingsBackupTab', () => {
  it('validates minimum passphrase length before exporting', async () => {
    const wrapper = mount(SettingsBackupTab)
    await wrapper.find('[data-testid="backup-export-passphrase"]').setValue('short')
    await wrapper.find('[data-testid="backup-export-confirm"]').setValue('short')
    await wrapper.find('[data-testid="backup-export-btn"]').trigger('click')
    expect(wrapper.text()).toContain('Passphrase must be at least 12 characters.')
  })

  it('validates passphrase confirmation mismatch', async () => {
    const wrapper = mount(SettingsBackupTab)
    await wrapper.find('[data-testid="backup-export-passphrase"]').setValue('correct-horse-battery')
    await wrapper.find('[data-testid="backup-export-confirm"]').setValue('different-horse-battery')
    await wrapper.find('[data-testid="backup-export-btn"]').trigger('click')
    expect(wrapper.text()).toContain('Passphrases do not match.')
  })

  it('sends X-Dashboard-Request CSRF header on backup export', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      headers: { get: (k: string) => (k === 'Content-Disposition' ? 'attachment; filename="test.bhub"' : null) },
      blob: () => Promise.resolve(new Blob(['data'])),
    })
    const origFetch = globalThis.fetch
    const origCreate = URL.createObjectURL
    const origRevoke = URL.revokeObjectURL
    globalThis.fetch = fetchMock as any
    URL.createObjectURL = vi.fn().mockReturnValue('blob:test')
    URL.revokeObjectURL = vi.fn()
    try {
      const wrapper = mount(SettingsBackupTab)
      await wrapper.find('[data-testid="backup-export-passphrase"]').setValue('correct-horse-battery')
      await wrapper.find('[data-testid="backup-export-confirm"]').setValue('correct-horse-battery')
      await wrapper.find('[data-testid="backup-export-btn"]').trigger('click')
      await new Promise((r) => setTimeout(r, 0))
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/backup/export',
        expect.objectContaining({
          method: 'POST',
          headers: expect.objectContaining({
            'Content-Type': 'application/json',
            'X-Dashboard-Request': '1',
          }),
        })
      )
    } finally {
      globalThis.fetch = origFetch
      URL.createObjectURL = origCreate
      URL.revokeObjectURL = origRevoke
    }
  })
})
