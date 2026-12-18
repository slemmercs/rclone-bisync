import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useTelemetryStore } from './telemetry'
import { api } from '../api/client'

describe('useTelemetryStore Polling Overlap Protection (FINDING-FE-09)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.clearAllTimers()
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('suppresses duplicate concurrent polling requests while a previous request is in flight', async () => {
    const store = useTelemetryStore()

    let resolveFirstTelemetry: (val: any) => void = () => {}
    const slowTelemetryPromise = new Promise((resolve) => {
      resolveFirstTelemetry = resolve
    })

    const getSpy = vi.spyOn(api, 'get').mockImplementation((url: string) => {
      if (url.includes('/api/telemetry')) {
        return slowTelemetryPromise as any
      }
      return Promise.resolve({}) as any
    })

    // Start polling at 1000ms intervals
    store.startPolling(1000)

    // Initial poll started
    const initialTelemetryCalls = getSpy.mock.calls.filter(([url]) => url.includes('/api/telemetry')).length
    expect(initialTelemetryCalls).toBe(1)

    // Advance timers by 1000ms (1 interval tick). The previous request is still pending.
    await vi.advanceTimersByTimeAsync(1000)
    let currentTelemetryCalls = getSpy.mock.calls.filter(([url]) => url.includes('/api/telemetry')).length
    // Polling tick MUST NOT trigger another concurrent request while in-flight
    expect(currentTelemetryCalls).toBe(1)

    // Advance another 2 intervals
    await vi.advanceTimersByTimeAsync(2000)
    currentTelemetryCalls = getSpy.mock.calls.filter(([url]) => url.includes('/api/telemetry')).length
    expect(currentTelemetryCalls).toBe(1)

    // Now resolve the first request
    resolveFirstTelemetry({ is_syncing: false })
    await vi.advanceTimersByTimeAsync(0) // flush microtasks

    // Now that the in-flight request has finished, next timer tick should initiate the next poll
    getSpy.mockImplementation((url: string) => {
      if (url.includes('/api/telemetry')) {
        return Promise.resolve({ is_syncing: false }) as any
      }
      return Promise.resolve({}) as any
    })
    await vi.advanceTimersByTimeAsync(1000)
    currentTelemetryCalls = getSpy.mock.calls.filter(([url]) => url.includes('/api/telemetry')).length
    expect(currentTelemetryCalls).toBe(2)

    store.stopPolling()
    await vi.advanceTimersByTimeAsync(3000)
    currentTelemetryCalls = getSpy.mock.calls.filter(([url]) => url.includes('/api/telemetry')).length
    expect(currentTelemetryCalls).toBe(2)
  })
})
