<script setup>
import { computed, ref } from 'vue'
import BackupTab from './BackupTab.vue'

const tabs = [
  { id: 'backup', title: 'Резервное копирование', component: BackupTab }
]
const active = ref('backup')
const activeTab = computed(() => tabs.find((tab) => tab.id === active.value) || tabs[0])
</script>

<template>
  <h2>Служебные действия</h2>
  <div class="admin-actions admin-actions-bar" role="tablist" aria-label="Разделы служебных действий">
    <button
      v-for="tab in tabs"
      :key="tab.id"
      type="button"
      role="tab"
      class="maintenance-tab"
      :class="active === tab.id ? '' : 'secondary'"
      :aria-selected="active === tab.id"
      @click="active = tab.id"
    >
      {{ tab.title }}
    </button>
  </div>
  <component :is="activeTab.component" />
</template>
