<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { useProfilesStore } from '../../stores/profiles'
import { useReviewStore } from '../../stores/review'
import type { FilterSimulationResponse } from '../../types/models'
import { formatBytes } from '../../composables/useFormatters'
import { splitExcludePatterns } from '../../utils/globUtils'
import {
  FILTER_PRESETS,
  type FilterPreset,
  mergeExcludePatterns,
  removeExcludePatterns,
  hasAllPatterns,
  hasExcludeChanges,
} from '../../data/filter-presets'

const props = defineProps<{
  profileId: string
  initialExcludes?: string[]
  baselineExcludes?: string[]
  hasSyncBaseline?: boolean
}>()

const emit = defineEmits<{
  (e: 'apply-excludes', patterns: string[]): void
}>()

const profilesStore = useProfilesStore()
const reviewStore = useReviewStore()
const filterRulesInput = ref('+ *.png\n+ *.jpg\n- *.tmp\n- *.bak')
const excludeInput = ref((props.initialExcludes || []).join('\n'))
const subpath = ref('')
const remoteSide = ref(false)
const loading = ref(false)
const requestingPreview = ref(false)
const error = ref<string | null>(null)
const result = ref<FilterSimulationResponse | null>(null)
let simSeq = 0

watch(
  () => props.profileId,
  () => {
    simSeq++
    loading.value = false
    error.value = null
    result.value = null
    excludeInput.value = (props.initialExcludes || []).join('\n')
  }
)

watch(
  () => props.initialExcludes,
  (next) => {
    excludeInput.value = (next || []).join('\n')
  },
  { deep: true }
)

const currentExcludePatterns = computed(() => splitExcludePatterns(excludeInput.value))

const hasResyncWarning = computed(() => {
  if (!props.hasSyncBaseline) return false
  return hasExcludeChanges(props.baselineExcludes ?? [], currentExcludePatterns.value)
})

const canApplyExcludes = computed(() =>
  hasExcludeChanges(props.initialExcludes ?? [], currentExcludePatterns.value)
)

function isPresetActive(preset: FilterPreset): boolean {
  return hasAllPatterns(currentExcludePatterns.value, preset.patterns)
}

async function togglePreset(preset: FilterPreset) {
  const next = isPresetActive(preset)
    ? removeExcludePatterns(currentExcludePatterns.value, preset.patterns)
    : mergeExcludePatterns(currentExcludePatterns.value, preset.patterns)
  excludeInput.value = next.join('\n')
  await runSimulation()
}

function applyExcludesToProfile() {
  emit('apply-excludes', currentExcludePatterns.value)
}

async function openResyncPreview() {
  if (requestingPreview.value) return
  requestingPreview.value = true
  error.value = null
  try {
    await profilesStore.triggerResyncPreview(props.profileId)
    reviewStore.openModal(props.profileId, 'resync')
  } catch (err: any) {
    error.value = err?.message || 'Failed to enqueue --resync dry-run preview'
  } finally {
    requestingPreview.value = false
  }
}

async function runSimulation() {
  const seq = ++simSeq
  loading.value = true
  error.value = null
  const filterRules = filterRulesInput.value.split('\n').map((s) => s.trim()).filter(Boolean)
  const excludePatterns = splitExcludePatterns(excludeInput.value)
  try {
    const resp = await profilesStore.simulateFilters({
      profile_id: props.profileId,
      sub_path: subpath.value.trim(),
      remote_side: remoteSide.value,
      filter_rules: filterRules,
      exclude_patterns: excludePatterns,
    })
    if (seq !== simSeq) return
    result.value = resp
  } catch (err: any) {
    if (seq !== simSeq) return
    error.value = err.message || 'Simulation failed'
  } finally {
    if (seq === simSeq) {
      loading.value = false
    }
  }
}
</script>

