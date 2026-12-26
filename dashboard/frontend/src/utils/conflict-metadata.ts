import { formatShortDate } from '../composables/useFormatters'

export type ComparisonSide = 'local' | 'remote' | 'equal' | 'unknown'
export type HashDeltaStatus = 'match' | 'differ' | 'missing'

const GO_ZERO_TIME_PREFIX = '0001-01-01'

function parseValidTimestamp(iso?: string | null): number | null {
  if (!iso || iso.startsWith(GO_ZERO_TIME_PREFIX)) return null
  const ms = Date.parse(iso)
  return Number.isFinite(ms) && ms > 0 ? ms : null
}

/**
 * Formats a conflict side modification timestamp, treating empty or Go zero-time values as missing.
 */
export function formatConflictModTime(iso?: string | null): string {
  if (parseValidTimestamp(iso) === null) return '--'
  return formatShortDate(iso, '--')
}

/**
 * Determines which side has a strictly newer valid modification timestamp.
 */
export function getNewerSide(localModTime?: string | null, remoteModTime?: string | null): ComparisonSide {
  const localMs = parseValidTimestamp(localModTime)
  const remoteMs = parseValidTimestamp(remoteModTime)
  if (localMs === null || remoteMs === null) return 'unknown'
  if (localMs === remoteMs) return 'equal'
  return localMs > remoteMs ? 'local' : 'remote'
}

/**
 * Determines which side has a strictly larger valid byte size.
 */
export function getLargerSide(localSize?: number | null, remoteSize?: number | null): ComparisonSide {
  if (
    localSize === undefined || localSize === null || !Number.isFinite(localSize) || localSize < 0 ||
    remoteSize === undefined || remoteSize === null || !Number.isFinite(remoteSize) || remoteSize < 0
  ) {
    return 'unknown'
  }
  if (localSize === remoteSize) return 'equal'
  return localSize > remoteSize ? 'local' : 'remote'
}

/**
 * Formats a checksum string into a compact preview while preserving prefix/suffix visibility.
 */
export function formatShortHash(hash?: string | null): string {
  const clean = (hash || '').trim()
  if (!clean) return 'Unavailable'
  if (clean.length <= 16) return clean
  return `${clean.slice(0, 8)}…${clean.slice(-6)}`
}

/**
 * Compares two optional hash strings case-insensitively.
 */
export function getHashDelta(localHash?: string | null, remoteHash?: string | null): HashDeltaStatus {
  const l = (localHash || '').trim().toLowerCase()
  const r = (remoteHash || '').trim().toLowerCase()
  if (!l || !r) return 'missing'
  return l === r ? 'match' : 'differ'
}

/**
 * Normalizes a profile remote name for Explorer API calls.
 */
export function normalizeProfileRemote(remote?: string | null): string {
  const trimmed = (remote || '').trim()
  if (!trimmed) return ''
  return trimmed.endsWith(':') ? trimmed : `${trimmed}:`
}
