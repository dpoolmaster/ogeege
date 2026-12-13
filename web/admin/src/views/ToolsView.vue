<script setup>
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import DrawingsTab from './DrawingsTab.vue'

const route = useRoute()
const router = useRouter()

// Вкладки заданы данными: активная вкладка берётся из адреса, поэтому
// обновление страницы открывает ту же вкладку, а не первый экран админки.
const tabs = [
  { id: 'drawings', title: 'Рисунки', component: DrawingsTab }
]

const active = computed(() => route.meta?.tab || tabs[0].id)
const activeTab = computed(() => tabs.find((tab) => tab.id === active.value) || tabs[0])

function select(tab) {
  if (tab.id === active.value) {
    return
  }
  router.push('/tools/' + tab.id)
}
</script>

<template>
  <h2>Инструменты</h2>
  <div class="admin-actions admin-actions-bar" role="tablist" aria-label="Инструменты">
    <button
      v-for="tab in tabs"
      :key="tab.id"
      type="button"
      role="tab"
      class="maintenance-tab"
      :class="active === tab.id ? '' : 'secondary'"
      :aria-selected="active === tab.id"
      @click="select(tab)"
    >
      {{ tab.title }}
    </button>
  </div>
  <component :is="activeTab.component" :key="activeTab.id" />
</template>
