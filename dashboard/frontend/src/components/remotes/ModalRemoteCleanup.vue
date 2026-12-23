<script setup lang="ts">
import { formatBytes } from '../../composables/useFormatters'

interface Props {
  visible: boolean
  remote: Record<string, any> | null
  loading?: boolean
  error?: string | null
}

const props = withDefaults(defineProps<Props>(), {
  loading: false,
  error: null,
})

const emit = defineEmits<{
  (e: 'update:visible', val: boolean): void
  (e: 'confirm', name: string): void
}>()

function close() {
  if (props.loading) return
  emit('update:visible', false)
}

function handleConfirm() {
  if (props.loading || !props.remote?.name) return
  emit('confirm', props.remote.name)
}
</script>

<template>
  <div
    v-if="visible && remote"
    class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-xs p-4"
    role="dialog"
    aria-modal="true"
    aria-labelledby="cleanup-modal-title"
    @click.self="close"
  >
    <div class="bg-carbon-surface border border-amber-500/40 rounded-2xl max-w-md w-full p-6 space-y-4 shadow-2xl">
      <div class="flex items-start gap-3">
        <div class="p-2.5 rounded-xl bg-amber-500/10 border border-amber-500/30 text-amber-400 shrink-0">
          <i class="pi pi-trash text-lg" aria-hidden="true"></i>
        </div>
        <div class="space-y-1">
          <h3 id="cleanup-modal-title" class="text-white font-bold text-base">
            Empty trash for <span class="font-mono text-amber-300">{{ remote.name }}</span>?
          </h3>
          <p class="text-xs text-slate-300 leading-relaxed">
            This permanently deletes all items in the remote recycle bin / trash folder
            <span v-if="remote.about && remote.about.trashed > 0" class="font-mono text-amber-300">
              ({{ formatBytes(remote.about.trashed) }})
            </span>.
            This action cannot be undone.
          </p>
        </div>
      </div>

      <div
        v-if="error"
        class="p-3 rounded-xl bg-rose-950/50 border border-rose-500/40 text-xs text-rose-200 font-mono"
        role="alert"
      >
        {{ error }}
      </div>

      <div class="flex items-center justify-end gap-2 pt-2 border-t border-carbon-border">
        <button
          type="button"
          :disabled="loading"
          @click="close"
          class="px-3.5 py-1.5 rounded-xl bg-carbon-elevated hover:bg-slate-800 text-slate-300 border border-carbon-border text-xs font-semibold cursor-pointer disabled:opacity-50"
        >
          Cancel
        </button>
        <button
          type="button"
          :disabled="loading"
          @click="handleConfirm"
          data-testid="confirm-cleanup-btn"
          class="px-3.5 py-1.5 rounded-xl bg-amber-500 hover:bg-amber-400 text-slate-950 text-xs font-bold cursor-pointer disabled:opacity-50 flex items-center gap-1.5"
        >
          <i v-if="loading" class="pi pi-spin pi-spinner text-xs" aria-hidden="true"></i>
          <span>{{ loading ? 'Emptying...' : 'Empty Trash' }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
