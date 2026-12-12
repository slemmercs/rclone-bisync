<script setup lang="ts">
import { ref, computed, watch, onUnmounted } from 'vue'
import Dialog from 'primevue/dialog'
import { useProfilesStore } from '../stores/profiles'
import { useToastNotification } from '../composables/useToastNotification'
import type { IntegrityCheckResult } from '../types/models'

const profilesStore = useProfilesStore()
const toast = useToastNotification()

const download = ref(false)
const oneWay = ref(false)
const loading = ref(false)
const polling = ref(false)
const checkResult = ref<IntegrityCheckResult | null>(null)
let pollTimer: ReturnType<typeof setInterval> | null = null

const profileId = computed(() => profilesStore.integrityTargetProfileId || '')

watch(
  () => profilesStore.integrityModalOpen,
  async (open) => {
    if (open && profileId.value) {
      checkResult.value = null
      try {
        const res = await profilesStore.fetchIntegrityStatus(profileId.value)
        checkResult.value = res
        if (res.status === 'running') startPolling()
      } catch (_) {}
    } else {
      stopPolling()
    }
  }
)

onUnmounted(() => stopPolling())

function startPolling() {
  stopPolling()
  polling.value = true
  pollTimer = setInterval(async () => {
    if (!profileId.value) return
    try {
      const res = await profilesStore.fetchIntegrityStatus(profileId.value)
      checkResult.value = res
      if (res.status !== 'running') {
        stopPolling()
        if (res.status === 'completed' && res.differences === 0) {
          toast.success(`Integrity verified: 0 differences for ${profileId.value}`)
        } else if (res.status === 'completed' && res.differences > 0) {
          toast.error(`Drift detected: ${res.differences} difference(s) for ${profileId.value}`)
        }
      }
    } catch (_) {
      stopPolling()
    }
  }, 1500)
}

