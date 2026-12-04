/**
 * Standard styling helper for audit ledger action badges.
 */

export function getActionBadgeClass(action?: string): string {
  if (!action) return 'bg-carbon-elevated text-slate-300 border-carbon-border'
  if (action.includes('SYNC_EXECUTED')) return 'bg-emerald-950/80 text-emerald-300 border-emerald-800/60'
  if (action.includes('DEDUPE')) return 'bg-amber-950/80 text-amber-300 border-amber-800/60'
  if (action.includes('CONFLICT_RESOLVED')) return 'bg-indigo-950/80 text-indigo-300 border-indigo-800/60'
  if (action.includes('DELETION_ACCEPTED')) return 'bg-cyan-950/80 text-cyan-300 border-cyan-800/60'
  if (action.includes('DELETION_RESTORED')) return 'bg-teal-950/80 text-teal-300 border-teal-800/60'
  if (action.includes('ROLLBACK')) return 'bg-rose-950/80 text-rose-300 border-rose-800/60'
  if (action.includes('DISMISSED')) return 'bg-slate-900 text-slate-400 border-slate-700/60'
  if (action.includes('CONFIG') || action.includes('SECRET')) return 'bg-purple-950/80 text-purple-300 border-purple-800/60'
  if (action.includes('FILE_UPLOADED') || action.includes('DIR_CREATED')) return 'bg-sky-950/80 text-sky-300 border-sky-800/60'
  if (action.includes('ITEM_COPIED')) return 'bg-blue-950/80 text-blue-300 border-blue-800/60'
  if (action.includes('ITEM_MOVED')) return 'bg-amber-950/80 text-amber-300 border-amber-800/60'
  if (action.includes('ITEM_DELETED') || action.includes('DIR_PURGED')) return 'bg-rose-950/80 text-rose-300 border-rose-800/60'
  return 'bg-carbon-elevated text-slate-300 border-carbon-border'
}
