import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useBandwidthStore } from './bandwidth'
import { api } from '../api/client'

describe('useBandwidthStore Polling Overlap Protection (FINDING-FE-09)', () => {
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
    const store = useBandwidthStore()

    let resolveFirstBandwidth: (val: any) => void = () => {}
    const slowPromise = new Promise((resolve) => {
      resolveFirstBandwidth = resolve
    })

    const getSpy = vi.spyOn(api, 'get').mockImplementation(() => {
      return slowPromise as any
    })

    store.startPolling(1000)

    const initialCalls = getSpy.mock.calls.length
    expect(initialCalls).toBe(2) // fetchBandwidthLimit + fetchCoreStats dispatched in parallel

    // Advance 1 interval: previous requests still unresolved
    await vi.advanceTimersByTimeAsync(1000)
    let currentCalls = getSpy.mock.calls.length
    expect(currentCalls).toBe(2)

    // Resolve first batch
    resolveFirstBandwidth({})
    await vi.advanceTimersByTimeAsync(0)

    // Next interval tick can now trigger
    getSpy.mockImplementation(() => Promise.resolve({}) as any)
    await vi.advanceTimersByTimeAsync(1000)
    currentCalls = getSpy.mock.calls.length
    expect(currentCalls).toBe(4) // 2 more calls

    store.stopPolling()
    await vi.advanceTimersByTimeAsync(2000)
    currentCalls = getSpy.mock.calls.length
    expect(currentCalls).toBe(4)
  })
})
