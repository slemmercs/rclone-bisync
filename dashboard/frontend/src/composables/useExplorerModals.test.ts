import { describe, it, expect, beforeEach, vi } from 'vitest'
import { ref, computed } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { useExplorerModals, validateDirectoryName } from './useExplorerModals'
import { useExplorerStore } from '../stores/explorer'
import type { Profile } from '../types/models'

vi.mock('./useToastNotification', () => ({
  useToastNotification: () => ({
    success: vi.fn(),
    error: vi.fn(),
    warn: vi.fn(),
    info: vi.fn(),
  }),
}))

describe('useExplorerModals - Path Confinement (FINDING-FE-16)', () => {
  let pinia: ReturnType<typeof createPinia>

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
  })

  describe('validateDirectoryName', () => {
    it('accepts safe directory names', () => {
      expect(validateDirectoryName('my-folder').valid).toBe(true)
      expect(validateDirectoryName('documents_2026').valid).toBe(true)
      expect(validateDirectoryName('  spaced-folder  ').valid).toBe(true)
    })

    it('rejects empty or whitespace names', () => {
      expect(validateDirectoryName('').valid).toBe(false)
      expect(validateDirectoryName('   ').valid).toBe(false)
    })

    it('rejects single dot and double dot traversal strings', () => {
      expect(validateDirectoryName('.').valid).toBe(false)
      expect(validateDirectoryName('..').valid).toBe(false)
    })

    it('rejects forward slashes and backslashes', () => {
      expect(validateDirectoryName('sub/folder').valid).toBe(false)
      expect(validateDirectoryName('sub\\folder').valid).toBe(false)
      expect(validateDirectoryName('/root').valid).toBe(false)
    })

    it('rejects directory traversal sequences', () => {
      expect(validateDirectoryName('../../etc/passwd').valid).toBe(false)
      expect(validateDirectoryName('folder..escape').valid).toBe(false)
    })
  })

  describe('handleCreateDirectory defense-in-depth', () => {
    it('rejects traversal attempts without invoking explorerStore.createDirectory', async () => {
      const explorerStore = useExplorerStore()
      const createDirSpy = vi.spyOn(explorerStore, 'createDirectory').mockResolvedValue({ status: 'ok' } as any)
      const refreshAll = vi.fn().mockResolvedValue(undefined)

      const activeProfile = computed<Profile | null>(() => ({
        id: 'test-profile',
        name: 'Test Profile',
        left_remote: 'local',
        left_path: '/data',
        right_remote: 'drive',
        right_path: '/backup',
      } as unknown as Profile))

      const modals = useExplorerModals({
        activeProfile,
        refreshAll,
        leftRemote: computed(() => 'local'),
        rightRemote: computed(() => 'drive'),
        leftPath: ref('/current'),
        rightPath: ref(''),
        getRelativeItemPath: () => '',
        setSelectedItem: () => {},
      })

      modals.openMkdir('left')

      // Attempt creating traversal directory
      await modals.handleCreateDirectory('../../etc/shadow')

      expect(createDirSpy).not.toHaveBeenCalled()
      expect(modals.mkdirError.value).toBeTruthy()
      expect(modals.showMkdirModal.value).toBe(true)
    })

    it('permits valid directory creation and constructs normalized path', async () => {
      const explorerStore = useExplorerStore()
      const createDirSpy = vi.spyOn(explorerStore, 'createDirectory').mockResolvedValue({ status: 'ok' } as any)
      const refreshAll = vi.fn().mockResolvedValue(undefined)

      const activeProfile = computed<Profile | null>(() => ({
        id: 'test-profile',
        name: 'Test Profile',
      } as unknown as Profile))

      const modals = useExplorerModals({
        activeProfile,
        refreshAll,
        leftRemote: computed(() => 'drive'),
        rightRemote: computed(() => 'local'),
        leftPath: ref('nested/work/'),
        rightPath: ref(''),
        getRelativeItemPath: () => '',
        setSelectedItem: () => {},
      })

      modals.openMkdir('left')

      await modals.handleCreateDirectory('new-project')

      expect(createDirSpy).toHaveBeenCalledWith('drive', 'nested/work/new-project', 'test-profile')
      expect(modals.mkdirError.value).toBeNull()
      expect(modals.showMkdirModal.value).toBe(false)
      expect(refreshAll).toHaveBeenCalled()
    })
  })
})
