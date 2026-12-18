import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useAppStore } from './app'
import { useTelemetryStore } from './telemetry'
import { useQueueStore } from './queue'
import { useBandwidthStore } from './bandwidth'

describe('useAppStore Visibility Listener Deduplication (FINDING-FE-10)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.restoreAllMocks()
    localStorage.clear()
  })

  afterEach(() => {
    const appStore = useAppStore()
    appStore.teardownPolling()
    vi.restoreAllMocks()
  })

  it('attaches document visibilitychange listener at most once across multiple initPolling calls', () => {
    const appStore = useAppStore()
    const addEventListenerSpy = vi.spyOn(document, 'addEventListener')

    // Call initPolling multiple times
    appStore.initPolling()
    appStore.initPolling()
    appStore.initPolling()

    const visibilityListeners = addEventListenerSpy.mock.calls.filter(
      ([event]) => event === 'visibilitychange'
    )

    // Must be registered exactly once, preventing listener pileup
    expect(visibilityListeners).toHaveLength(1)
  })

  it('pauses and resumes polling stores cleanly on document visibility changes', () => {
    const appStore = useAppStore()
    const telemetryStore = useTelemetryStore()
    const queueStore = useQueueStore()
    const bandwidthStore = useBandwidthStore()

    const stopTelemetrySpy = vi.spyOn(telemetryStore, 'stopPolling').mockImplementation(() => {})
    const stopQueueSpy = vi.spyOn(queueStore, 'stopPolling').mockImplementation(() => {})
    const stopBandwidthSpy = vi.spyOn(bandwidthStore, 'stopPolling').mockImplementation(() => {})
    const startTelemetrySpy = vi.spyOn(telemetryStore, 'startPolling').mockImplementation(() => {})
    const startQueueSpy = vi.spyOn(queueStore, 'startPolling').mockImplementation(() => {})
    const startBandwidthSpy = vi.spyOn(bandwidthStore, 'startPolling').mockImplementation(() => {})

    appStore.initPolling()

    // Simulate tab going to background
    Object.defineProperty(document, 'hidden', { value: true, configurable: true })
    document.dispatchEvent(new Event('visibilitychange'))

    expect(stopTelemetrySpy).toHaveBeenCalledTimes(1)
    expect(stopQueueSpy).toHaveBeenCalledTimes(1)
    expect(stopBandwidthSpy).toHaveBeenCalledTimes(1)

    // Simulate tab returning to foreground with polling not paused
    Object.defineProperty(document, 'hidden', { value: false, configurable: true })
    document.dispatchEvent(new Event('visibilitychange'))

    expect(startTelemetrySpy).toHaveBeenCalledWith(3000)
    expect(startQueueSpy).toHaveBeenCalledWith(3000)
    expect(startBandwidthSpy).toHaveBeenCalledWith(5000)
  })

  it('removes document visibilitychange listener on teardownPolling', () => {
    const appStore = useAppStore()
    const removeEventListenerSpy = vi.spyOn(document, 'removeEventListener')

    appStore.initPolling()
    appStore.teardownPolling()

    expect(removeEventListenerSpy).toHaveBeenCalledWith('visibilitychange', expect.any(Function))
  })
})

