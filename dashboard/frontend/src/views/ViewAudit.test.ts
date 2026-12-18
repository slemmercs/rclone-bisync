import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import ViewAudit from './ViewAudit.vue'
import { api } from '../api/client'
import { useAuditStore } from '../stores/audit'
import { useProfilesStore } from '../stores/profiles'

const mockToast = {
  success: vi.fn(),
  error: vi.fn(),
  warn: vi.fn(),
  info: vi.fn(),
}

vi.mock('../composables/useToastNotification', () => ({
  useToastNotification: () => mockToast,
}))

describe('ViewAudit.vue - Authenticated Audit Export Downloads (FINDING-FE-29)', () => {
  let pinia: ReturnType<typeof createPinia>

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    vi.clearAllMocks()
  })

  function createWrapper() {
    return mount(ViewAudit, {
      global: {
        plugins: [PrimeVue, pinia],
        stubs: {
          ModalAuditReset: true,
          ModalAuditDetails: true,
        },
      },
    })
  }

  it('triggers authenticated JSONL export download and notifies user on success', async () => {
    const downloadSpy = vi.spyOn(api, 'downloadBlob').mockResolvedValue(undefined)
    vi.spyOn(api, 'get').mockResolvedValue({ records: [], total: 0 } as any)

    const wrapper = createWrapper()
    const jsonlBtn = wrapper.findAll('button').find(b => b.text().includes('JSONL'))
    expect(jsonlBtn).toBeDefined()

    await jsonlBtn!.trigger('click')

    expect(downloadSpy).toHaveBeenCalledWith(
      '/api/audit/export?format=jsonl',
      expect.stringMatching(/^audit-export-\d{4}-\d{2}-\d{2}\.jsonl$/)
    )
    expect(mockToast.success).toHaveBeenCalledWith(
      'Exported audit records as JSONL',
      'Export Complete'
    )
    expect(mockToast.error).not.toHaveBeenCalled()
  })

  it('triggers authenticated CSV export download and notifies user on success', async () => {
    const downloadSpy = vi.spyOn(api, 'downloadBlob').mockResolvedValue(undefined)
    vi.spyOn(api, 'get').mockResolvedValue({ records: [], total: 0 } as any)

    const wrapper = createWrapper()
    const csvBtn = wrapper.findAll('button').find(b => b.text().includes('CSV'))
    expect(csvBtn).toBeDefined()

    await csvBtn!.trigger('click')

    expect(downloadSpy).toHaveBeenCalledWith(
      '/api/audit/export?format=csv',
      expect.stringMatching(/^audit-export-\d{4}-\d{2}-\d{2}\.csv$/)
    )
    expect(mockToast.success).toHaveBeenCalledWith(
      'Exported audit records as CSV',
      'Export Complete'
    )
  })

  it('handles download failures gracefully and shows error notification', async () => {
    vi.spyOn(api, 'downloadBlob').mockRejectedValue(new Error('Network error downloading ledger'))
    vi.spyOn(api, 'get').mockResolvedValue({ records: [], total: 0 } as any)

    const wrapper = createWrapper()
    const jsonlBtn = wrapper.findAll('button').find(b => b.text().includes('JSONL'))

    await jsonlBtn!.trigger('click')

    expect(mockToast.error).toHaveBeenCalledWith(
      'Network error downloading ledger',
      'Export Failed'
    )
    expect(mockToast.success).not.toHaveBeenCalled()
  })
})
