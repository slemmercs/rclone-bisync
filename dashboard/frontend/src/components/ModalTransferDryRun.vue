<script setup lang="ts">
import { computed } from 'vue'
import Dialog from 'primevue/dialog'
import { useTransfersStore } from '../stores/transfers'

const store = useTransfersStore()

const preview = computed(() => store.dryRunPreview)
const pendingSrcRemote = computed(() => store.pendingRequest?.src_remote ?? '')
const pendingDstRemote = computed(() => store.pendingRequest?.dst_remote ?? '')
const isDestructive = computed(
  () =>
    preview.value?.operation === 'sync' ||
    preview.value?.operation === 'move' ||
    preview.value?.operation === 'movefile'
)

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val.toFixed(idx === 0 ? 0 : 1)} ${units[idx]}`
}

async function handleConfirm() {
  try {
    await store.confirmDryRun()
    store.openDock()
  } catch {
    // Error is already captured in store.error for inline display
  }
}
</script>

<template>
  <Dialog
    :visible="store.isPreviewModalOpen"
    @update:visible="(val) => { if (!val && !store.submitting) store.clearPreview() }"
    :closable="!store.submitting"
    :closeOnEscape="!store.submitting"
    modal
    header="Confirm Transfer Dry-Run Preview"
    :style="{ width: '36rem' }"
    class="bg-carbon-900 border border-carbon-800 rounded-xl text-slate-200"
  >
    <div v-if="preview" class="space-y-4 text-xs">
      <div
        v-if="isDestructive"
        class="p-3 rounded-lg bg-amber-500/10 border border-amber-500/30 text-amber-200 flex items-start gap-2.5"
      >
        <i class="pi pi-exclamation-triangle text-amber-400 mt-0.5 shrink-0"></i>
        <span>
          <strong class="uppercase">{{ preview.operation }}</strong> modifies or removes source/destination files.
          Review the dry-run counts below before confirming execution.
        </span>
      </div>

      <div class="grid grid-cols-1 gap-2 rounded-lg bg-carbon-950/70 border border-carbon-800 p-3 font-mono text-[11px]">
        <div class="flex items-center justify-between gap-2">
          <span class="text-carbon-400">Source</span>
          <span class="text-slate-100 truncate">{{ preview.src_fs }}{{ pendingSrcRemote ? `/${pendingSrcRemote}` : '' }}</span>
        </div>
        <div class="flex items-center justify-between gap-2">
          <span class="text-carbon-400">Destination</span>
          <span class="text-slate-100 truncate">{{ preview.dst_fs }}{{ pendingDstRemote ? `/${pendingDstRemote}` : '' }}</span>
        </div>
        <div class="flex items-center justify-between gap-2">
          <span class="text-carbon-400">Ticket Expires</span>
          <span class="text-slate-300">{{ new Date(preview.expires_at).toLocaleTimeString() }}</span>
        </div>
      </div>

      <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
        <div class="rounded-lg bg-carbon-950/70 border border-carbon-800 p-2.5">
          <div class="text-[10px] uppercase tracking-wider text-carbon-400">Transfers</div>
          <div class="text-sm font-semibold text-electric-300 mt-0.5">{{ preview.counts.total_transfers }}</div>
        </div>
        <div class="rounded-lg bg-carbon-950/70 border border-carbon-800 p-2.5">
          <div class="text-[10px] uppercase tracking-wider text-carbon-400">Size</div>
          <div class="text-sm font-semibold text-slate-100 mt-0.5">{{ formatBytes(preview.counts.total_bytes) }}</div>
        </div>
        <div class="rounded-lg bg-carbon-950/70 border border-carbon-800 p-2.5">
          <div class="text-[10px] uppercase tracking-wider text-carbon-400">Deletes</div>
          <div
            class="text-sm font-semibold mt-0.5"
            :class="preview.counts.deletes > 0 ? 'text-rose-400' : 'text-slate-300'"
          >
            {{ preview.counts.deletes }}
          </div>
        </div>
        <div class="rounded-lg bg-carbon-950/70 border border-carbon-800 p-2.5">
          <div class="text-[10px] uppercase tracking-wider text-carbon-400">Server Moves</div>
          <div class="text-sm font-semibold text-emerald-300 mt-0.5">{{ preview.counts.server_side_moves }}</div>
        </div>
      </div>

      <div v-if="store.error" class="p-2.5 rounded-lg bg-rose-500/10 border border-rose-500/30 text-rose-200">
        {{ store.error }}
      </div>
    </div>

    <template #footer>
      <div class="flex items-center justify-end gap-2">
        <button
          type="button"
          :disabled="store.submitting"
          class="px-3 py-1.5 rounded-lg bg-carbon-850 hover:bg-carbon-800 disabled:opacity-50 text-carbon-300 text-xs font-semibold cursor-pointer transition-colors"
          @click="store.clearPreview()"
        >
          Cancel
        </button>
        <button
          type="button"
          :disabled="store.submitting"
          class="px-3 py-1.5 rounded-lg bg-amber-600 hover:bg-amber-500 disabled:opacity-50 text-white text-xs font-semibold cursor-pointer transition-colors flex items-center gap-1.5"
          @click="handleConfirm"
        >
          <i class="pi pi-check text-xs"></i>
          <span>{{ store.submitting ? 'Starting…' : 'Confirm & Execute' }}</span>
        </button>
      </div>
    </template>
  </Dialog>
</template>
