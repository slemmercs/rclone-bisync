import { describe, it, expect } from 'vitest'
import {
  FILTER_PRESETS,
  mergeExcludePatterns,
  removeExcludePatterns,
  hasAllPatterns,
  hasExcludeChanges,
  profileHasSyncBaseline,
} from './filter-presets'

describe('filter-presets', () => {
  it('defines the three curated presets with non-empty patterns', () => {
    expect(FILTER_PRESETS.map((p) => p.id)).toEqual([
      'office-lockfiles',
      'os-metadata',
      'git-build',
    ])
    for (const preset of FILTER_PRESETS) {
      expect(preset.patterns.length).toBeGreaterThan(0)
    }
  })

  it('merges preset patterns without duplicating existing rules', () => {
    const merged = mergeExcludePatterns(
      ['*.tmp', 'custom.log', '  '],
      ['~$*.docx', '*.tmp', '*.part', '*.part']
    )
    expect(merged).toEqual(['*.tmp', 'custom.log', '~$*.docx', '*.part'])
  })

  it('removes preset patterns while preserving unrelated rules', () => {
    const remaining = removeExcludePatterns(
      ['custom.log', '.DS_Store', 'Thumbs.db', '*.bak'],
      ['.DS_Store', 'Thumbs.db']
    )
    expect(remaining).toEqual(['custom.log', '*.bak'])
  })

  it('detects whether all patterns from a preset are active', () => {
    const office = FILTER_PRESETS[0]
    expect(hasAllPatterns(office.patterns, office.patterns)).toBe(true)
    expect(hasAllPatterns([...office.patterns, 'extra.log'], office.patterns)).toBe(true)
    expect(hasAllPatterns(office.patterns.slice(1), office.patterns)).toBe(false)
  })

  it('compares exclude lists ignoring whitespace, duplicates, and order', () => {
    expect(hasExcludeChanges(['*.tmp', '.DS_Store'], [' .DS_Store ', '*.tmp', '*.tmp'])).toBe(false)
    expect(hasExcludeChanges(['*.tmp'], ['*.tmp', '*.bak'])).toBe(true)
    expect(hasExcludeChanges(['*.tmp', '*.bak'], ['*.tmp'])).toBe(true)
  })

  it('detects whether a profile has an active sync baseline from canonical state.last_sync', () => {
    expect(profileHasSyncBaseline(undefined)).toBe(false)
    expect(profileHasSyncBaseline({ id: 'new' })).toBe(false)
    expect(profileHasSyncBaseline({ id: 'a', state: { last_sync: '2026-12-20T10:00:00Z' } })).toBe(true)
    expect(profileHasSyncBaseline({ id: 'b', state: { last_run_time: '2026-12-20T10:00:00Z' } })).toBe(false)
    expect(profileHasSyncBaseline({ id: 'c', state: { last_run_id: 'sync_123' } })).toBe(false)
  })

  it('SEC-P3-01: keeps all preset patterns free of flag prefixes, newlines, and delimiters', () => {
    for (const preset of FILTER_PRESETS) {
      for (const pattern of preset.patterns) {
        expect(pattern.startsWith('-')).toBe(false)
        expect(pattern).not.toMatch(/[\r\n,]/)
      }
    }
  })
})
