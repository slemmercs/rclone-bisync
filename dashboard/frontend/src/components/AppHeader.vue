<script setup lang="ts">
import HeaderBrandStatus from './header/HeaderBrandStatus.vue'
import HeaderNavigation from './header/HeaderNavigation.vue'
import HeaderProfileControl from './header/HeaderProfileControl.vue'
import HeaderActionToolbar from './header/HeaderActionToolbar.vue'

defineProps<{
  activeTab: string
}>()

defineEmits<{
  (e: 'update:activeTab', tab: string): void
  (e: 'openReview'): void
  (e: 'openProfiles'): void
  (e: 'openRemoteWizard'): void
}>()
</script>

<template>
  <header class="bg-carbon-900 border-b border-carbon-700 px-6 py-2.5 flex flex-col gap-2 sticky top-0 z-50 shadow-md">
    <!-- Tier 1: Brand & Control Plane Identity + Navigation Tabs -->
    <div class="flex items-center justify-between gap-4 flex-wrap">
      <HeaderBrandStatus />

      <HeaderNavigation
        :active-tab="activeTab"
        @update:active-tab="$emit('update:activeTab', $event)"
      />
    </div>

    <!-- Tier 2: Profile Selector, FSM Badge + Action Toolbar -->
    <div class="border-t border-carbon-800/80 pt-2 flex items-center justify-between gap-3 flex-wrap">
      <HeaderProfileControl
        @open-profiles="$emit('openProfiles')"
        @open-review="$emit('openReview')"
      />

      <HeaderActionToolbar
        :active-tab="activeTab"
        @open-review="$emit('openReview')"
        @open-profiles="$emit('openProfiles')"
        @open-remote-wizard="$emit('openRemoteWizard')"
      />
    </div>
  </header>
</template>

