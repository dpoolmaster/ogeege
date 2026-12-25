<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import MarkdownView from '../components/MarkdownView.vue'

const route = useRoute()
const router = useRouter()

const pageSize = 100
const items = ref([])
const total = ref(0)
const usage = ref([])
const loading = ref(true)
const error = ref('')
const selected = ref(null)
const dialog = ref(null)
const filters = reactive({ kind: '', status: '', from: '', to: '' })

const page = computed(() => normalizePage(route.query.page))
const totalPages = computed(() => Math.max(1, Math.ceil(total.value / pageSize)))
const pageItems = computed(() => {
  const last = totalPages.value
  const current = Math.min(Math.max(1, page.value), last)
  const wanted = new Set([1, last, current - 1, current, current + 1])
  const pages = [...wanted].filter((item) => item >= 1 && item <= last).sort((a, b) => a - b)
  const result = []
  let previous = 0
  for (const item of pages) {
    if (previous && item - previous > 1) result.push('…')
    result.push(item)
    previous = item
  }
  return result
})

const kindLabels = {
  suggest_short_answer: 'Предложение ответа (импорт)',
  check_extended_answer: 'Проверка части 2',
  explain_error: 'Объяснение ошибки',
  session_summary: 'Разбор сессии',
  plan_comment: 'Комментарий к плану',
  forecast_comment: 'Комментарий к прогнозу',
  generate_theory: 'Генерация теории',
  generate_subtopics: 'Генерация подтем',
  generate_illustration: 'Генерация рисунка MetaPost'
}

const statusLabels = { success: 'Успех', error: 'Ошибка' }

function normalizePage(value) {
  const parsed = Number.parseInt(value, 10)
  return Number.isFinite(parsed) && parsed >= 1 ? parsed : 1
}

const totals = computed(() => {
  const sum = { requests: 0, tokens_in: 0, tokens_out: 0, cost: 0, errors: 0 }
  for (const day of usage.value) {
    sum.requests += day.requests || 0
    sum.tokens_in += day.tokens_in || 0
    sum.tokens_out += day.tokens_out || 0
    sum.cost += Number(day.cost) || 0
    sum.errors += day.errors || 0
  }
  return sum
})

function kindLabel(kind) {
  return kindLabels[kind] || kind || '—'
}

function statusLabel(status) {
  return statusLabels[status] || status || '—'
}

function formatDate(value) {
  return value ? new Date(value).toLocaleString('ru-RU') : '—'
}

function formatCost(value) {
  const number = Number(value)
  return Number.isFinite(number) ? number.toFixed(6) : '0'
}

function formatPayload(payload) {
  if (!payload) {
    return ''
  }
  try {
    return JSON.stringify(payload, null, 2)
  } catch (err) {
    return String(payload)
  }
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const params = new URLSearchParams({ page: String(page.value) })
    if (filters.kind) params.set('kind', filters.kind)
    if (filters.status) params.set('status', filters.status)
    if (filters.from) params.set('from', new Date(filters.from).toISOString())
    if (filters.to) params.set('to', new Date(filters.to).toISOString())

    const usageParams = new URLSearchParams()
    if (filters.from) usageParams.set('from', new Date(filters.from).toISOString())
    if (filters.to) usageParams.set('to', new Date(filters.to).toISOString())

    const [requestsData, usageData] = await Promise.all([
      api('/admin/ai/requests?' + params.toString()),
      api('/admin/ai/usage?' + usageParams.toString())
    ])
    items.value = requestsData.items || []
    total.value = requestsData.total || 0
    usage.value = usageData.items || []
  } catch (err) {
    error.value = err.message
  } finally {
    loading.value = false
  }
}

function queryForPage(value) {
  return { query: { page: String(value) } }
}

function applyFilters() {
  if (page.value !== 1) {
    router.push(queryForPage(1))
    return
  }
  load()
}

function open(request) {
  selected.value = request
  dialog.value?.showModal()
}

function closeDialog() {
  dialog.value?.close()
}

function onDialogClose() {
  selected.value = null
}

watch(
  () => route.query.page,
  () => {
    load()
  }
)

onMounted(load)
</script>

