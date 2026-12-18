import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useQueueStore } from './queue'
import { api } from '../api/client'

describe('useQueueStore Polling Overlap Protection (FINDING-FE-09)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.clearAllTimers()
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('suppresses duplicate concurrent polling requests while a previous fetch is in flight', async () => {
    const store = useQueueStore()

    let resolveFirstQueue: (val: any) => void = () => {}
    const slowPromise = new Promise((resolve) => {
      resolveFirstQueue = resolve
    })

    const getSpy = vi.spyOn(api, 'get').mockImplementation((url: string) => {
      if (url.includes('/api/queue')) {
        return slowPromise as any
      }
      return Promise.resolve({}) as any
    })

    store.startPolling(1000)

    const initialCalls = getSpy.mock.calls.filter(([url]) => url.includes('/api/queue')).length
    expect(initialCalls).toBe(1)

    // Advance 1 interval: previous request still unresolved
    await vi.advanceTimersByTimeAsync(1000)
    let currentCalls = getSpy.mock.calls.filter(([url]) => url.includes('/api/queue')).length
    expect(currentCalls).toBe(1)

    // Resolve first request
    resolveFirstQueue({ running: [], queued: [] })
    await vi.advanceTimersByTimeAsync(0)

    // Next interval tick can now trigger
    getSpy.mockImplementation((url: string) => {
      if (url.includes('/api/queue')) {
        return Promise.resolve({ running: [], queued: [] }) as any
      }
      return Promise.resolve({}) as any
    })
    await vi.advanceTimersByTimeAsync(1000)
    currentCalls = getSpy.mock.calls.filter(([url]) => url.includes('/api/queue')).length
    expect(currentCalls).toBe(2)

    store.stopPolling()
    await vi.advanceTimersByTimeAsync(2000)
    currentCalls = getSpy.mock.calls.filter(([url]) => url.includes('/api/queue')).length
    expect(currentCalls).toBe(2)
  })
})
