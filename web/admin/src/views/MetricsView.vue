<script setup>
import { onMounted, reactive, ref } from 'vue'
import { api } from '../api'

const metrics = ref(null)
const loading = ref(true)
const error = ref('')
const range = reactive({ from: isoDate(daysAgo(29)), to: isoDate(new Date()) })

function daysAgo(days) {
  const date = new Date()
  date.setDate(date.getDate() - days)
  return date
}

function isoDate(date) {
  return date.toISOString().slice(0, 10)
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const data = await api(`/admin/metrics?from=${range.from}&to=${range.to}`)
    metrics.value = data.metrics
  } catch (err) {
    error.value = err.message || 'Не удалось загрузить метрики'
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <section>
    <h2>Метрики платформы</h2>
    <form class="admin-filters" @submit.prevent="load">
      <label>
        С
        <input v-model="range.from" type="date" required />
      </label>
      <label>
        По
        <input v-model="range.to" type="date" required />
      </label>
      <button type="submit" :aria-busy="loading">Показать</button>
    </form>

    <p v-if="error" class="admin-error">{{ error }}</p>
    <p v-else-if="loading" aria-busy="true">Загрузка...</p>
    <div v-else-if="metrics" class="admin-card-grid">
      <article class="admin-card">
        <h3>Пользователи</h3>
        <p class="admin-metric">{{ metrics.users }}</p>
        <p>Всего учётных записей.</p>
      </article>
      <article class="admin-card">
        <h3>Учебные сессии</h3>
        <p class="admin-metric">{{ metrics.sessions }}</p>
        <p>За период {{ metrics.from }} — {{ metrics.to }}.</p>
      </article>
      <article class="admin-card">
        <h3>Очередь проверки</h3>
        <p class="admin-metric">{{ metrics.pending_review }}</p>
        <p>Работ ожидают ручной проверки.</p>
      </article>
      <article class="admin-card">
        <h3>Стоимость AI</h3>
        <p class="admin-metric">{{ Number(metrics.ai_cost).toFixed(2) }}</p>
        <p>За выбранный период. При отключённом AI равно нулю.</p>
      </article>
    </div>
  </section>
</template>
