<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../api'
import MarkdownView from '../components/MarkdownView.vue'

const route = useRoute()
const inspection = ref(null)
const loading = ref(true)
const error = ref('')
const notFound = ref(false)

const kindLabels = {
  diagnostic: 'Диагностика',
  practice: 'Практика',
  review: 'Работа над ошибками',
  mock: 'Пробник'
}

const statusLabels = {
  in_progress: 'В процессе',
  completed: 'Завершена',
  pending: 'Ожидает',
  answered: 'Ответ получен'
}

const answerStatusLabels = {
  submitted: 'Отправлен',
  checked: 'Проверен',
  pending: 'Ожидает проверки',
  in_review: 'На проверке',
  ai_checked: 'Проверен AI',
  reviewed: 'Проверен методистом'
}

const resultStatusLabels = {
  final: 'Итоговый',
  pending_review: 'Ожидает проверки'
}

const items = computed(() => inspection.value?.items || [])
const result = computed(() => inspection.value?.result || null)
const breakdownItems = computed(() => result.value?.breakdown?.items || [])
const breakdownTopics = computed(() => result.value?.breakdown?.topics || [])
const breakdownKims = computed(() => result.value?.breakdown?.kims || [])

function kindLabel(value) {
  return kindLabels[value] || value || '—'
}

function statusLabel(value) {
  return statusLabels[value] || value || '—'
}

function answerStatusLabel(value) {
  return answerStatusLabels[value] || value || '—'
}

function resultStatusLabel(value) {
  return resultStatusLabels[value] || value || '—'
}

function formatDate(value) {
  return value ? new Date(value).toLocaleString('ru-RU') : '—'
}

function score(value) {
  const number = Number(value)
  return Number.isFinite(number) ? number : '—'
}

function answerVerdict(answer) {
  if (!answer) {
    return 'Ответа нет'
  }
  if (answer.is_correct === true) {
    return 'Верно'
  }
  if (answer.is_correct === false) {
    return 'Неверно'
  }

  return 'Без вердикта'
}