function stopPolling() {
  polling.value = false
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

async function startVerification() {
  if (!profileId.value) return
  loading.value = true
  try {
    const res = await profilesStore.triggerIntegrityCheck(profileId.value, {
      download: download.value,
      oneWay: oneWay.value,
    })
    checkResult.value = res
    toast.success(`Integrity verification job #${res.job_id} dispatched.`)
    startPolling()
  } catch (err: any) {
    toast.error(err.message || 'Failed to dispatch integrity check')
  } finally {
    loading.value = false
  }
}

function close() {
  stopPolling()
  profilesStore.closeIntegrityModal()
}
</script>

<template>
  <Dialog
    :visible="profilesStore.integrityModalOpen"
    @update:visible="(val) => !val && close()"
    modal
    header="Deep Parity & Integrity Verification"
    :style="{ width: '42rem', maxWidth: '95vw' }"
    :closable="true"
    class="bg-carbon-900 border border-carbon-700 text-carbon-50 shadow-2xl"
  >
    <div class="space-y-4 text-xs font-sans">
      <div class="bg-carbon-950 p-3 rounded-lg border border-carbon-800 flex items-center justify-between gap-3">
        <div>
          <div class="flex items-center gap-2">
            <span class="font-bold text-carbon-100 uppercase tracking-wide">Parity Audit</span>
            <span class="px-2 py-0.5 rounded bg-carbon-800 text-electric-400 font-mono text-[10px]">
              Profile: {{ profileId }}
            </span>
            <span v-if="checkResult?.is_crypt" class="px-2 py-0.5 rounded bg-purple-950 border border-purple-800 text-purple-300 font-mono text-[10px]">
              CRYPT REMOTE
            </span>
          </div>
          <p class="text-[11px] text-carbon-400 mt-1">
            Executes cryptographic checksum verification between source and target remotes.
          </p>
        </div>
      </div>

      <div class="p-3 bg-carbon-950/60 rounded-lg border border-carbon-800 space-y-2">
        <span class="text-carbon-300 font-semibold block text-[11px]">Audit Options:</span>
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
          <label class="flex items-center gap-2 p-2 rounded bg-carbon-900 border border-carbon-800 cursor-pointer hover:border-carbon-700">
            <input type="checkbox" v-model="download" class="rounded bg-carbon-950 border-carbon-700 text-electric-500" />
            <div>
              <span class="text-carbon-200 block text-[11px]">Byte-by-Byte (Download)</span>
              <span class="text-carbon-500 text-[10px]">Compute local checksum if remote lacks hash</span>
            </div>
          </label>
          <label class="flex items-center gap-2 p-2 rounded bg-carbon-900 border border-carbon-800 cursor-pointer hover:border-carbon-700">
            <input type="checkbox" v-model="oneWay" class="rounded bg-carbon-950 border-carbon-700 text-electric-500" />
            <div>
              <span class="text-carbon-200 block text-[11px]">One-Way Check</span>
              <span class="text-carbon-500 text-[10px]">Local to remote direction only</span>
            </div>
          </label>
        </div>
      </div>

      <div class="flex justify-end">
        <button
          type="button"
          @click="startVerification"
          :disabled="loading || polling"
          class="px-4 py-2 rounded-lg bg-electric-600 hover:bg-electric-500 disabled:opacity-50 text-white font-medium flex items-center gap-2 transition-colors cursor-pointer"
        >
          <i v-if="loading || polling" class="pi pi-spin pi-spinner text-xs"></i>
          <i v-else class="pi pi-shield text-xs"></i>
          <span>{{ polling ? 'Verification in Progress...' : 'Run Integrity Check' }}</span>
        </button>
      </div>

      <div v-if="checkResult" class="p-3 bg-carbon-950 rounded-lg border border-carbon-800 space-y-3 font-mono text-xs">
        <div class="flex items-center justify-between border-b border-carbon-850 pb-2">
          <div class="flex items-center gap-2">
            <span
              class="px-2 py-0.5 rounded text-[10px] font-bold uppercase"
              :class="{
                'bg-amber-950 text-amber-300 border border-amber-800': checkResult.status === 'running',
                'bg-emerald-950 text-emerald-300 border border-emerald-800': checkResult.status === 'completed' && checkResult.differences === 0,
                'bg-rose-950 text-rose-300 border border-rose-800': checkResult.status === 'completed' && checkResult.differences > 0,
                'bg-carbon-800 text-rose-400': checkResult.status === 'failed',
              }"
            >
              {{ checkResult.status === 'completed' && checkResult.differences === 0 ? 'PASSED (0 DIFFS)' : checkResult.status }}
            </span>
            <span class="text-carbon-500 text-[11px]">Job #{{ checkResult.job_id }}</span>
          </div>
          <span v-if="checkResult.duration_sec > 0" class="text-carbon-400 text-[11px]">
            {{ checkResult.duration_sec.toFixed(2) }}s
          </span>
        </div>

        <div class="grid grid-cols-4 gap-2 text-center text-[11px]">
          <div class="bg-carbon-900 p-2 rounded border border-carbon-850">
            <span class="text-carbon-500 block text-[10px]">CHECKS</span>
            <span class="text-carbon-200 font-bold">{{ checkResult.checks }}</span>
          </div>
          <div class="bg-carbon-900 p-2 rounded border border-carbon-850">
            <span class="text-carbon-500 block text-[10px]">DIFFS</span>
            <span :class="checkResult.differences > 0 ? 'text-rose-400 font-bold' : 'text-emerald-400 font-bold'">
              {{ checkResult.differences }}
            </span>
          </div>
          <div class="bg-carbon-900 p-2 rounded border border-carbon-850">
            <span class="text-carbon-500 block text-[10px]">SRC MISSING</span>
            <span class="text-carbon-300">{{ checkResult.missing_on_src }}</span>
          </div>
          <div class="bg-carbon-900 p-2 rounded border border-carbon-850">
            <span class="text-carbon-500 block text-[10px]">DST MISSING</span>
            <span class="text-carbon-300">{{ checkResult.missing_on_dst }}</span>
          </div>
        </div>

        <div v-if="checkResult.diff_files && checkResult.diff_files.length > 0" class="space-y-1">
          <span class="text-rose-400 text-[10px] uppercase font-bold block">Differences Detected:</span>
          <div class="max-h-[140px] overflow-y-auto bg-carbon-900 p-2 rounded border border-rose-900/60 space-y-1">
            <div v-for="file in checkResult.diff_files" :key="file" class="text-rose-300 text-[11px] truncate" :title="file">
              • {{ file }}
            </div>
          </div>
        </div>
      </div>
    </div>
  </Dialog>
</template>
