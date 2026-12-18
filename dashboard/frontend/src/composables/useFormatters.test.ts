import { describe, it, expect } from 'vitest'
import {
  formatBytes,
  formatSpeed,
  formatDuration,
  formatLatencyMs,
  formatDate,
  formatShortDate,
  formatRelativeTime,
} from './useFormatters'

describe('useFormatters (FINDING-FE-19, FINDING-FE-30)', () => {
  describe('formatBytes', () => {
    it('handles zero and negative values safely', () => {
      expect(formatBytes(0)).toBe('0 B')
      expect(formatBytes(-10)).toBe('--')
    })

    it('handles fractional bytes without negative index underflow (FINDING-FE-19)', () => {
      // 0 < bytes < 1 yields negative Math.floor(Math.log(bytes) / Math.log(1024))
      expect(formatBytes(0.5)).toBe('0 B')
      expect(formatBytes(0.001)).toBe('0 B')
      expect(formatBytes(0.999)).toBe('0 B')
    })

    it('handles non-numeric and non-finite inputs safely', () => {
      expect(formatBytes(NaN)).toBe('--')
      expect(formatBytes(Infinity)).toBe('--')
      expect(formatBytes(-Infinity)).toBe('--')
      expect(formatBytes(null)).toBe('--')
      expect(formatBytes(undefined)).toBe('--')
    })

    it('formats valid byte values correctly across units', () => {
      expect(formatBytes(500)).toBe('500 B')
      expect(formatBytes(1024)).toBe('1.0 KB')
      expect(formatBytes(1536)).toBe('1.5 KB')
      expect(formatBytes(1024 * 1024)).toBe('1.0 MB')
      expect(formatBytes(1024 * 1024 * 1024)).toBe('1.0 GB')
      expect(formatBytes(1024 * 1024 * 1024 * 1024)).toBe('1.0 TB')
    })
  })

  describe('formatSpeed', () => {
    it('formats zero or invalid speeds safely', () => {
      expect(formatSpeed(0)).toBe('0 B/s')
      expect(formatSpeed(-100)).toBe('0 B/s')
      expect(formatSpeed(NaN)).toBe('0 B/s')
      expect(formatSpeed(Infinity)).toBe('0 B/s')
      expect(formatSpeed(null)).toBe('0 B/s')
      expect(formatSpeed(undefined)).toBe('0 B/s')
    })

    it('formats valid speeds correctly', () => {
      expect(formatSpeed(1024)).toBe('1.0 KB/s')
      expect(formatSpeed(5 * 1024 * 1024)).toBe('5.0 MB/s')
    })
  })

  describe('formatDuration', () => {
    it('returns 0s for zero, negative, NaN or Infinite duration (FINDING-FE-30)', () => {
      expect(formatDuration(0)).toBe('0s')
      expect(formatDuration(-5)).toBe('0s')
      expect(formatDuration(NaN)).toBe('0s')
      expect(formatDuration(Infinity)).toBe('0s')
      expect(formatDuration(-Infinity)).toBe('0s')
      expect(formatDuration(null)).toBe('0s')
      expect(formatDuration(undefined)).toBe('0s')
    })

    it('formats seconds into human readable duration strings', () => {
      expect(formatDuration(45)).toBe('45s')
      expect(formatDuration(125)).toBe('2m 5s')
      expect(formatDuration(3665)).toBe('1h 1m 5s')
      expect(formatDuration(90065)).toBe('1d 1h 1m 5s')
    })
  })

  describe('formatLatencyMs', () => {
    it('returns fallback for nil, NaN or non-finite inputs (FINDING-FE-30)', () => {
      expect(formatLatencyMs(undefined)).toBe('--')
      expect(formatLatencyMs(null)).toBe('--')
      expect(formatLatencyMs(NaN)).toBe('--')
      expect(formatLatencyMs(Infinity)).toBe('--')
      expect(formatLatencyMs(-1)).toBe('--')
      expect(formatLatencyMs(NaN, 1, '0ms')).toBe('0ms')
      expect(formatLatencyMs(undefined, 1, '0ms')).toBe('0ms')
    })

    it('formats valid latency values with specified decimals', () => {
      expect(formatLatencyMs(0)).toBe('0.0ms')
      expect(formatLatencyMs(42.123)).toBe('42.1ms')
      expect(formatLatencyMs(42.123, 2)).toBe('42.12ms')
      expect(formatLatencyMs(150, 0)).toBe('150ms')
    })
  })

  describe('formatDate and formatRelativeTime', () => {
    it('safely handles invalid date inputs', () => {
      expect(formatDate(null, 'Never')).toBe('Never')
      expect(formatDate(undefined, 'Never')).toBe('Never')
      expect(formatShortDate(null, '--')).toBe('--')
      expect(formatRelativeTime(null)).toBe('--')
      expect(formatRelativeTime('invalid-date')).toBe('--')
    })

    it('formats recent timestamps as relative time', () => {
      const now = Date.now()
      expect(formatRelativeTime(new Date(now - 2000))).toBe('just now')
      expect(formatRelativeTime(new Date(now - 30000))).toBe('30s ago')
      expect(formatRelativeTime(new Date(now - 120000))).toBe('2m ago')
      expect(formatRelativeTime(new Date(now - 7200000))).toBe('2h ago')
    })
  })
})
