<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'
import MarkdownView from '../components/MarkdownView.vue'

const router = useRouter()

const items = ref([])
const loading = ref(true)
const error = ref('')
const selected = ref(null)
const filters = reactive({ kind: '', status: '', overdue: false })
const decision = reactive({ comment: '', awarded_points: 0 })
const criteriaScores = ref([])
const showReference = ref(false)
const saving = ref(false)
const openingSession = ref(false)
const dialog = ref(null)

const kindLabels = {
  appeal: 'Апелляция',
  low_confidence: 'Низкая уверенность',
  unclear: 'Неясный вердикт',
  budget: 'Бюджет',
  ai_unavailable: 'AI недоступен',
  no_reference: 'Нет эталона',
  audit: 'Аудит'
}

const statusLabels = {
  pending: 'Ожидает',
  assigned: 'Назначена',
  in_review: 'Проверяется',
  returned: 'Возвращена',
  expired: 'Просрочена',
  decided: 'Решена'
}

const verdictLabels = {
  correct: 'Верно',
  partial: 'Частично',
  incorrect: 'Неверно',
  unclear: 'Неясно'
}

const overdueCount = computed(() => items.value.filter((item) => item.overdue).length)
const snapshot = computed(() => selected.value?.snapshot || {})
const draft = computed(() => selected.value?.ai_draft || {})
const rubric = computed(() => snapshot.value.rubric || [])
const maxPoints = computed(() => Number(snapshot.value.max_points ?? selected.value?.max_points ?? 0))
const total = computed(() => criteriaScores.value.reduce((sum, row) => sum + (Number(row.points) || 0), 0))
const hasDraft = computed(() => Boolean(draft.value && draft.value.verdict))
const canReturn = computed(() => selected.value && ['assigned', 'in_review'].includes(selected.value.status))
const finalPoints = computed(() => (rubric.value.length > 0 ? total.value : Number(decision.awarded_points) || 0))

function kindLabel(kind) {
  return kindLabels[kind] || kind
}

function statusLabel(status) {
  return statusLabels[status] || status
}

function verdictLabel(verdict) {
  return verdictLabels[verdict] || verdict || '—'
}

function points(value) {
  const number = Number(value)
  return Number.isFinite(number) ? number : 0
}

function formatConfidence(value) {
  const number = Number(value)
  if (!Number.isFinite(number)) {
    return '—'
  }
  return Math.round(number * 100) + '%'
}

function formatDate(value) {
  return value ? new Date(value).toLocaleString('ru-RU') : '—'
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const params = new URLSearchParams({ limit: '200' })
    if (filters.kind) params.set('kind', filters.kind)
    if (filters.status) params.set('status', filters.status)
    if (filters.overdue) params.set('overdue', 'true')
    const data = await api('/admin/reviews?' + params.toString())
    items.value = data.items || []
    if (selected.value) {
      selected.value = items.value.find((row) => row.id === selected.value.id) || null
    }
  } catch (err) {
    error.value = err.message
  } finally {
    loading.value = false
  }
}

function select(item) {
  selected.value = item
  showReference.value = false
  decision.comment = ''
  decision.awarded_points = points(item.ai_draft?.awarded_points)
  const draftCriteria = new Map((item.ai_draft?.criteria || []).map((row) => [row.code, points(row.points)]))
  const rows = (item.snapshot?.rubric || []).map((criterion) => ({
    code: criterion.code,
    description: criterion.description,
    maxPoints: points(criterion.max_points),
    points: draftCriteria.has(criterion.code) ? draftCriteria.get(criterion.code) : 0
  }))
  criteriaScores.value = rows
  dialog.value?.showModal()
}

function closeDialog() {
  dialog.value?.close()
}

async function openSession() {
  if (!selected.value) {
    return
  }
  error.value = ''
  openingSession.value = true
  try {
    const data = await api('/admin/reviews/' + selected.value.id + '/session')
    closeDialog()
    router.push('/sessions/' + data.session.id)
  } catch (err) {
    error.value = err.message
  } finally {
    openingSession.value = false
  }
}

