<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { api } from '../../api/client'
import type { Profile } from '../../types/models'

export interface OnboardingPreflight {
  profile_id: string
  local_path: string
  local_exists: boolean
  local_canary: boolean
  local_error?: string
  remote: string
  remote_path: string
  remote_exists: boolean
  remote_canary: boolean
  remote_error?: string
}

const props = defineProps<{
  profile: Partial<Profile>
}>()

const emit = defineEmits<{
  (e: 'done'): void
  (e: 'back'): void
}>()

const loading = ref(false)
const busy = ref<'mkdir' | 'seed' | 'preview' | null>(null)
const error = ref<string | null>(null)
const preflight = ref<OnboardingPreflight | null>(null)
const previewScheduled = ref(false)

const dirsReady = computed(() => Boolean(preflight.value?.local_exists && preflight.value?.remote_exists))
const canariesReady = computed(() => Boolean(preflight.value?.local_canary && preflight.value?.remote_canary))

async function fetchPreflight() {
  if (!props.profile.id) return
  loading.value = true
  error.value = null
  try {
    preflight.value = await api.get<OnboardingPreflight>(
      `/api/profiles/${encodeURIComponent(props.profile.id)}/onboarding/preflight`
    )
  } catch (err: any) {
    error.value = err?.message || 'Failed to inspect profile endpoints.'
  } finally {
    loading.value = false
  }
}

async function createMissingDirs(side: 'local' | 'remote' | 'both') {
  if (!props.profile.id) return
  busy.value = 'mkdir'
  error.value = null
  try {
    preflight.value = await api.post<OnboardingPreflight>(
      `/api/profiles/${encodeURIComponent(props.profile.id)}/onboarding/mkdir`,
      { side }
    )
  } catch (err: any) {
    error.value = err?.message || 'Failed to create missing directory.'
  } finally {
    busy.value = null
  }
}

async function seedCanaries() {
  if (!props.profile.id) return
  busy.value = 'seed'
  error.value = null
  try {
    preflight.value = await api.post<OnboardingPreflight>(
      `/api/profiles/${encodeURIComponent(props.profile.id)}/onboarding/seed-canaries`
    )
  } catch (err: any) {
    error.value = err?.message || 'Failed to seed RCLONE_TEST canaries.'
  } finally {
    busy.value = null
  }
}

async function runResyncPreview() {
  if (!props.profile.id) return
  busy.value = 'preview'
  error.value = null
  try {
    await api.post(`/api/profiles/${encodeURIComponent(props.profile.id)}/resync/preview`)
    previewScheduled.value = true
  } catch (err: any) {
    error.value = err?.message || 'Failed to schedule baseline dry-run preview.'
  } finally {
    busy.value = null
  }
}

onMounted(fetchPreflight)
watch(() => props.profile.id, () => {
  previewScheduled.value = false
  fetchPreflight()
})
</script>


