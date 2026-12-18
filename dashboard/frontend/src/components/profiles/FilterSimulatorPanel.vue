<script setup lang="ts">
import { ref } from 'vue'
import { useProfilesStore } from '../../stores/profiles'
import type { FilterSimulationResponse } from '../../types/models'
import { formatBytes } from '../../composables/useFormatters'
import { splitExcludePatterns } from '../../utils/globUtils'

const props = defineProps<{
  profileId: string
  initialExcludes?: string[]
}>()

const profilesStore = useProfilesStore()
const filterRulesInput = ref('+ *.png\n+ *.jpg\n- *.tmp\n- *.bak')
const excludeInput = ref((props.initialExcludes || []).join('\n'))
const subpath = ref('')
const remoteSide = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const result = ref<FilterSimulationResponse | null>(null)

async function runSimulation() {
  loading.value = true
  error.value = null
  const filterRules = filterRulesInput.value.split('\n').map((s) => s.trim()).filter(Boolean)
  const excludePatterns = splitExcludePatterns(excludeInput.value)
  try {
    result.value = await profilesStore.simulateFilters({
      profile_id: props.profileId,
      sub_path: subpath.value.trim(),
      remote_side: remoteSide.value,
      filter_rules: filterRules,
      exclude_patterns: excludePatterns,
    })
  } catch (err: any) {
    error.value = err.message || 'Simulation failed'
  } finally {
    loading.value = false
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

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
      <div>
        <label class="block text-[10px] font-semibold text-carbon-400 mb-0.5">Filter Rules (+/-)</label>
        <textarea v-model="filterRulesInput" rows="3" placeholder="+ *.png&#10;- *.tmp" class="w-full bg-carbon-950 border border-carbon-800 rounded p-1.5 font-mono text-xs text-carbon-200 focus:outline-none focus:border-electric-500"></textarea>
      </div>
      <div>
        <label class="block text-[10px] font-semibold text-carbon-400 mb-0.5">Exclude Patterns</label>
        <textarea v-model="excludeInput" rows="3" placeholder="node_modules/&#10;*.bak" class="w-full bg-carbon-950 border border-carbon-800 rounded p-1.5 font-mono text-xs text-carbon-200 focus:outline-none focus:border-electric-500"></textarea>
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
