export type TransferOperation = 'copy' | 'sync' | 'move' | 'copyfile' | 'movefile'

export type TransferStatus =
  | 'pending'
  | 'waiting_for_sync'
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'cancelled'

export interface TransferJobStats {
  bytes: number
  total_bytes: number
  transfers: number
  total_transfers: number
  checks: number
  total_checks: number
  deletes: number
  deleted_dirs: number
  listed: number
  renames: number
  server_side_copies: number
  server_side_moves: number
  server_side_move_bytes: number
  errors: number
  fatal_error: boolean
  retry_error: boolean
  speed: number
  eta?: number | null
}

export interface TransferPreviewCounts {
  total_bytes: number
  total_transfers: number
  deletes: number
  deleted_dirs: number
  renames: number
  server_side_moves: number
  listed: number
}

export interface TransferDryRunPreview {
  ticket_id: string
  expires_at: string
  operation: TransferOperation
  src_fs: string
  dst_fs: string
  exclude_rules?: string[]
  counts: TransferPreviewCounts
  stats: TransferJobStats
  fallback_listing?: boolean
}

export interface TransferJob {
  id: string
  operation: TransferOperation
  status: TransferStatus
  src_fs: string
  dst_fs: string
  src_remote?: string
  dst_remote?: string
  exclude_rules?: string[]
  rc_job_id?: number
  rc_execute_id?: string
  rc_group: string
  blocking_profile_id?: string
  preview?: TransferPreviewCounts
  stats: TransferJobStats
  error_code?: string
  error_message?: string
  actor?: string
  created_at: string
  updated_at: string
  started_at?: string | null
  completed_at?: string | null
  deferral_deadline?: string | null
}

export interface TransferListResponse {
  jobs: TransferJob[]
  total: number
}

export interface TransferRequest {
  operation: TransferOperation
  src_fs: string
  dst_fs: string
  src_remote?: string
  dst_remote?: string
  exclude_rules?: string[]
  ticket_id?: string
  actor?: string
}

export function requiresDryRun(op: TransferOperation): boolean {
  return op === 'sync' || op === 'move' || op === 'movefile'
}

export function isTerminalStatus(status: TransferStatus): boolean {
  return status === 'succeeded' || status === 'failed' || status === 'cancelled'
}
