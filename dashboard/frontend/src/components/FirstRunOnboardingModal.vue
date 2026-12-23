<script setup lang="ts">
import Dialog from 'primevue/dialog'

defineProps<{
  visible: boolean
  remotesCount: number
}>()

const emit = defineEmits<{
  (e: 'update:visible', value: boolean): void
  (e: 'connectRemote'): void
  (e: 'createProfile'): void
  (e: 'dismiss'): void
}>()
</script>

<template>
  <Dialog
    :visible="visible"
    @update:visible="(val) => { if (!val) emit('dismiss') }"
    modal
    :closable="true"
    header="Welcome to Bisync Hub"
    :style="{ width: '36rem', maxWidth: '95vw' }"
    class="bg-carbon-900 border border-carbon-800 rounded-xl text-slate-200"
  >
    <div class="space-y-4 text-xs text-slate-300" data-testid="first-run-onboarding-modal">
      <p class="text-carbon-400 leading-relaxed">
        No sync profiles are configured yet. Complete these two steps to safely connect storage, seed your
        <code class="text-cyan-300 font-mono">RCLONE_TEST</code> canary, and run a dry-run baseline check.
      </p>

      <!-- Step 1: Connect a Remote -->
      <div
        class="p-4 rounded-xl border transition-colors flex items-start justify-between gap-4"
        :class="
          remotesCount > 0
            ? 'bg-emerald-500/10 border-emerald-500/30'
            : 'bg-carbon-950 border-carbon-800'
        "
      >
        <div class="flex items-start gap-3">
          <div
            class="w-7 h-7 rounded-full flex items-center justify-center shrink-0 font-bold text-xs"
            :class="
              remotesCount > 0
                ? 'bg-emerald-500/20 text-emerald-400 border border-emerald-500/40'
                : 'bg-electric-blue/15 text-electric-blue border border-electric-blue/40'
            "
          >
            <i v-if="remotesCount > 0" class="pi pi-check text-xs"></i>
            <span v-else>1</span>
          </div>
          <div class="space-y-1">
            <div class="font-semibold text-slate-100 text-sm">
              Connect a Remote
              <span v-if="remotesCount > 0" class="ml-1.5 text-[11px] font-mono text-emerald-400">
                ({{ remotesCount }} configured)
              </span>
            </div>
            <p class="text-carbon-400 leading-snug">
              Configure a cloud or local alias remote in rclone (Google Drive, S3, SFTP, or local storage).
            </p>
          </div>
        </div>
        <button
          type="button"
          data-testid="onboarding-connect-remote"
          @click="emit('connectRemote')"
          class="px-3 py-1.5 rounded-lg text-xs font-semibold shrink-0 cursor-pointer transition-colors"
          :class="
            remotesCount > 0
              ? 'bg-carbon-850 hover:bg-carbon-800 text-carbon-200 border border-carbon-700'
              : 'bg-electric-blue hover:bg-sky-400 text-black'
          "
        >
          {{ remotesCount > 0 ? 'Add Another' : 'Connect Remote' }}
        </button>
      </div>

      <!-- Step 2: Create & Verify First Sync Profile -->
      <div
        class="p-4 rounded-xl border transition-colors flex items-start justify-between gap-4"
        :class="
          remotesCount > 0
            ? 'bg-carbon-950 border-carbon-800'
            : 'bg-carbon-950/60 border-carbon-800/60 opacity-60'
        "
      >
        <div class="flex items-start gap-3">
          <div
            class="w-7 h-7 rounded-full flex items-center justify-center shrink-0 font-bold text-xs"
            :class="
              remotesCount > 0
                ? 'bg-electric-blue/15 text-electric-blue border border-electric-blue/40'
                : 'bg-carbon-850 text-carbon-500 border border-carbon-700'
            "
          >
            2
          </div>
          <div class="space-y-1">
            <div class="font-semibold text-slate-100 text-sm">
              Create &amp; Verify First Sync Profile
            </div>
            <p class="text-carbon-400 leading-snug">
              Pair a local folder with your remote, then follow the guided stepper to seed
              <code class="text-cyan-300 font-mono">RCLONE_TEST</code> and run a dry-run check.
            </p>
          </div>
        </div>
        <button
          type="button"
          data-testid="onboarding-create-profile"
          :disabled="remotesCount === 0"
          @click="emit('createProfile')"
          class="px-3 py-1.5 rounded-lg text-xs font-semibold shrink-0 transition-colors"
          :class="
            remotesCount > 0
              ? 'bg-electric-blue hover:bg-sky-400 text-black cursor-pointer'
              : 'bg-carbon-850 text-carbon-500 border border-carbon-700 cursor-not-allowed'
          "
        >
          Create Profile
        </button>
      </div>
    </div>

    <template #footer>
      <div class="flex items-center justify-between w-full">
        <span class="text-[11px] text-carbon-500 font-mono">
          You can always reopen setup from Fleet or Remotes.
        </span>
        <button
          type="button"
          data-testid="onboarding-dismiss"
          @click="emit('dismiss')"
          class="px-3 py-1.5 rounded-lg bg-carbon-850 hover:bg-carbon-800 text-carbon-300 text-xs font-semibold cursor-pointer transition-colors"
        >
          Skip / Dismiss
        </button>
      </div>
    </template>
  </Dialog>
</template>