<template>
  <div class="space-y-4" data-testid="profile-onboarding-stepper">
    <div class="flex items-center justify-between gap-2">
      <div>
        <h3 class="text-sm font-bold text-white flex items-center gap-2">
          <i class="pi pi-compass text-electric-blue"></i>
          <span>Profile Setup: {{ profile.name || profile.id }}</span>
        </h3>
        <p class="text-[11px] text-slate-400">
          Complete pre-flight checks, seed safety canaries, and queue a dry-run baseline preview.
        </p>
      </div>
      <button
        type="button"
        @click="fetchPreflight"
        :disabled="loading || busy !== null"
        class="px-2.5 py-1 rounded-lg text-xs font-mono bg-carbon-elevated hover:bg-slate-800 text-slate-300 border border-carbon-border cursor-pointer disabled:opacity-50"
      >
        <i class="pi pi-refresh mr-1 text-[10px]" :class="{ 'pi-spin': loading }"></i>Re-check
      </button>
    </div>

    <div v-if="error" class="p-2.5 bg-rose-500/10 border border-rose-500/20 rounded-xl text-xs text-rose-300 font-mono">
      {{ error }}
    </div>

    <!-- Step 1: Endpoint & Directory Pre-Flight -->
    <div class="p-3.5 rounded-xl border bg-carbon-elevated/40 space-y-2.5" :class="dirsReady ? 'border-emerald-500/30' : 'border-carbon-border'">
      <div class="flex items-center justify-between">
        <div class="text-xs font-bold text-white flex items-center gap-2">
          <span class="w-5 h-5 rounded-full text-[10px] flex items-center justify-center font-mono"
                :class="dirsReady ? 'bg-emerald-500/20 text-emerald-400' : 'bg-electric-blue/20 text-electric-blue'">1</span>
          <span>Endpoint &amp; Directory Pre-Flight</span>
        </div>
        <span class="text-[10px] font-mono px-2 py-0.5 rounded-full"
              :class="dirsReady ? 'bg-emerald-500/10 text-emerald-400' : 'bg-amber-500/10 text-amber-300'">
          {{ dirsReady ? 'Ready' : 'Action Needed' }}
        </span>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 text-xs font-mono">
        <div class="p-2.5 rounded-lg bg-carbon-surface border border-carbon-border flex items-center justify-between gap-2">
          <div class="min-w-0">
            <div class="text-[10px] text-slate-500 uppercase">Local</div>
            <div class="truncate text-slate-200">{{ preflight?.local_path || profile.local_path }}</div>
          </div>
          <span :class="preflight?.local_exists ? 'text-emerald-400' : 'text-amber-400'">
            {{ preflight?.local_exists ? 'Exists' : 'Missing' }}
          </span>
        </div>
        <div class="p-2.5 rounded-lg bg-carbon-surface border border-carbon-border flex items-center justify-between gap-2">
          <div class="min-w-0">
            <div class="text-[10px] text-slate-500 uppercase">Remote</div>
            <div class="truncate text-slate-200">{{ profile.remote }}{{ profile.remote_path ? ':' + profile.remote_path : '' }}</div>
          </div>
          <span :class="preflight?.remote_exists ? 'text-emerald-400' : 'text-amber-400'">
            {{ preflight?.remote_exists ? 'Exists' : 'Missing' }}
          </span>
        </div>
      </div>

      <div v-if="preflight && !dirsReady" class="flex justify-end">
        <button
          type="button"
          data-testid="onboarding-mkdir-btn"
          @click="createMissingDirs(!preflight.local_exists && !preflight.remote_exists ? 'both' : (!preflight.local_exists ? 'local' : 'remote'))"
          :disabled="busy !== null"
          class="px-3 py-1.5 bg-electric-blue hover:bg-blue-600 text-white rounded-lg text-xs font-semibold cursor-pointer disabled:opacity-50"
        >
          {{ busy === 'mkdir' ? 'Creating...' : 'Create Missing Directory' }}
        </button>
      </div>
    </div>
    <!-- Step 2: Automated Canary Seeding -->
    <div class="p-3.5 rounded-xl border bg-carbon-elevated/40 space-y-2.5" :class="canariesReady ? 'border-emerald-500/30' : 'border-carbon-border'">
      <div class="flex items-center justify-between">
        <div class="text-xs font-bold text-white flex items-center gap-2">
          <span class="w-5 h-5 rounded-full text-[10px] flex items-center justify-center font-mono"
                :class="canariesReady ? 'bg-emerald-500/20 text-emerald-400' : 'bg-electric-blue/20 text-electric-blue'">2</span>
          <span>Automated Safety Canary Seeding (<code>RCLONE_TEST</code>)</span>
        </div>
        <span class="text-[10px] font-mono px-2 py-0.5 rounded-full"
              :class="canariesReady ? 'bg-emerald-500/10 text-emerald-400' : 'bg-amber-500/10 text-amber-300'">
          {{ canariesReady ? 'Seeded' : 'Missing' }}
        </span>
      </div>

      <div class="flex items-center justify-between gap-2 text-xs font-mono text-slate-300">
        <span>Local: <strong :class="preflight?.local_canary ? 'text-emerald-400' : 'text-amber-400'">{{ preflight?.local_canary ? 'Present' : 'Missing' }}</strong></span>
        <span>Remote: <strong :class="preflight?.remote_canary ? 'text-emerald-400' : 'text-amber-400'">{{ preflight?.remote_canary ? 'Present' : 'Missing' }}</strong></span>
        <button
          v-if="!canariesReady"
          type="button"
          data-testid="onboarding-seed-btn"
          @click="seedCanaries"
          :disabled="!dirsReady || busy !== null"
          class="px-3 py-1.5 bg-amber-600 hover:bg-amber-500 text-white rounded-lg text-xs font-semibold cursor-pointer disabled:opacity-50"
        >
          {{ busy === 'seed' ? 'Seeding...' : 'Auto-Seed Safety Canaries' }}
        </button>
      </div>
    </div>

    <!-- Step 3: Dry-Run Baseline Preview -->
    <div class="p-3.5 rounded-xl border bg-carbon-elevated/40 space-y-2.5" :class="previewScheduled ? 'border-emerald-500/30' : 'border-carbon-border'">
      <div class="flex items-center justify-between">
        <div class="text-xs font-bold text-white flex items-center gap-2">
          <span class="w-5 h-5 rounded-full text-[10px] flex items-center justify-center font-mono"
                :class="previewScheduled ? 'bg-emerald-500/20 text-emerald-400' : 'bg-electric-blue/20 text-electric-blue'">3</span>
          <span>Dry-Run Baseline Preview &amp; Approval</span>
        </div>
        <span v-if="previewScheduled" class="text-[10px] font-mono px-2 py-0.5 rounded-full bg-emerald-500/10 text-emerald-400">
          Queued
        </span>
      </div>
      <p class="text-[11px] text-slate-400">
        {{ previewScheduled
          ? 'Baseline dry-run preview scheduled. Review and approve the plan in the Conflict & Baseline Review modal once the run finishes.'
          : 'Run a non-destructive baseline dry-run preview before enabling regular syncs.' }}
      </p>
      <div class="flex items-center justify-end gap-2">
        <button
          type="button"
          data-testid="onboarding-preview-btn"
          @click="runResyncPreview"
          :disabled="!dirsReady || !canariesReady || busy !== null || previewScheduled"
          class="px-3 py-1.5 bg-emerald-600 hover:bg-emerald-500 text-white rounded-lg text-xs font-semibold cursor-pointer disabled:opacity-50"
        >
          {{ busy === 'preview' ? 'Scheduling...' : (previewScheduled ? 'Preview Scheduled' : 'Run Baseline Dry-Run Preview') }}
        </button>
      </div>
    </div>

    <div class="flex items-center justify-between pt-2 border-t border-carbon-border">
      <button type="button" @click="emit('back')" class="px-3 py-1.5 text-xs font-semibold text-slate-400 hover:text-white cursor-pointer">
        Back to Profiles
      </button>
      <button type="button" @click="emit('done')" class="px-4 py-1.5 bg-electric-blue hover:bg-blue-600 text-white rounded-lg text-xs font-semibold cursor-pointer">
        Done
      </button>
    </div>
  </div>
</template>
