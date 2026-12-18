import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import LogDock from './LogDock.vue'
import { useLogsStore } from '../stores/logs'
import { useAppStore } from '../stores/app'
import { useExplorerStore } from '../stores/explorer'
import type { LogEntry } from '../types/logs'

vi.mock('../composables/useToastNotification', () => ({
  useToastNotification: () => ({
    success: vi.fn(),
    error: vi.fn(),
    warn: vi.fn(),
    info: vi.fn(),
  }),
}))

describe('LogDock.vue - Decouple Log Selection from Navigation (FINDING-FE-27)', () => {
  let pinia: ReturnType<typeof createPinia>

  const mockLogs: LogEntry[] = [
    {
      time: '12:00:00',
      level: 'INFO',
      msg: 'documents/report.pdf: Copied (new)',
      object: 'documents/report.pdf',
      action: 'COPIED',
      type: 'sync_file',
    },
    {
      time: '12:00:01',
      level: 'INFO',
      msg: 'photos/vacation.jpg: Copied (new)',
      object: 'photos/vacation.jpg',
      action: 'COPIED',
      type: 'sync_file',
    },
  ]

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    const logsStore = useLogsStore()
    vi.spyOn(logsStore, 'fetchLogs').mockResolvedValue(undefined as any)
  })

  it('selects a log row on click without navigating away from the current view', async () => {
    const logsStore = useLogsStore()
    const appStore = useAppStore()
    const explorerStore = useExplorerStore()

    logsStore.dockEntries = [...mockLogs]
    logsStore.dockHeightPreset = 'docked'
    appStore.activeTab = 'fleet'

    const switchTabSpy = vi.spyOn(appStore, 'switchTab')
    const jumpToPathSpy = vi.spyOn(explorerStore, 'jumpToPath')

    const wrapper = mount(LogDock, {
      global: {
        plugins: [pinia],
      },
    })

    const rows = wrapper.findAll('.cursor-pointer.group')
    expect(rows.length).toBe(2)

    // Single click on row 0
    await rows[0].trigger('click')

    // Selection should be updated
    expect(rows[0].classes()).toContain('border-indigo-500')

    // View navigation should NOT occur
    expect(switchTabSpy).not.toHaveBeenCalled()
    expect(jumpToPathSpy).not.toHaveBeenCalled()
    expect(appStore.activeTab).toBe('fleet')
  })

  it('steps through log selection with keyboard shortcuts without navigating away', async () => {
    const logsStore = useLogsStore()
    const appStore = useAppStore()
    const explorerStore = useExplorerStore()

    logsStore.dockEntries = [...mockLogs]
    logsStore.dockHeightPreset = 'docked'
    appStore.activeTab = 'telemetry'

    const switchTabSpy = vi.spyOn(appStore, 'switchTab')
    const jumpToPathSpy = vi.spyOn(explorerStore, 'jumpToPath')

    const wrapper = mount(LogDock, {
      global: {
        plugins: [pinia],
      },
    })

    // Step forward with 'n'
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'n' }))
    await wrapper.vm.$nextTick()

    // View navigation should NOT occur
    expect(switchTabSpy).not.toHaveBeenCalled()
    expect(jumpToPathSpy).not.toHaveBeenCalled()
    expect(appStore.activeTab).toBe('telemetry')
  })

  it('navigates to explorer when explicit jump button is clicked or row is double-clicked', async () => {
    const logsStore = useLogsStore()
    const appStore = useAppStore()
    const explorerStore = useExplorerStore()

    logsStore.dockEntries = [...mockLogs]
    logsStore.dockHeightPreset = 'docked'
    appStore.activeTab = 'fleet'

    const switchTabSpy = vi.spyOn(appStore, 'switchTab')
    const jumpToPathSpy = vi.spyOn(explorerStore, 'jumpToPath')

    const wrapper = mount(LogDock, {
      global: {
        plugins: [pinia],
      },
    })

    const rows = wrapper.findAll('.cursor-pointer.group')
    expect(rows.length).toBe(2)

    // 1. Explicit jump button click on row 0
    const jumpBtn = rows[0].find('button[title*="Jump to:"]')
    expect(jumpBtn.exists()).toBe(true)
    await jumpBtn.trigger('click')

    expect(switchTabSpy).toHaveBeenCalledWith('explorer')
    expect(jumpToPathSpy).toHaveBeenCalledWith('documents/report.pdf')

    switchTabSpy.mockClear()
    jumpToPathSpy.mockClear()

    // 2. Double click on row 1
    await rows[1].trigger('dblclick')

    expect(switchTabSpy).toHaveBeenCalledWith('explorer')
    expect(jumpToPathSpy).toHaveBeenCalledWith('photos/vacation.jpg')
  })
})