<template>
  <h2>Журнал AI</h2>
  <p v-if="error" class="admin-error" role="alert">{{ error }}</p>

  <form class="admin-form" @submit.prevent="applyFilters">
    <label>
      Вид запроса
      <select v-model="filters.kind">
        <option value="">Все</option>
        <option v-for="(label, value) in kindLabels" :key="value" :value="value">{{ label }}</option>
      </select>
    </label>
    <label>
      Статус
      <select v-model="filters.status">
        <option value="">Все</option>
        <option v-for="(label, value) in statusLabels" :key="value" :value="value">{{ label }}</option>
      </select>
    </label>
    <label>
      С даты
      <input v-model="filters.from" type="datetime-local" />
    </label>
    <label>
      По дату
      <input v-model="filters.to" type="datetime-local" />
    </label>
    <button type="submit">Применить</button>
  </form>

  <section class="admin-panel">
    <h3>Сводка за период</h3>
    <p class="review-work__meta">
      Запросов: {{ totals.requests }} · ошибок: {{ totals.errors }} ·
      токенов: {{ totals.tokens_in }} / {{ totals.tokens_out }} · стоимость: {{ formatCost(totals.cost) }}
    </p>
    <p v-if="usage.length === 0">Статистики за выбранный период нет.</p>
    <table v-else>
      <thead><tr><th>День</th><th>Запросов</th><th>Токены вход</th><th>Токены выход</th><th>Стоимость</th><th>Ошибок</th></tr></thead>
      <tbody>
        <tr v-for="day in usage" :key="day.day">
          <td>{{ day.day }}</td>
          <td>{{ day.requests }}</td>
          <td>{{ day.tokens_in }}</td>
          <td>{{ day.tokens_out }}</td>
          <td>{{ formatCost(day.cost) }}</td>
          <td>{{ day.errors }}</td>
        </tr>
      </tbody>
    </table>
  </section>

  <p v-if="loading" aria-busy="true">Загрузка...</p>
  <p v-else-if="items.length === 0">
    <template v-if="total > 0">На этой странице записей нет. Всего записей: {{ total }}. Вернитесь на первую страницу.</template>
    <template v-else>Записей журнала нет. Обращения к AI появятся здесь после вызовов.</template>
  </p>
  <table v-else>
    <thead><tr><th>Время</th><th>Вид</th><th>Статус</th><th>Модель</th><th>Токены</th><th>Стоимость</th><th>Задержка</th><th></th></tr></thead>
    <tbody>
      <tr v-for="request in items" :key="request.id">
        <td>{{ formatDate(request.created_at) }}</td>
        <td>{{ kindLabel(request.kind) }}</td>
        <td>
          {{ statusLabel(request.status) }}
          <span v-if="request.error_text" class="admin-badge admin-badge--warn" :title="request.error_text">ошибка</span>
        </td>
        <td>{{ request.model || '—' }}</td>
        <td>{{ request.tokens_in }} / {{ request.tokens_out }}</td>
        <td>{{ formatCost(request.cost) }}</td>
        <td>{{ request.latency_ms }} мс</td>
        <td class="admin-actions"><button @click="open(request)">Открыть</button></td>
      </tr>
    </tbody>
  </table>

  <div class="admin-pagination-bar">
    <span class="admin-pagination__total">Всего: {{ total }} · страница {{ page }} из {{ totalPages }}</span>
  </div>
  <nav v-if="totalPages > 1" class="admin-pagination admin-pagination--bottom" aria-label="Страницы журнала AI">
    <template v-for="(entry, index) in pageItems" :key="index">
      <span v-if="entry === '…'" class="admin-pagination__gap" aria-hidden="true">…</span>
      <span v-else-if="entry === page" class="admin-pagination__link is-current" aria-current="page">{{ entry }}</span>
      <RouterLink v-else class="admin-pagination__link" :to="queryForPage(entry)">{{ entry }}</RouterLink>
    </template>
  </nav>

  <dialog ref="dialog" class="review-dialog" @close="onDialogClose">
    <article v-if="selected">
      <header class="review-work__head">
        <div>
          <h3>{{ kindLabel(selected.kind) }}</h3>
          <p class="review-work__meta">
            {{ formatDate(selected.created_at) }} · {{ statusLabel(selected.status) }} · {{ selected.model || '—' }}
          </p>
        </div>
        <button type="button" class="review-dialog__close" aria-label="Закрыть" @click="closeDialog">×</button>
      </header>

      <p v-if="selected.error_text" class="admin-notice">Ошибка: {{ selected.error_text }}</p>

      <h4>Запрос</h4>
      <pre class="ai-payload ai-payload--request">{{ formatPayload(selected.payload) }}</pre>

      <h4>Ответ</h4>
      <MarkdownView :source="selected.response || ''" />
    </article>
  </dialog>
</template>
