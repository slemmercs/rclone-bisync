import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useLogsStore, MAX_EXPANDED_CLUSTERS } from './logs'
import { useRemotesStore } from './remotes'
import { useExplorerStore } from './explorer'
import { useDedupeStore } from './dedupe'
import { useProfilesStore } from './profiles'
import { api } from '../api/client'

describe('Cache Eviction & Store Feedback Timers (FINDING-FE-12, FINDING-FE-14)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
    vi.restoreAllMocks()
  })

  afterEach(() => {
    vi.clearAllTimers()
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  describe('stores/logs.ts (FINDING-FE-12)', () => {
    it('evicts oldest expanded cluster key when exceeding MAX_EXPANDED_CLUSTERS', () => {
      const store = useLogsStore()
      for (let i = 0; i < MAX_EXPANDED_CLUSTERS; i++) {
        store.toggleCluster(`cluster-${i}`)
      }
      expect(Object.keys(store.expandedClusters).length).toBe(MAX_EXPANDED_CLUSTERS)
      expect(store.expandedClusters['cluster-0']).toBe(true)

      // Add one more: cluster-0 should be evicted
      store.toggleCluster('cluster-overflow')
      expect(Object.keys(store.expandedClusters).length).toBe(MAX_EXPANDED_CLUSTERS)
      expect(store.expandedClusters['cluster-0']).toBeUndefined()
      expect(store.expandedClusters['cluster-overflow']).toBe(true)
    })

    it('removes key on toggle-off instead of storing false boolean', () => {
      const store = useLogsStore()
      store.toggleCluster('cluster-1')
      expect(store.expandedClusters['cluster-1']).toBe(true)

      store.toggleCluster('cluster-1')
      expect('cluster-1' in store.expandedClusters).toBe(false)
    })

    it('resetExpandedClusters clears all tracked cluster keys', () => {
      const store = useLogsStore()
      store.toggleCluster('c1')
      store.toggleCluster('c2')
      expect(Object.keys(store.expandedClusters).length).toBe(2)

      store.resetExpandedClusters()
      expect(Object.keys(store.expandedClusters).length).toBe(0)
    })
  })

  describe('stores/remotes.ts (FINDING-FE-14)', () => {
    it('cancels and replaces existing validation timer on rapid validate calls', async () => {
      const store = useRemotesStore()
      vi.spyOn(api, 'post').mockResolvedValue({ valid: true, status: 'ok' })
      vi.spyOn(api, 'get').mockResolvedValue([])

      // First validation
      const p1 = store.validateRemote('gdrive')
      await vi.advanceTimersByTimeAsync(700)
      await p1
      expect(store.validated['gdrive']).toBe(true)

      // Second validation before 4s expires
      await vi.advanceTimersByTimeAsync(2000) // 2s into the 4s timer
      const p2 = store.validateRemote('gdrive')
      await vi.advanceTimersByTimeAsync(700)
      await p2
      expect(store.validated['gdrive']).toBe(true)

      // Advance by 3s: if old timer was not cleared, it would have fired at 4s (now at 2s + 3s = 5s)
      // With replacement, it only clears 4s after second call
      await vi.advanceTimersByTimeAsync(3000)
      expect(store.validated['gdrive']).toBe(true)

      // Advance remaining 1.5s: now timer expires
      await vi.advanceTimersByTimeAsync(1500)
      expect(store.validated['gdrive']).toBe(false)
    })

    it('clears pending migration timer on closeMigrationWizard()', async () => {
      const store = useRemotesStore()
      vi.spyOn(api, 'post').mockResolvedValue({ status: 'success' })
      vi.spyOn(api, 'get').mockResolvedValue([])

      store.openMigrationWizard({ name: 'onedrive', type: 'drive' })
      store.migrationModal.clientId = 'client-123'
      await store.saveMigrationCredentials()
      expect(store.migrationModal.show).toBe(true)

      // Close wizard before 1200ms timeout
      store.closeMigrationWizard()
      expect(store.migrationModal.show).toBe(false)

      // Advance time past 1200ms without errors
      await vi.advanceTimersByTimeAsync(2000)
      expect(store.migrationModal.show).toBe(false)
    })
  })

  describe('stores/explorer.ts (FINDING-FE-14)', () => {
    it('clears previous highlight timer when jumpToPath is invoked repeatedly', async () => {
      const store = useExplorerStore()

      store.jumpToPath('/docs/report1.pdf')
      expect(store.highlightName).toBe('report1.pdf')

      await vi.advanceTimersByTimeAsync(3000)

      store.jumpToPath('/docs/report2.pdf')
      expect(store.highlightName).toBe('report2.pdf')

      await vi.advanceTimersByTimeAsync(4000)
      expect(store.highlightName).toBe('report2.pdf')

      await vi.advanceTimersByTimeAsync(2500)
      expect(store.highlightName).toBeNull()
    })

    it('clearHighlight immediately clears highlightName and pending timer', async () => {
      const store = useExplorerStore()
      store.jumpToPath('/docs/report1.pdf')
      expect(store.highlightName).toBe('report1.pdf')

      store.clearHighlight()
      expect(store.highlightName).toBeNull()

      await vi.advanceTimersByTimeAsync(7000)
      expect(store.highlightName).toBeNull()
    })
  })

  describe('stores/dedupe.ts (FINDING-FE-12)', () => {
    it('truncates large raw output before writing to sessionStorage', () => {
      const store = useDedupeStore()
      const hugeOutput = 'X'.repeat(300000)
      const data = {
        remote: 'drive',
        path: 'folder',
        mode: 'list' as const,
        byHash: false,
        dedupeBoth: false,
        rawOutput: hugeOutput,
        parsed: { totalCollisions: 5, totalDeleted: 2, items: [] },
        runId: null,
        timestamp: Date.now(),
      }

      store.setDedupeCache('drive', 'folder', data)
      const cached = store.getDedupeCache('drive', 'folder')
      expect(cached).not.toBeNull()
      expect(cached!.rawOutput.length).toBeLessThan(hugeOutput.length)
      expect(cached!.rawOutput).toContain('[truncated cache]')
    })

    it('passes resolved profile_id in runDedupe payload for paired remote+local scans', async () => {
      const profilesStore = useProfilesStore()
      profilesStore.profiles = [
        { id: 'prof_docs', name: 'Docs', remote: 'gdrive:', remote_path: 'docs', local_path: '/tmp/docs' } as any,
      ]
      profilesStore.selectedProfileId = 'prof_fallback'

      const postSpy = vi.spyOn(api, 'post').mockResolvedValue({
        status: 'ok',
        remote: 'gdrive',
        path: 'docs',
        mode: 'list',
        output: 'No duplicates found.',
        collisions: 0,
      })

      const store = useDedupeStore()
      store.remote = 'gdrive'
      store.path = 'docs'
      store.dedupeBoth = true

      await store.runDedupe(true)

      expect(postSpy).toHaveBeenCalledWith(
        '/api/remotes/dedupe',
        expect.objectContaining({
          remote: 'gdrive',
          path: 'docs',
          dedupe_both: true,
          profile_id: 'prof_docs',
        })
      )
    })

    it('falls back to selectedProfileId when remote does not match a profile', async () => {
      const profilesStore = useProfilesStore()
      profilesStore.profiles = []
      profilesStore.selectedProfileId = 'prof_selected'

      const postSpy = vi.spyOn(api, 'post').mockResolvedValue({
        status: 'ok',
        remote: 'unmatched',
        path: '',
        mode: 'list',
        output: 'No duplicates found.',
        collisions: 0,
      })

      const store = useDedupeStore()
      store.remote = 'unmatched'
      store.path = ''

      await store.runDedupe(true)

      expect(postSpy).toHaveBeenCalledWith(
        '/api/remotes/dedupe',
        expect.objectContaining({
          remote: 'unmatched',
          profile_id: 'prof_selected',
        })
      )
    })
  })
})
