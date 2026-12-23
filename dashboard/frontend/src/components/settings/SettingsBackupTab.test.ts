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
})
