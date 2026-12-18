import type { BrowseItem } from './models'

/**
 * Re-export canonical API contract models from models.gen.ts.
 */
export type {
  FilePreviewResponse,
  CompareItemRequest,
  CompareItemResult,
  FileCompareResponse,
  CopyRequest,
  CopyResponse,
  MoveRequest,
  MoveResponse,
  MkdirRequest,
  MkdirResponse,
  DeleteRequest,
  DeleteResponse,
} from './models.gen'

export interface CompareSelectItem {
  remote: string
  path: string
  name: string
  size: number
  modTime?: string
  pane: 'left' | 'right'
}

export interface UploadQueueItem {
  id: string
  profile_id: string
  remote: string
  path: string
  file_name: string
  size: number
  status: 'queued' | 'waiting_for_sync' | 'uploading' | 'completed' | 'failed' | string
  error?: string
  created_at?: string
}

export interface UploadDockStatus {
  pending_count: number
  is_sync_active: boolean
  items: UploadQueueItem[]
}

export const PREVIEWABLE_EXTENSIONS = new Set([
  '.txt', '.md', '.markdown', '.log', '.conf', '.ini', '.env', '.csv',
  '.json', '.yaml', '.yml', '.xml', '.html', '.htm', '.css', '.js', '.ts',
  '.go', '.sh', '.bash', '.py', '.rs', '.sql',
  '.png', '.jpg', '.jpeg', '.gif', '.webp', '.svg', '.bmp', '.ico', '.pdf',
])

export interface BreadcrumbItem {
  name: string
  path: string
  title?: string
  isEllipsis?: boolean
}

export type ExplorerSortField = 'name' | 'type' | 'mtime' | 'size'

export function isItemPreviewable(item: { Name?: string; IsDir?: boolean } | null | undefined): boolean {
  if (!item || item.IsDir) return false
  const name = (item.Name || '').toLowerCase()
  const dotIndex = name.lastIndexOf('.')
  if (dotIndex === -1) return false
  const ext = name.slice(dotIndex)
  return PREVIEWABLE_EXTENSIONS.has(ext)
}


export interface ExplorerDragPayload {
  item: BrowseItem
  sourcePane: 'left' | 'right'
  sourceRemote: string
  sourcePath: string
}