async function load() {
  loading.value = true
  error.value = ''
  notFound.value = false
  try {
    inspection.value = await api('/admin/sessions/' + route.params.id)
  } catch (err) {
    if (err.status === 404) {
      notFound.value = true
    } else {
      error.value = err.message
    }
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <h2>Инспектор сессии</h2>
  <p v-if="loading" aria-busy="true">Загрузка...</p>
  <p v-else-if="notFound" class="admin-empty">Сессия не найдена или недоступна.</p>
  <p v-else-if="error" class="admin-error">{{ error }}</p>

  <template v-else-if="inspection">
    <article class="admin-panel">
      <h3>Сессия</h3>
      <table>
        <tbody>
          <tr><th>Идентификатор</th><td>{{ inspection.session.id }}</td></tr>
          <tr><th>Ученик</th><td>{{ inspection.session.user_id }}</td></tr>
          <tr><th>Трек</th><td>{{ inspection.session.exam_id }}</td></tr>
          <tr v-if="inspection.session.exam_year_id"><th>Учебный год</th><td>{{ inspection.session.exam_year_id }}</td></tr>
          <tr><th>Тип</th><td>{{ kindLabel(inspection.session.kind) }}</td></tr>
          <tr><th>Статус</th><td>{{ statusLabel(inspection.session.status) }}</td></tr>
          <tr v-if="inspection.session.variant_id"><th>Вариант</th><td>{{ inspection.session.variant_id }}</td></tr>
          <tr><th>Начата</th><td>{{ formatDate(inspection.session.started_at) }}</td></tr>
          <tr v-if="inspection.session.deadline_at"><th>Дедлайн</th><td>{{ formatDate(inspection.session.deadline_at) }}</td></tr>
          <tr v-if="inspection.session.finished_at"><th>Завершена</th><td>{{ formatDate(inspection.session.finished_at) }}</td></tr>
          <tr><th>Первичный балл</th><td>{{ score(inspection.session.score_primary) }}</td></tr>
        </tbody>
      </table>
    </article>

    <article v-if="result" class="admin-panel">
      <h3>Результат</h3>
      <table>
        <tbody>
          <tr><th>Первичный балл</th><td>{{ score(result.primary_score) }} из {{ score(result.max_score) }}</td></tr>
          <tr v-if="result.test_score !== null && result.test_score !== undefined"><th>Тестовый балл</th><td>{{ result.test_score }}</td></tr>
          <tr v-if="result.grade !== null && result.grade !== undefined"><th>Оценка</th><td>{{ result.grade }}</td></tr>
          <tr><th>Состояние</th><td>{{ resultStatusLabel(result.status) }}</td></tr>
        </tbody>
      </table>

      <table v-if="breakdownItems.length">
        <thead><tr><th>№</th><th>Ответ</th><th>Вердикт</th><th>Баллы</th><th>Статус</th><th>Причина</th></tr></thead>
        <tbody>
          <tr v-for="row in breakdownItems" :key="row.position">
            <td>{{ row.position }}</td>
            <td>{{ row.raw_answer || '—' }}</td>
            <td>{{ row.correct ? 'Верно' : 'Неверно' }}</td>
            <td>{{ score(row.awarded) }} из {{ score(row.max_points) }}</td>
            <td>{{ answerStatusLabel(row.status) }}</td>
            <td>{{ row.reason || '—' }}</td>
          </tr>
        </tbody>
      </table>

      <table v-if="breakdownTopics.length">
        <thead><tr><th>Тема</th><th>Верно</th><th>Всего</th></tr></thead>
        <tbody>
          <tr v-for="row in breakdownTopics" :key="row.topic_id">
            <td>{{ row.title || row.topic_id }}</td>
            <td>{{ row.correct }}</td>
            <td>{{ row.total }}</td>
          </tr>
        </tbody>
      </table>

      <table v-if="breakdownKims.length">
        <thead><tr><th>Номер КИМ</th><th>Верно</th><th>Всего</th></tr></thead>
        <tbody>
          <tr v-for="row in breakdownKims" :key="row.kim_number_id">
            <td>{{ row.number }}</td>
            <td>{{ row.correct }}</td>
            <td>{{ row.total }}</td>
          </tr>
        </tbody>
      </table>
    </article>

    <article v-for="item in items" :key="item.id" class="admin-panel">
      <h3>Задание {{ item.position }}</h3>
      <p class="admin-hint">
        {{ item.task_id }} · {{ statusLabel(item.status) }} · максимум {{ score(item.max_points) }} балл(ов)
      </p>
      <MarkdownView :source="item.snapshot.statement_md" />

      <div v-if="item.snapshot.options && item.snapshot.options.length">
        <h4>Варианты ответа</h4>
        <ul>
          <li v-for="option in item.snapshot.options" :key="option.id">
            <MarkdownView :source="option.content_md" />
          </li>
        </ul>
      </div>

      <div v-if="item.snapshot.reference_solution_md">
        <h4>Эталонное решение</h4>
        <MarkdownView :source="item.snapshot.reference_solution_md" />
      </div>

      <h4>Ответ ученика</h4>
      <p v-if="!item.answer" class="admin-empty">Ответа нет.</p>
      <template v-else>
        <p><strong>{{ item.answer.raw_answer || '—' }}</strong> — {{ answerVerdict(item.answer) }}</p>
        <p class="admin-hint">
          {{ answerStatusLabel(item.answer.status) }} · {{ score(item.answer.awarded_points) }} из {{ score(item.max_points) }} ·
          проверка: {{ item.answer.check_kind || '—' }}
        </p>
        <p v-if="item.answer.normalized_answer">Нормализованный ответ: {{ item.answer.normalized_answer }}</p>
        <table v-if="item.answer.criteria && item.answer.criteria.length">
          <thead><tr><th>Критерий</th><th>Баллы</th></tr></thead>
          <tbody>
            <tr v-for="criterion in item.answer.criteria" :key="criterion.code">
              <td>{{ criterion.code }}</td>
              <td>{{ score(criterion.points) }}</td>
            </tr>
          </tbody>
        </table>
        <p v-if="item.answer.review_comment"><strong>Комментарий методиста:</strong> {{ item.answer.review_comment }}</p>
        <p v-if="item.answer.recommendations"><strong>Рекомендации:</strong> {{ item.answer.recommendations }}</p>
      </template>
    </article>
  </template>
</template>
