import type { Profile } from '../types/models'

export interface FilterPreset {
  id: string
  label: string
  description: string
  patterns: string[]
}

export const FILTER_PRESETS: FilterPreset[] = [
  {
    id: 'office-lockfiles',
    label: 'Office / Temp Lockfiles',
    description: 'Skip Microsoft Office lockfiles and temporary editor/download artifacts.',
    patterns: ['~$*.docx', '~$*.xlsx', '~$*.pptx', '*.tmp', '*.part', '*.swp'],
  },
  {
    id: 'os-metadata',
    label: 'OS Metadata',
    description: 'Skip macOS and Windows Finder/Explorer metadata and trash folders.',
    patterns: ['.DS_Store', 'Thumbs.db', 'desktop.ini', '._*', '.Spotlight-V100/**', '.Trashes/**'],
  },
  {
    id: 'git-build',
    label: 'Git / Build Artifacts',
    description: 'Skip VCS internals, dependency trees, build outputs, and Python bytecode.',
    patterns: ['.git/**', 'node_modules/**', 'dist/**', 'build/**', '__pycache__/**', '*.pyc'],
  },
]

function normalizePatterns(patterns: string[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of patterns) {
    const trimmed = raw.trim()
    if (!trimmed || seen.has(trimmed)) continue
    seen.add(trimmed)
    out.push(trimmed)
  }
  return out
}

export function mergeExcludePatterns(existing: string[], additions: string[]): string[] {
  return normalizePatterns([...existing, ...additions])
}

export function removeExcludePatterns(existing: string[], removals: string[]): string[] {
  const dropSet = new Set(removals.map((p) => p.trim()).filter(Boolean))
  return normalizePatterns(existing).filter((p) => !dropSet.has(p))
}

export function hasAllPatterns(existing: string[], required: string[]): boolean {
  const set = new Set(normalizePatterns(existing))
  return required.length > 0 && required.every((p) => set.has(p.trim()))
}

export function hasExcludeChanges(original: string[], current: string[]): boolean {
  const a = new Set(normalizePatterns(original))
  const b = new Set(normalizePatterns(current))
  if (a.size !== b.size) return true
  for (const item of a) {
    if (!b.has(item)) return true
  }
  return false
}

export function profileHasSyncBaseline(profile?: Partial<Profile> | null): boolean {
  const state = profile?.state
  if (!state) return false
  return Boolean(state.last_sync || state.last_run_time || state.last_run_id)
}
