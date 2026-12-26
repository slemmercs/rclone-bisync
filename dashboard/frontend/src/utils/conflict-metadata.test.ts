import { describe, it, expect } from 'vitest'
import {
  formatConflictModTime,
  formatShortHash,
  formatSuggestedAction,
  getHashDelta,
  getLargerSide,
  getNewerSide,
  joinRemotePath,
  normalizeProfileRemote,
} from './conflict-metadata'

describe('conflict-metadata', () => {
  it('formats valid timestamps and hides empty/Go zero-time values', () => {
    expect(formatConflictModTime('')).toBe('--')
    expect(formatConflictModTime(null)).toBe('--')
    expect(formatConflictModTime('0001-01-01T00:00:00Z')).toBe('--')
    expect(formatConflictModTime('not-a-date')).toBe('--')
    expect(formatConflictModTime('2026-12-26T10:15:30Z')).not.toBe('--')
  })

  it('computes newer timestamp side neutrally', () => {
    expect(getNewerSide('2026-12-26T12:00:00Z', '2026-12-26T10:00:00Z')).toBe('local')
    expect(getNewerSide('2026-12-26T08:00:00Z', '2026-12-26T10:00:00Z')).toBe('remote')
    expect(getNewerSide('2026-12-26T10:00:00Z', '2026-12-26T10:00:00Z')).toBe('equal')
    expect(getNewerSide('0001-01-01T00:00:00Z', '2026-12-26T10:00:00Z')).toBe('unknown')
    expect(getNewerSide(undefined, '2026-12-26T10:00:00Z')).toBe('unknown')
  })

  it('computes larger size side neutrally', () => {
    expect(getLargerSide(2048, 1024)).toBe('local')
    expect(getLargerSide(512, 1024)).toBe('remote')
    expect(getLargerSide(1024, 1024)).toBe('equal')
    expect(getLargerSide(-1, 1024)).toBe('unknown')
    expect(getLargerSide(undefined, 1024)).toBe('unknown')
  })

  it('formats short hashes and handles missing values gracefully', () => {
    expect(formatShortHash('')).toBe('Unavailable')
    expect(formatShortHash(null)).toBe('Unavailable')
    expect(formatShortHash('abcd1234ef56')).toBe('abcd1234ef56')
    expect(formatShortHash('0123456789abcdef0123456789abcdef')).toBe('01234567…abcdef')
  })

  it('computes hash delta case-insensitively', () => {
    expect(getHashDelta('ABCDEF', 'abcdef')).toBe('match')
    expect(getHashDelta('abc123', 'def456')).toBe('differ')
    expect(getHashDelta('abc123', '')).toBe('missing')
    expect(getHashDelta(null, null)).toBe('missing')
  })

  it('normalizes profile remote names with trailing colon', () => {
    expect(normalizeProfileRemote('gdrive')).toBe('gdrive:')
    expect(normalizeProfileRemote('gdrive:')).toBe('gdrive:')
    expect(normalizeProfileRemote('   ')).toBe('')
  })

  it('joins remote_path with relative path and rejects traversal segments (BUG-2)', () => {
    expect(joinRemotePath('Backups/Work', 'docs/report.md')).toBe('Backups/Work/docs/report.md')
    expect(joinRemotePath('/Backups/Work/', '/docs/report.md')).toBe('Backups/Work/docs/report.md')
    expect(joinRemotePath('', 'docs/report.md')).toBe('docs/report.md')
    expect(joinRemotePath('Backups', '../secret.txt')).toBe('')
  })

  it('formats heuristic action slugs into clear operator labels', () => {
    expect(formatSuggestedAction('restore-item')).toBe('Restore Item')
    expect(formatSuggestedAction('accept-delete')).toBe('Confirm Delete')
    expect(formatSuggestedAction('keep-local')).toBe('Keep Local')
    expect(formatSuggestedAction('keep-remote')).toBe('Keep Remote')
    expect(formatSuggestedAction('keep-both')).toBe('Keep Both')
  })
})