<template>
  <div class="p-3 bg-carbon-900 border border-carbon-700 rounded-xl space-y-2.5 text-xs font-sans">
    <div class="flex items-center justify-between border-b border-carbon-800 pb-2">
      <div class="flex items-center gap-2">
        <i class="pi pi-filter text-electric-400 text-xs"></i>
        <span class="font-bold text-carbon-100 text-xs">Filter Rule Simulator</span>
        <span class="px-1.5 py-0.2 rounded bg-carbon-800 text-carbon-400 font-mono text-[10px]">{{ profileId }}</span>
      </div>
      <label class="flex items-center gap-1 text-[11px] text-carbon-400 cursor-pointer">
        <input type="checkbox" v-model="remoteSide" class="rounded bg-carbon-950 border-carbon-700 text-electric-500" />
        <span>Remote</span>
      </label>
    </div>

    <!-- Filter Preset Templates -->
    <div class="space-y-1.5">
      <div class="flex items-center justify-between gap-2">
        <span class="text-[10px] font-semibold uppercase tracking-wide text-carbon-400">Presets</span>
        <button
          v-if="canApplyExcludes"
          type="button"
          data-testid="apply-excludes-btn"
          @click="applyExcludesToProfile"
          class="text-[10px] text-electric-400 hover:underline cursor-pointer flex items-center gap-1"
        >
          <i class="pi pi-check text-[9px]"></i>
          <span>Apply excludes to profile</span>
        </button>
      </div>
      <div class="flex flex-wrap gap-1.5">
        <button
          v-for="preset in FILTER_PRESETS"
          :key="preset.id"
          type="button"
          :disabled="loading"
          :data-testid="`preset-chip-${preset.id}`"
          :title="preset.description"
          @click="togglePreset(preset)"
          class="px-2 py-1 rounded-md border text-[11px] font-medium transition-colors flex items-center gap-1 cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
          :class="isPresetActive(preset)
            ? 'bg-electric-500/20 border-electric-400 text-electric-200'
            : 'bg-carbon-950 border-carbon-700 text-carbon-300 hover:border-carbon-500'"
        >
          <i :class="isPresetActive(preset) ? 'pi pi-check text-[9px]' : 'pi pi-plus text-[9px]'"></i>
          <span>{{ preset.label }}</span>
        </button>
      </div>
    </div>

    <!-- --resync Invalidation Warning -->
    <div
      v-if="hasResyncWarning"
      data-testid="simulator-resync-warning"
      class="p-2.5 rounded-lg bg-amber-500/10 border border-amber-500/30 text-amber-300 space-y-1"
    >
      <div class="flex items-center gap-1.5 font-bold text-amber-200 text-[11px]">
        <i class="pi pi-exclamation-triangle text-amber-400 text-xs"></i>
        <span>Filter changes require --resync on the next run</span>
      </div>
      <p class="text-[11px] leading-relaxed text-amber-300/90">
        This profile has existing sync history. Save configuration first, then run <strong>--resync</strong> preview so the dry-run reflects the new exclude rules.
        <button
          type="button"
          data-testid="simulator-resync-preview-btn"
          :disabled="requestingPreview"
          @click="openResyncPreview"
          class="underline font-semibold text-amber-200 hover:text-white cursor-pointer ml-1 disabled:opacity-50 disabled:cursor-not-allowed"
        >
          {{ requestingPreview ? 'Starting preview...' : 'Open --resync preview' }}
        </button>
      </p>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
      <div>
        <label class="block text-[10px] font-semibold text-carbon-400 mb-0.5">Filter Rules (+/-)</label>
        <textarea v-model="filterRulesInput" rows="3" placeholder="+ *.png&#10;- *.tmp" class="w-full bg-carbon-950 border border-carbon-800 rounded p-1.5 font-mono text-xs text-carbon-200 focus:outline-none focus:border-electric-500"></textarea>
      </div>
      <div>
        <label class="block text-[10px] font-semibold text-carbon-400 mb-0.5">Exclude Patterns</label>
        <textarea v-model="excludeInput" data-testid="simulator-exclude-input" rows="3" placeholder="node_modules/&#10;*.bak" class="w-full bg-carbon-950 border border-carbon-800 rounded p-1.5 font-mono text-xs text-carbon-200 focus:outline-none focus:border-electric-500"></textarea>
      </div>
    </div>

    <div class="flex items-center justify-between gap-2">
      <input v-model="subpath" type="text" placeholder="Subpath scope (optional)" class="flex-1 bg-carbon-950 border border-carbon-800 rounded px-2 py-1 text-xs text-carbon-200 font-mono focus:outline-none focus:border-electric-500" />
      <button type="button" @click="runSimulation" :disabled="loading" class="px-3 py-1 rounded bg-electric-600 hover:bg-electric-500 text-white font-medium transition-colors flex items-center gap-1 cursor-pointer disabled:opacity-50">
        <i v-if="loading" class="pi pi-spin pi-spinner text-xs"></i>
        <i v-else class="pi pi-play text-xs"></i>
        <span>{{ loading ? 'Testing...' : 'Test Rules' }}</span>
      </button>
    </div>

    <div v-if="error" class="p-2 rounded bg-rose-950/80 border border-rose-600/60 text-rose-300 text-[11px]">{{ error }}</div>

    <div v-if="result" class="space-y-2 pt-2 border-t border-carbon-800">
      <div class="flex items-center justify-between bg-carbon-950 p-2 rounded border border-carbon-800 text-[11px] font-mono">
        <span :class="result.valid ? 'text-emerald-400' : 'text-rose-400'">{{ result.valid ? 'VALID RULES' : 'ERRORS' }}</span>
        <div class="flex items-center gap-2">
          <span class="text-emerald-300">{{ result.included_count }} Inc</span>
          <span class="text-rose-300">{{ result.excluded_count }} Exc</span>
          <span class="text-carbon-400">{{ result.skipped_count }} Skip</span>
        </div>
      </div>

      <div class="max-h-[160px] overflow-y-auto rounded border border-carbon-800">
        <table class="w-full text-left font-mono text-[11px]">
          <thead class="bg-carbon-950 text-carbon-400 text-[10px] sticky top-0">
            <tr>
              <th class="py-1 px-2">Status</th>
              <th class="py-1 px-2">Path</th>
              <th class="py-1 px-2 text-right">Size</th>
              <th class="py-1 px-2">Rule</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-carbon-850 bg-carbon-900/60">
            <tr v-for="item in result.items" :key="item.path" class="hover:bg-carbon-850/60">
              <td class="py-1 px-2 whitespace-nowrap">
                <span class="px-1 rounded text-[9px] font-bold" :class="item.status === 'INCLUDED' ? 'bg-emerald-950 text-emerald-300 border border-emerald-800' : item.status === 'EXCLUDED' ? 'bg-rose-950 text-rose-300 border border-rose-800' : 'bg-carbon-800 text-carbon-400 border border-carbon-700'">{{ item.status }}</span>
              </td>
              <td class="py-1 px-2 truncate max-w-[200px]" :title="item.path">
                <span :class="item.status === 'EXCLUDED' ? 'line-through text-carbon-500' : 'text-carbon-200'">{{ item.path }}</span>
              </td>
              <td class="py-1 px-2 text-right text-carbon-400 whitespace-nowrap">{{ item.is_dir ? '-' : formatBytes(item.size || 0) }}</td>
              <td class="py-1 px-2 text-carbon-400 truncate max-w-[120px]" :title="item.matched_rule">{{ item.matched_rule || 'default' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
