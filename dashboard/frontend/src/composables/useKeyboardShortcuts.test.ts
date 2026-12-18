import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { useKeyboardShortcuts, isEditableContext } from './useKeyboardShortcuts'
import { useAppStore } from '../stores/app'
import { useLogsStore } from '../stores/logs'

vi.mock('./useToastNotification', () => ({
  useToastNotification: () => ({
    success: vi.fn(),
    error: vi.fn(),
    warn: vi.fn(),
    info: vi.fn(),
  }),
}))

describe('useKeyboardShortcuts & isEditableContext (FINDING-FE-15)', () => {
  let pinia: ReturnType<typeof createPinia>
  let container: HTMLDivElement

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    container = document.createElement('div')
    document.body.appendChild(container)
  })

  afterEach(() => {
    container.remove()
    document.body.innerHTML = ''
    vi.restoreAllMocks()
    vi.clearAllMocks()
  })

  describe('isEditableContext pure detection', () => {
    it('detects native form controls', () => {
      const input = document.createElement('input')
      const textarea = document.createElement('textarea')
      const select = document.createElement('select')
      container.append(input, textarea, select)

      expect(isEditableContext(input)).toBe(true)
      expect(isEditableContext(textarea)).toBe(true)
      expect(isEditableContext(select)).toBe(true)
    })

    it('detects contenteditable elements and their nested children', () => {
      const editable = document.createElement('div')
      editable.contentEditable = 'true'
      const childSpan = document.createElement('span')
      editable.appendChild(childSpan)
      container.appendChild(editable)

      expect(isEditableContext(editable)).toBe(true)
      expect(isEditableContext(childSpan)).toBe(true)
    })

    it('detects ARIA form control roles', () => {
      const combobox = document.createElement('div')
      combobox.setAttribute('role', 'combobox')
      const textbox = document.createElement('div')
      textbox.setAttribute('role', 'textbox')
      const searchbox = document.createElement('div')
      searchbox.setAttribute('role', 'searchbox')
      container.append(combobox, textbox, searchbox)

      expect(isEditableContext(combobox)).toBe(true)
      expect(isEditableContext(textbox)).toBe(true)
      expect(isEditableContext(searchbox)).toBe(true)
    })

    it('detects PrimeVue input/dropdown classes and nested descendants', () => {
      const dropdown = document.createElement('div')
      dropdown.className = 'p-dropdown p-component'
      const dropdownLabel = document.createElement('span')
      dropdownLabel.className = 'p-dropdown-label'
      dropdown.appendChild(dropdownLabel)

      container.append(dropdown)

      expect(isEditableContext(dropdown)).toBe(true)
      expect(isEditableContext(dropdownLabel)).toBe(true)
    })

    it('returns false for plain non-editable container elements', () => {
      const plainDiv = document.createElement('div')
      const tableRow = document.createElement('tr')
      container.append(plainDiv, tableRow)

      expect(isEditableContext(plainDiv)).toBe(false)
      expect(isEditableContext(tableRow)).toBe(false)
      expect(isEditableContext(null)).toBe(false)
    })
  })

  describe('Keyboard shortcut hijacking guard', () => {
    it('does NOT trigger navigation or modal handlers when keys are dispatched in custom dropdowns/comboboxes', () => {
      const appStore = useAppStore()
      const logsStore = useLogsStore()

      const onOpenProfiles = vi.fn()
      const onOpenRemoteWizard = vi.fn()
      const onOpenReview = vi.fn()

      const switchTabSpy = vi.spyOn(appStore, 'switchTab')
      const toggleQuickCreateSpy = vi.spyOn(appStore, 'toggleQuickCreate')
      const toggleDockSpy = vi.spyOn(logsStore, 'toggleDock')

      const { handleKeyDown } = useKeyboardShortcuts({
        onOpenProfiles,
        onOpenRemoteWizard,
        onOpenReview,
      })

      const combobox = document.createElement('div')
      combobox.setAttribute('role', 'combobox')
      combobox.className = 'p-dropdown'
      const child = document.createElement('span')
      combobox.appendChild(child)
      container.appendChild(combobox)

      const testKeys = ['1', '2', '3', '4', '5', 'c', 'n', 'r', 'l']

      for (const key of testKeys) {
        const event = new KeyboardEvent('keydown', {
          key,
          bubbles: true,
          cancelable: true,
        })
        Object.defineProperty(event, 'target', { value: child, writable: false })

        handleKeyDown(event)
      }

      expect(switchTabSpy).not.toHaveBeenCalled()
      expect(toggleQuickCreateSpy).not.toHaveBeenCalled()
      expect(toggleDockSpy).not.toHaveBeenCalled()
      expect(onOpenProfiles).not.toHaveBeenCalled()
      expect(onOpenRemoteWizard).not.toHaveBeenCalled()
    })

    it('triggers navigation and actions when keys are dispatched from non-editable elements', () => {
      const appStore = useAppStore()
      const logsStore = useLogsStore()

      const onOpenProfiles = vi.fn()
      const onOpenRemoteWizard = vi.fn()

      const switchTabSpy = vi.spyOn(appStore, 'switchTab')
      const toggleQuickCreateSpy = vi.spyOn(appStore, 'toggleQuickCreate')
      const toggleDockSpy = vi.spyOn(logsStore, 'toggleDock')

      const { handleKeyDown } = useKeyboardShortcuts({
        onOpenProfiles,
        onOpenRemoteWizard,
      })

      const plainDiv = document.createElement('div')
      container.appendChild(plainDiv)

      const event1 = new KeyboardEvent('keydown', { key: '1', bubbles: true })
      Object.defineProperty(event1, 'target', { value: plainDiv, writable: false })
      handleKeyDown(event1)
      expect(switchTabSpy).toHaveBeenCalledWith('fleet')

      const eventC = new KeyboardEvent('keydown', { key: 'c', bubbles: true })
      Object.defineProperty(eventC, 'target', { value: plainDiv, writable: false })
      handleKeyDown(eventC)
      expect(toggleQuickCreateSpy).toHaveBeenCalled()

      const eventL = new KeyboardEvent('keydown', { key: 'l', bubbles: true })
      Object.defineProperty(eventL, 'target', { value: plainDiv, writable: false })
      handleKeyDown(eventL)
      expect(toggleDockSpy).toHaveBeenCalled()
    })
  })
})
