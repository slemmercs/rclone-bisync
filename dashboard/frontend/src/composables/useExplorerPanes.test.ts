import { describe, it, expect, beforeEach, vi } from 'vitest'
import { nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { useExplorerPanes } from './useExplorerPanes'
import { useProfilesStore } from '../stores/profiles'
import { useSettingsStore } from '../stores/settings'
import { useExplorerStore } from '../stores/explorer'
import type { Profile } from '../types/models'

function makeProfile(id: string, remote: string, remotePath = ''): Profile {
  return {
    id,
    name: `Profile ${id}`,
    local_path: `/tmp/${id}`,
    remote,
    remote_path: remotePath,
  } as unknown as Profile
}

describe('useExplorerPanes - Session Scope Lock (#136)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('defaults to locked when global lock_explorer_remote is true', () => {
    const settingsStore = useSettingsStore()
    const profilesStore = useProfilesStore()
    const explorerStore = useExplorerStore()

    settingsStore.globalDefaults.lock_explorer_remote = true
    profilesStore.profiles = [makeProfile('p1', 'gdrive:')]
    profilesStore.selectedProfileId = 'p1'
    vi.spyOn(explorerStore, 'browse').mockResolvedValue({ items: [], has_canary: true } as any)
    vi.spyOn(explorerStore, 'fetchUploadDockStatus').mockResolvedValue(undefined as any)

    const panes = useExplorerPanes()

    expect(panes.isGlobalScopeLockEnabled.value).toBe(true)
    expect(panes.sessionCrossRemoteUnlocked.value).toBe(false)
    expect(panes.isRemoteLocked.value).toBe(true)
  })

  it('toggles cross-remote unlock without persisting to settingsStore or localStorage', async () => {
    const settingsStore = useSettingsStore()
    const profilesStore = useProfilesStore()
    const explorerStore = useExplorerStore()

    settingsStore.globalDefaults.lock_explorer_remote = true
    profilesStore.profiles = [makeProfile('p1', 'gdrive:', 'docs')]
    profilesStore.selectedProfileId = 'p1'
    const browseSpy = vi.spyOn(explorerStore, 'browse').mockResolvedValue({ items: [], has_canary: true } as any)
    vi.spyOn(explorerStore, 'fetchUploadDockStatus').mockResolvedValue(undefined as any)

    const panes = useExplorerPanes()

    panes.toggleCrossRemoteUnlock()
    expect(panes.sessionCrossRemoteUnlocked.value).toBe(true)
    expect(panes.isRemoteLocked.value).toBe(false)
    expect(settingsStore.globalDefaults.lock_explorer_remote).toBe(true)
    expect(localStorage.length).toBe(0)

    panes.handleRemoteUpdate('s3:')
    expect(panes.rightRemoteName.value).toBe('s3')

    browseSpy.mockClear()
    panes.toggleCrossRemoteUnlock()
    await nextTick()

    expect(panes.sessionCrossRemoteUnlocked.value).toBe(false)
    expect(panes.isRemoteLocked.value).toBe(true)
    expect(panes.rightRemoteName.value).toBe('gdrive')
    expect(panes.rightPath.value).toBe('docs')
    expect(browseSpy).toHaveBeenCalledWith('gdrive', 'docs', 'p1')
  })

  it('automatically re-locks when switching active profile', async () => {
    const settingsStore = useSettingsStore()
    const profilesStore = useProfilesStore()
    const explorerStore = useExplorerStore()

    settingsStore.globalDefaults.lock_explorer_remote = true
    profilesStore.profiles = [
      makeProfile('p1', 'gdrive:', 'folder1'),
      makeProfile('p2', 'dropbox:', 'folder2'),
    ]
    profilesStore.selectedProfileId = 'p1'
    vi.spyOn(explorerStore, 'browse').mockResolvedValue({ items: [], has_canary: true } as any)
    vi.spyOn(explorerStore, 'fetchUploadDockStatus').mockResolvedValue(undefined as any)

    const panes = useExplorerPanes()
    panes.toggleCrossRemoteUnlock()
    expect(panes.isRemoteLocked.value).toBe(false)

    profilesStore.selectedProfileId = 'p2'
    await nextTick()

    expect(panes.sessionCrossRemoteUnlocked.value).toBe(false)
    expect(panes.isRemoteLocked.value).toBe(true)
    expect(panes.rightRemoteName.value).toBe('dropbox')
  })

  it('stays unlocked and ignores toggle when global lock_explorer_remote is false', () => {
    const settingsStore = useSettingsStore()
    const profilesStore = useProfilesStore()
    const explorerStore = useExplorerStore()

    settingsStore.globalDefaults.lock_explorer_remote = false
    profilesStore.profiles = [makeProfile('p1', 'gdrive:')]
    profilesStore.selectedProfileId = 'p1'
    vi.spyOn(explorerStore, 'browse').mockResolvedValue({ items: [], has_canary: true } as any)
    vi.spyOn(explorerStore, 'fetchUploadDockStatus').mockResolvedValue(undefined as any)

    const panes = useExplorerPanes()
    expect(panes.isGlobalScopeLockEnabled.value).toBe(false)
    expect(panes.isRemoteLocked.value).toBe(false)

    panes.toggleCrossRemoteUnlock()
    expect(panes.sessionCrossRemoteUnlocked.value).toBe(false)
    expect(panes.isRemoteLocked.value).toBe(false)
  })
})
