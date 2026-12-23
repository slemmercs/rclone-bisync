<script setup lang="ts">
import Dialog from 'primevue/dialog'
import { useTransfersStore } from '../stores/transfers'
import { useProfilesStore } from '../stores/profiles'
import { isTerminalStatus, type TransferStatus } from '../types/transfer'

const store = useTransfersStore()
const profilesStore = useProfilesStore()

function profileDisplayName(profileId: string): string {
  const match = profilesStore.profiles.find((p) => p.id === profileId)
  return match?.name || profileId
}

function statusBadgeClass(status: TransferStatus): string {
  switch (status) {
    case 'running':
      return 'bg-electric-500/15 text-electric-300 border-electric-500/30'
    case 'waiting_for_sync':
      return 'bg-amber-500/15 text-amber-300 border-amber-500/30'
    case 'succeeded':
      return 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30'
    case 'failed':
      return 'bg-rose-500/15 text-rose-300 border-rose-500/30'
    case 'cancelled':
      return 'bg-slate-500/15 text-slate-300 border-slate-500/30'
    default:
      return 'bg-carbon-800 text-carbon-300 border-carbon-700'
  }
}

async function handleCancel(id: string) {
  try {
    await store.cancelJob(id)
  } catch {
    // Error is captured in store.error
  }
}
</script>

<template>
  <Dialog
    :visible="store.isDockOpen"
    @update:visible="(val) => { if (!val) store.closeDock() }"
    modal
    header="Async Transfers & Jobs"
    :style="{ width: '48rem' }"
    class="bg-carbon-900 border border-carbon-800 rounded-xl text-slate-200"
  >
    <div class="space-y-3 text-xs">
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-2 text-carbon-400">
          <span>{{ store.activeCount }} active</span>
          <span v-if="store.deferredCount > 0" class="text-amber-300">
            · {{ store.deferredCount }} waiting for sync
          </span>
        </div>
        <button
          type="button"
          :disabled="store.loading"
          class="px-2.5 py-1 rounded bg-carbon-850 hover:bg-carbon-800 disabled:opacity-50 text-slate-200 font-medium cursor-pointer transition-colors flex items-center gap-1.5"
          @click="store.fetchJobs()"
        >
          <i :class="store.loading ? 'pi pi-spin pi-spinner' : 'pi pi-refresh'" class="text-[10px]"></i>
          <span>Refresh</span>
        </button>
      </div>

      <div v-if="store.error" class="p-2.5 rounded-lg bg-rose-500/10 border border-rose-500/30 text-rose-200">
        {{ store.error }}
      </div>

      <div v-if="store.jobs.length === 0" class="py-8 text-center text-carbon-400 border border-dashed border-carbon-800 rounded-lg">
        No async transfer jobs recorded yet.
      </div>

      <div v-else class="space-y-2 max-h-96 overflow-y-auto pr-1">
        <div
          v-for="job in store.jobs"
          :key="job.id"
          class="p-3 rounded-lg bg-carbon-950/70 border border-carbon-800 flex items-start justify-between gap-3"
        >
          <div class="min-w-0 flex-1 space-y-1">
            <div class="flex items-center gap-2 flex-wrap">
              <span class="uppercase font-mono text-[10px] px-1.5 py-0.5 rounded bg-carbon-850 text-slate-200">
                {{ job.operation }}
              </span>
              <span
                class="text-[10px] font-semibold px-1.5 py-0.5 rounded border"
                :class="statusBadgeClass(job.status)"
              >
                {{ job.status }}
              </span>
              <span v-if="job.blocking_profile_id && job.status === 'waiting_for_sync'" class="text-[10px] text-amber-300">
                blocked by {{ profileDisplayName(job.blocking_profile_id) }}
              </span>
            </div>
            <div class="font-mono text-[11px] text-slate-300 truncate">
              {{ job.src_fs }} → {{ job.dst_fs }}
            </div>
            <div class="text-[10px] text-carbon-400 flex items-center gap-3">
              <span>{{ job.stats?.transfers ?? 0 }} / {{ job.stats?.total_transfers ?? 0 }} files</span>
              <span v-if="(job.stats?.server_side_moves ?? 0) > 0" class="text-emerald-300">
                {{ job.stats?.server_side_moves }} server moves
              </span>
              <span v-if="job.error_message" class="text-rose-300 truncate">
                {{ job.error_message }}
              </span>
            </div>
          </div>

          <button
            v-if="!isTerminalStatus(job.status)"
            type="button"
            :disabled="store.isCancelling(job.id)"
            class="px-2.5 py-1 rounded bg-rose-500/15 hover:bg-rose-500/25 disabled:opacity-50 border border-rose-500/30 text-rose-200 text-[11px] font-semibold cursor-pointer shrink-0 transition-colors"
            @click="handleCancel(job.id)"
          >
            {{ store.isCancelling(job.id) ? 'Cancelling…' : 'Cancel' }}
          </button>
        </div>
      </div>
    </div>
  </Dialog>
</template>