function onDialogClose() {
  selected.value = null
  criteriaScores.value = []
  showReference.value = false
}

function closeOnBackdrop(event) {
  if (event.target === dialog.value) {
    closeDialog()
  }
}

function applyDraft() {
  const draftCriteria = new Map((draft.value.criteria || []).map((row) => [row.code, points(row.points)]))
  for (const row of criteriaScores.value) {
    row.points = draftCriteria.has(row.code) ? draftCriteria.get(row.code) : 0
  }
  decision.comment = draft.value.comment || ''
}

async function assign(item) {
  error.value = ''
  try {
    await api(`/admin/reviews/${item.id}/assign`, { method: 'POST' })
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function returnToQueue() {
  if (!selected.value) {
    return
  }
  error.value = ''
  try {
    await api(`/admin/reviews/${selected.value.id}/return`, { method: 'POST' })
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function decide() {
  if (!selected.value) {
    return
  }
  error.value = ''
  saving.value = true
  try {
    const awarded = rubric.value.length > 0 ? Number(total.value) : Number(decision.awarded_points)
    const payload = {
      awarded_points: awarded,
      comment: decision.comment
    }
    if (rubric.value.length > 0) {
      payload.criteria = criteriaScores.value.map((row) => ({
        code: row.code,
        points: Number(row.points) || 0
      }))
    }
    await api(`/admin/reviews/${selected.value.id}/decide`, {
      method: 'POST',
      body: JSON.stringify(payload)
    })
    closeDialog()
    await load()
  } catch (err) {
    error.value = err.message
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <h2>Очередь проверки</h2>
  <p v-if="error" class="admin-error">{{ error }}</p>

  <form class="admin-form" @submit.prevent="load">
    <label>
      Вид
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
    <label class="admin-field">
      <input v-model="filters.overdue" type="checkbox" />
      Только просроченные
    </label>
    <button type="submit">Применить</button>
  </form>

  <p v-if="loading" aria-busy="true">Загрузка...</p>
  <p v-else-if="items.length === 0">Очередь пуста. Новые работы появятся после проверки части 2 или апелляции.</p>
  <table v-else>
    <thead><tr><th>Вид</th><th>Статус</th><th>Приоритет</th><th>Макс. балл</th><th>Срок</th><th></th></tr></thead>
    <tbody>
      <tr v-for="item in items" :key="item.id" :class="{ 'admin-overdue': item.overdue }">
        <td>{{ kindLabel(item.kind) }}</td>
        <td>{{ statusLabel(item.status) }}<span v-if="item.overdue"> · просрочена</span></td>
        <td>{{ item.priority }}</td>
        <td>{{ points(item.max_points) }}</td>
        <td>{{ formatDate(item.sla_at) }}</td>
        <td class="admin-actions">
          <button @click="select(item)">Открыть</button>
          <button v-if="item.status !== 'decided' && item.status !== 'assigned' && item.status !== 'in_review'" @click="assign(item)">Взять в работу</button>
        </td>
      </tr>
    </tbody>
  </table>
  <p v-if="overdueCount > 0">Просроченных работ: {{ overdueCount }}.</p>

  <dialog ref="dialog" class="review-dialog" @click="closeOnBackdrop" @close="onDialogClose">
    <article v-if="selected">
  <header class="review-work__head">
    <div>
      <h3>Работа: {{ kindLabel(selected.kind) }}</h3>
      <p class="review-work__meta">
        Статус: {{ statusLabel(selected.status) }} · Максимум: {{ maxPoints }} · Срок: {{ formatDate(selected.sla_at) }}
        <span v-if="selected.overdue"> · просрочена</span>
      </p>
    </div>
    <div class="admin-actions">
      <button v-if="selected.status === 'pending' || selected.status === 'expired' || selected.status === 'returned'" @click="assign(selected)">Взять в работу</button>
      <button v-if="canReturn" class="secondary" @click="returnToQueue">Вернуть на проверку</button>
      <button type="button" class="review-dialog__close" aria-label="Закрыть" @click="closeDialog">×</button>
    </div>
  </header>

  <p v-if="error" class="admin-error review-dialog__error">{{ error }}</p>

  <div v-if="hasDraft" class="review-draft">
    <strong>Черновик AI:</strong>
    <span>{{ verdictLabel(draft.verdict) }}</span>
    <span>· балл {{ points(draft.awarded_points) }} из {{ points(draft.max_points) }}</span>
    <span>· уверенность {{ formatConfidence(draft.confidence) }}</span>
    <span v-if="draft.needs_human">· нужна ручная проверка</span>
    <p v-if="draft.comment">{{ draft.comment }}</p>
  </div>
  <p v-else class="review-work__meta">Черновика AI нет: работа попала в очередь из-за деградации или апелляции.</p>

  <div class="review-grid">
    <div class="review-panel">
      <h4>Условие задания</h4>
      <MarkdownView :source="snapshot.statement_md || ''" />
      <h4>Ответ ученика</h4>
      <MarkdownView :source="snapshot.answer || ''" plain />
      <div v-if="snapshot.reference_solution_md">
        <h4>
          Эталонное решение
          <button type="button" class="review-toggle" @click="showReference = !showReference">
            {{ showReference ? 'Свернуть' : 'Показать' }}
          </button>
        </h4>
        <MarkdownView v-if="showReference" :source="snapshot.reference_solution_md" />
      </div>
    </div>

    <div class="review-panel">
      <h4>Критерии рубрики</h4>
      <table v-if="rubric.length > 0" class="criteria-table">
        <thead><tr><th>Критерий</th><th>Макс.</th><th>Балл</th></tr></thead>
        <tbody>
          <tr v-for="row in criteriaScores" :key="row.code">
            <td>
              <strong>{{ row.code }}</strong>
              <span v-if="row.description" class="criteria-desc">{{ row.description }}</span>
            </td>
            <td>{{ row.maxPoints }}</td>
            <td>
              <input v-model.number="row.points" type="number" min="0" :max="row.maxPoints" step="0.5" />
            </td>
          </tr>
        </tbody>
      </table>
      <p v-else class="review-work__meta">У работы нет критериев: выставьте итоговый балл вручную.</p>

      <div class="review-total">
        <span>Итоговый балл</span>
        <input v-if="rubric.length > 0" :value="total" type="number" readonly />
        <input v-else v-model.number="decision.awarded_points" type="number" min="0" :max="maxPoints" step="0.5" />
        <span>из {{ maxPoints }}</span>
      </div>
      <p v-if="rubric.length > 0 && total > maxPoints" class="admin-error">Сумма критериев превышает максимум.</p>
      <p v-if="rubric.length === 0 && Number(decision.awarded_points) > maxPoints" class="admin-error">Балл выше максимума.</p>
      <button v-if="hasDraft && rubric.length > 0" type="button" class="secondary" @click="applyDraft">Принять как у AI</button>

      <h4>Комментарий методиста</h4>
      <textarea v-model="decision.comment" rows="3" placeholder="Что учтено в решении"></textarea>

    </div>
  </div>
      <footer class="review-dialog__footer">
        <span>Итог: <strong>{{ finalPoints }}</strong> из {{ maxPoints }}</span>
        <div class="admin-actions">
          <button type="button" class="secondary" :disabled="openingSession" @click="openSession">
            {{ openingSession ? 'Открытие...' : 'Открыть сессию' }}
          </button>
          <button type="button" class="secondary" @click="closeDialog">Отмена</button>
          <button :disabled="saving || total > maxPoints || Number(decision.awarded_points) > maxPoints" @click="decide">
            {{ saving ? 'Сохранение...' : 'Сохранить решение' }}
          </button>
        </div>
      </footer>
    </article>
  </dialog>
</template>
