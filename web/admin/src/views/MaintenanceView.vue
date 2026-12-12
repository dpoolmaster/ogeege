<script setup>
import { computed, ref } from 'vue'
import BackupTab from './BackupTab.vue'

const tabs = [
  {
    id: 'backup',
    title: 'Резервное копирование БД',
    component: BackupTab,
    props: {
      kind: 'database',
      basePath: '/admin/maintenance/backup',
      title: 'Резервное копирование базы данных',
      showFormat: true,
      startLabel: 'Создать копию БД сейчас',
      emptyText: 'Запусков базы данных ещё нет. Создайте первую копию вручную или дождитесь расписания.'
    }
  },
  {
    id: 'files',
    title: 'Файлы S3',
    component: BackupTab,
    props: {
      kind: 'files',
      basePath: '/admin/maintenance/files',
      title: 'Резервное копирование файлов',
      showFormat: false,
      startLabel: 'Создать копию файлов сейчас',
      emptyText: 'Снимков файлового хранилища ещё нет. Создайте первый архив вручную или дождитесь расписания.'
    }
  }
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
  <component :is="activeTab.component" :key="activeTab.id" v-bind="activeTab.props" />
</template>
