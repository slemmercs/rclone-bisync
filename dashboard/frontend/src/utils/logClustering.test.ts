import { describe, it, expect } from 'vitest'
import {
  extractPathFromLogMsg,
  getEntryPath,
  getOriginBadge,
  parseJsonLogLine,
  clusterLogEntries,
} from './logClustering'

describe('logClustering utilities', () => {
  describe('extractPathFromLogMsg', () => {
    it('returns null for null, undefined, or empty strings', () => {
      expect(extractPathFromLogMsg('')).toBeNull()
      expect(extractPathFromLogMsg(null as any)).toBeNull()
      expect(extractPathFromLogMsg(undefined as any)).toBeNull()
    })

    it('rejects HTTP access logs and safety threshold messages', () => {
      expect(extractPathFromLogMsg('GET /api/browse → 200 OK')).toBeNull()
      expect(extractPathFromLogMsg('safety threshold: too many deletes (15 > 10)')).toBeNull()
      expect(extractPathFromLogMsg('https://example.com/api/test')).toBeNull()
    })

    it('extracts file path from various rclone log patterns', () => {
      expect(extractPathFromLogMsg('2026/12/18 09:00:00 INFO  : Duplicate ignored: documents/notes.txt'))
        .toBe('documents/notes.txt')

      expect(extractPathFromLogMsg('ERROR : Deleted - old_folder/archive.zip'))
        .toBe('old_folder/archive.zip')

      expect(extractPathFromLogMsg('Transferring file: images/photo.jpg'))
        .toBe('images/photo.jpg')

      expect(extractPathFromLogMsg('Conflict: projects/code.go differs between Path1 and Path2'))
        .toBe('projects/code.go')
    })

    it('extracts paths containing whitespace without truncation (FINDING-FE-02)', () => {
      // Double quoted paths with spaces
      expect(extractPathFromLogMsg('2026-12-18 10:00:00 INFO : file="Financial Report Q4 2026.pdf": Copied'))
        .toBe('Financial Report Q4 2026.pdf')

      expect(extractPathFromLogMsg('path="/mnt/data/My Documents/annual budget.xlsx"'))
        .toBe('/mnt/data/My Documents/annual budget.xlsx')

      // Single quoted paths with spaces
      expect(extractPathFromLogMsg("dest='My Shared Folder/Client Presentation 2026.key'"))
        .toBe('My Shared Folder/Client Presentation 2026.key')

      // Symbols and parentheses in paths with spaces
      expect(extractPathFromLogMsg('item="Shared Drive/Report (v2) - Final 2026.xlsx"'))
        .toBe('Shared Drive/Report (v2) - Final 2026.xlsx')

      // Unquoted paths without spaces
      expect(extractPathFromLogMsg('src=archive_2026.tar.gz'))
        .toBe('archive_2026.tar.gz')
    })

    it('strips remote prefixes and normalizes backslashes', () => {
      const msg = 'Transferring: Path1 "gdrive{tCwNP}:/finance\\2026\\budget.xlsx"'
      const res = extractPathFromLogMsg(msg)
      expect(res).toBe('finance/2026/budget.xlsx')
    })
  })

  describe('clusterLogEntries', () => {
    it('clusters consecutive identical short messages without suppression (FINDING-FE-07)', () => {
      const entries = [
        { id: '1', msg: 'Done', level: 'INFO', type: 'sync', time: '10:00:01' },
        { id: '2', msg: 'Done', level: 'INFO', type: 'sync', time: '10:00:02' },
        { id: '3', msg: 'Done', level: 'INFO', type: 'sync', time: '10:00:03' },
      ] as any[]

      const clusters = clusterLogEntries(entries, true)
      expect(clusters).toHaveLength(1)
      expect(clusters[0].count).toBe(3)
      expect(clusters[0].isCluster).toBe(true)
      expect(clusters[0].entries).toHaveLength(3)
    })
  })

  describe('getEntryPath', () => {
    it('prefers explicit entry.object over details or message', () => {
      const entry = {
        object: 'primary/file.txt',
        details: { item_path: 'secondary/file.txt' },
        msg: 'Transferring file: fallback/file.txt',
      }
      expect(getEntryPath(entry as any)).toBe('primary/file.txt')
    })

    it('falls back to details.item_path when object is missing', () => {
      const entry = {
        details: { item_path: 'secondary/file.txt' },
        msg: 'Transferring file: fallback/file.txt',
      }
      expect(getEntryPath(entry as any)).toBe('secondary/file.txt')
    })

    it('falls back to parsed message when object and details are absent', () => {
      const entry = {
        msg: 'Transferring: media/video.mp4',
      }
      expect(getEntryPath(entry as any)).toBe('media/video.mp4')
    })

    it('returns null when entry is null or empty', () => {
      expect(getEntryPath(null)).toBeNull()
      expect(getEntryPath({})).toBeNull()
    })
  })

  describe('getOriginBadge', () => {
    it('classifies known origin tags correctly', () => {
      expect(getOriginBadge('mcp_agent')).toBe('MCP')
      expect(getOriginBadge('http_rest_api')).toBe('API')
      expect(getOriginBadge('scheduler_cron')).toBe('SCHED')
      expect(getOriginBadge('cli_runner')).toBe('CLI')
      expect(getOriginBadge(null)).toBe('SYSTEM')
      expect(getOriginBadge('')).toBe('SYSTEM')
    })
  })

  describe('parseJsonLogLine', () => {
    it('returns null for null or empty inputs', () => {
      expect(parseJsonLogLine(null)).toBeNull()
      expect(parseJsonLogLine('')).toBeNull()
    })

    it('parses structured JSON logs', () => {
      const jsonLine = JSON.stringify({
        time: '2026-12-18T09:15:00Z',
        level: 'INFO',
        msg: 'Sync completed successfully',
        type: 'sync',
      })
      const parsed = parseJsonLogLine(jsonLine)
      expect(parsed).not.toBeNull()
      expect(parsed?.msg).toBe('Sync completed successfully')
    })

    it('parses legacy rclone log lines', () => {
      const legacyLine = '2026-12-18 09:15:00 [ERROR] Failed to connect to remote'
      const parsed = parseJsonLogLine(legacyLine)
      expect(parsed).not.toBeNull()
      expect(parsed?.level).toContain('ERROR')
      expect(parsed?.msg).toBe('Failed to connect to remote')
    })

    it('handles http_access logs with valid and invalid duration_ms (FINDING-FE-06)', () => {
      const validAccess = JSON.stringify({
        msg: 'http_access',
        method: 'GET',
        path: '/api/telemetry',
        status: 200,
        duration_ms: 12.34,
      })
      const parsedValid = parseJsonLogLine(validAccess)
      expect(parsedValid?.msg).toBe('GET /api/telemetry → 200 (12.3ms)')

      const invalidAccess = JSON.stringify({
        msg: 'http_access',
        method: 'POST',
        path: '/api/sync',
        status: 500,
        duration_ms: 'invalid_duration',
      })
      const parsedInvalid = parseJsonLogLine(invalidAccess)
      expect(parsedInvalid?.msg).toBe('POST /api/sync → 500')
      expect(parsedInvalid?.msg).not.toContain('NaN')
    })
  })
})
