export type DedupeMode = 'list' | 'oldest' | 'newest' | 'rename' | 'largest' | 'smallest'

export interface DedupeCandidate {
  id: string
  name: string
  path: string
  size?: number
  modTime?: string
  hash?: string
  stagedAction?: 'keep' | 'delete' | 'rename'
  newPath?: string
  isLocal?: boolean
}

export interface DuplicateGroup {
  hashOrName: string
  title: string
  files: DedupeCandidate[]
  resolved?: boolean
}

export interface DedupeStageAction {
  id?: string
  path: string
  action: 'delete' | 'rename' | 'keep'
  new_name?: string
  size?: number
  mod_time?: string
  candidate?: number
}

export interface StagedActionEntry extends DedupeStageAction {
  key: string
}

export interface DedupeBatchApplyRequest {
  remote: string
  path: string
  profile_id?: string
  actions: DedupeStageAction[]
  trigger_resync?: boolean
  confirmation_token?: string
}

export interface DedupeBatchApplyResponse {
  status: string
  run_id?: string
  success_count: number
  failure_count: number
  errors?: string[]
  resync_queued?: boolean
  resync_message?: string
  error?: string
}

export interface DedupeScanCache {
  remote: string
  path: string
  mode: DedupeMode
  byHash: boolean
  dedupeBoth: boolean
  hasher_accelerated?: boolean
  rawOutput: string
  parsed: any
  runId: string | null
  timestamp: number
}

export interface DedupeBatchProgress {
  total: number
  completed: number
  percent: number
  currentAction: string
  status: 'idle' | 'running' | 'complete' | 'error'
}

export interface DedupeBatchAction {
  action: 'delete' | 'rename' | 'keep'
  path: string
  new_path?: string
}

export interface DedupeBatchRequest {
  remote: string
  actions: DedupeBatchAction[]
  trigger_resync?: boolean
}

export interface DedupeRequest {
  remote: string
  path?: string
  mode?: DedupeMode
  by_hash?: boolean
  dedupe_both?: boolean
  profile_id?: string
  confirmation_token?: string
}

export interface DedupeResponse {
  status: string
  run_id?: string
  remote: string
  path: string
  mode: string
  by_hash?: boolean
  hasher_accelerated?: boolean
  output: string
  local_path?: string
  local_output?: string
  collisions: number
  deleted?: number
  error?: string
  ticket_id?: string
  token?: string
  expires_at?: string
  ttl_seconds?: number
}

// Re-export remote wizard and provider catalog types from remotes module
export { isOAuthProvider } from './remotes'
export type {
  ProviderOption,
  ProviderCatalogItem,
  ProviderCatalogResponse,
  CreateRemotePayload,
  WizardConfigForm,
} from './remotes'

