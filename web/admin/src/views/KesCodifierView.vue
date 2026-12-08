<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { api } from '../api'
import { loadAllTopics, topicOptionLabel } from '../topics'

const exams = ref([])
const examYears = ref([])
const allTopics = ref([])
const selectedExam = ref('')
const selectedYear = ref('')
const snapshot = ref(null)
const preview = ref(null)
const topicPreview = ref(null)
const loading = ref(false)
const busy = ref(false)
const topicsBusy = ref(false)
const error = ref('')
const message = ref('')

const years = computed(() =>
  examYears.value.filter((year) => !selectedExam.value || year.exam_id === selectedExam.value),
)

const currentYear = computed(() => examYears.value.find((year) => year.id === selectedYear.value) || null)

const topics = computed(() =>
  allTopics.value.filter((topic) => currentYear.value && topic.exam_id === currentYear.value.exam_id),
)

const elements = computed(() => (snapshot.value && snapshot.value.elements) || [])

const rows = computed(() => {
  const byId = new Map(elements.value.map((element) => [element.id, element]))
  const children = new Map()
  const roots = []
  for (const element of elements.value) {
    if (element.parent_id && byId.has(element.parent_id)) {
      const list = children.get(element.parent_id) || []
      list.push(element)
      children.set(element.parent_id, list)
    } else {
      roots.push(element)
    }
  }

  const sortElements = (a, b) => a.order_index - b.order_index || a.code.localeCompare(b.code, 'ru')
  const result = []
  const visited = new Set()
  const visit = (element, depth) => {
    if (visited.has(element.id)) return
    visited.add(element.id)
    result.push({ ...element, depth })
    for (const child of (children.get(element.id) || []).slice().sort(sortElements)) {
      visit(child, depth + 1)
    }
  }
  for (const root of roots.slice().sort(sortElements)) visit(root, 0)

  return result
})

const unmatched = computed(() => elements.value.filter((element) => !element.topic_id).length)

const importAvailable = computed(() => Boolean(snapshot.value && snapshot.value.import_available))

const importUnavailableReason = computed(() =>
  snapshot.value && !snapshot.value.import_available ? snapshot.value.import_unavailable_reason : '',
)

const hasDiff = computed(() => {
  if (!preview.value) return false
  return preview.value.added.length + preview.value.removed.length + preview.value.renamed.length > 0
})

function academicYear(year) {
  return `${year - 1}/${year}`
}

async function loadExams() {
  try {
    const data = await api('/admin/exams?limit=200')
    exams.value = data.items || []
    if (!selectedExam.value && exams.value.length > 0) selectedExam.value = exams.value[0].id
  } catch (err) {
    error.value = err.message
  }
}

async function loadYears() {
  try {
    const data = await api('/admin/exam-years?limit=200')
    examYears.value = data.items || []
    if (!selectedYear.value && years.value.length > 0) selectedYear.value = years.value[0].id
  } catch (err) {
    error.value = err.message
  }
}

async function loadTopics() {
  try {
    allTopics.value = await loadAllTopics()
  } catch (err) {
    error.value = err.message
  }
}

async function loadSnapshot() {
  if (!selectedYear.value) {
    snapshot.value = null
    return
  }
  loading.value = true
  error.value = ''
  try {
    snapshot.value = await api(`/admin/kes-codifier?exam_year_id=${selectedYear.value}`)
  } catch (err) {
    error.value = err.message
    snapshot.value = null
  } finally {
    loading.value = false
  }
}

async function previewImport() {
  if (!selectedYear.value) return
  busy.value = true
  error.value = ''
  message.value = ''
  preview.value = null
  try {
    preview.value = await api('/admin/kes-codifier/preview', {
      method: 'POST',
      body: JSON.stringify({ exam_year_id: selectedYear.value }),
    })
  } catch (err) {
    error.value = err.message
  } finally {
    busy.value = false
  }
}

async function applyImport() {
  if (!selectedYear.value || !preview.value) return
  busy.value = true
  error.value = ''
  message.value = ''
  try {
    await api('/admin/kes-codifier/apply', {
      method: 'POST',
      body: JSON.stringify({ exam_year_id: selectedYear.value, source_hash: preview.value.source_hash }),
    })
    message.value = 'Снимок применён'
    preview.value = null
    await loadSnapshot()
  } catch (err) {
    error.value = err.message
  } finally {
    busy.value = false
  }
}

async function previewTopicGeneration() {
  if (!selectedYear.value) return
  topicsBusy.value = true
  error.value = ''
  message.value = ''
  topicPreview.value = null
  try {
    topicPreview.value = await api('/admin/kes-codifier/topics/preview', {
      method: 'POST',
      body: JSON.stringify({ exam_year_id: selectedYear.value }),
    })
  } catch (err) {
    error.value = err.message
  } finally {
    topicsBusy.value = false
  }
}

async function applyTopicGeneration() {
  if (!selectedYear.value || !topicPreview.value) return
  topicsBusy.value = true
  error.value = ''
  message.value = ''
  try {
    const result = await api('/admin/kes-codifier/topics/apply', {
      method: 'POST',
      body: JSON.stringify({ exam_year_id: selectedYear.value }),
    })
    message.value = `Создано тем: ${result.created}, привязано элементов: ${result.bound}, пропущено кодов: ${result.skipped}`
    topicPreview.value = null
    await Promise.all([loadSnapshot(), loadTopics()])
  } catch (err) {
    error.value = err.message
  } finally {
    topicsBusy.value = false
  }
}

async function bindTopic(element, event) {
  const value = event.target.value
  error.value = ''
  message.value = ''
  try {
    await api(`/admin/kes-codifier/elements/${element.id}/topic`, {
      method: 'PUT',
      body: JSON.stringify({ topic_id: value || null }),
    })
    message.value = 'Привязка сохранена'
    await loadSnapshot()
  } catch (err) {
    error.value = err.message
    await loadSnapshot()
  }
}

watch(selectedExam, () => {
  preview.value = null
  topicPreview.value = null
  selectedYear.value = years.value.length > 0 ? years.value[0].id : ''
  loadSnapshot()
})

watch(selectedYear, () => {
  preview.value = null
  topicPreview.value = null
  message.value = ''
  loadSnapshot()
})

onMounted(async () => {
  await Promise.all([loadExams(), loadTopics()])
  await loadYears()
  await loadSnapshot()
})
</script>

<template>
  <h2>Кодификатор КЭС</h2>
  <p v-if="error" class="admin-error">{{ error }}</p>
  <p v-if="message" class="admin-success">{{ message }}</p>

  <form class="admin-form" @submit.prevent>
    <label>
      Трек
      <select v-model="selectedExam">
        <option value="">Все треки</option>
        <option v-for="exam in exams" :key="exam.id" :value="exam.id">{{ exam.title }}</option>
      </select>
    </label>
    <label>
      Учебный год
      <select v-model="selectedYear" :disabled="years.length === 0">
        <option value="" disabled>{{ years.length === 0 ? 'Нет учебных годов' : 'Выберите год' }}</option>
        <option v-for="year in years" :key="year.id" :value="year.id">{{ academicYear(year.year) }}</option>
      </select>
    </label>
    <button type="button" :disabled="!selectedYear || busy || !importAvailable" @click="previewImport">
      {{ busy ? 'Загрузка...' : 'Импорт из банка' }}
    </button>
  </form>

  <p v-if="importUnavailableReason" class="admin-hint">
    Импорт недоступен: {{ importUnavailableReason }}. Задайте проект банка в разделе «Импорт».
  </p>
  <p v-if="!selectedYear" class="admin-hint">Выберите учебный год, чтобы увидеть снимок кодификатора.</p>
  <p v-else-if="loading" aria-busy="true">Загрузка снимка...</p>

  <template v-else-if="snapshot">
    <section v-if="!snapshot.codifier" class="admin-empty">
      <h3>Снимок не импортирован</h3>
      <p>
        Для выбранного учебного года кодификатор ещё не загружен. Нажмите «Импорт из банка»,
        проверьте различия и подтвердите применение. Для загрузки нужен проект банка в настройках
        импорта трека.
      </p>
    </section>

    <template v-else>
      <p>
        Источник: <strong>{{ snapshot.codifier.source }}</strong>,
        получен {{ new Date(snapshot.codifier.fetched_at).toLocaleString('ru-RU') }}.
        Несопоставленных элементов: <strong>{{ unmatched }}</strong>.
      </p>
      <section class="admin-preview">
        <h3>Создание тем из КЭС</h3>
        <p class="admin-hint">
          Секции снимка станут корневыми темами, подкоды — дочерними. Существующие темы с теми же
          кодами не пересоздаются и не переименовываются, а незанятые элементы привязываются к темам
          по коду. Связь темы с номером КИМ остаётся ручной.
        </p>
        <button type="button" :disabled="topicsBusy" @click="previewTopicGeneration">
          {{ topicsBusy ? 'Загрузка...' : 'Создать темы из КЭС' }}
        </button>
        <div v-if="topicPreview">
          <h4>Будет создано тем ({{ topicPreview.create.length }})</h4>
          <p v-if="topicPreview.create.length === 0">Новых тем нет — все коды уже существуют.</p>
          <ul v-else>
            <li v-for="item in topicPreview.create" :key="'topic-' + item.code">
              {{ item.code }} {{ item.title }}<span v-if="item.parent_code"> → родитель {{ item.parent_code }}</span>
            </li>
          </ul>
          <h4>Пропущенные коды ({{ topicPreview.skipped.length }})</h4>
          <p v-if="topicPreview.skipped.length === 0">Пропусков нет.</p>
          <p v-else>{{ topicPreview.skipped.join(', ') }}</p>
          <p>Будет привязано элементов: <strong>{{ topicPreview.binding_count }}</strong>.</p>
          <button type="button" :disabled="topicsBusy" @click="applyTopicGeneration">
            {{ topicsBusy ? 'Применение...' : 'Применить генерацию' }}
          </button>
        </div>
      </section>
      <p v-if="topics.length === 0" class="admin-hint">
        В треке нет тем. Создайте темы в разделе «Темы», чтобы привязывать к ним элементы КЭС.
      </p>
      <p v-if="elements.length === 0" class="admin-empty">В снимке нет элементов.</p>
      <table v-else>
        <thead>
          <tr><th>Код</th><th>Название</th><th>Тема</th></tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="row.id">
            <td>{{ row.code }}</td>
            <td :style="{ paddingLeft: row.depth * 1.5 + 'rem' }">
              <span v-if="row.depth > 0">└ </span>{{ row.title }}
            </td>
            <td>
              <select
                :value="row.topic_id || ''"
                :disabled="topics.length === 0"
                :aria-label="`Тема для элемента ${row.code}`"
                @change="bindTopic(row, $event)"
              >
                <option value="">{{ topics.length === 0 ? 'Нет доступных тем' : 'Не сопоставлен' }}</option>
                <option v-for="topic in topics" :key="topic.id" :value="topic.id">
                  {{ topicOptionLabel(topic) }}
                </option>
              </select>
            </td>
          </tr>
        </tbody>
      </table>
    </template>
  </template>

  <section v-if="preview" class="admin-preview">
    <h3>Предпросмотр импорта</h3>
    <p>
      Источник: {{ preview.source_url || 'не указан' }}.
      Элементов в источнике: {{ preview.element_count }}.
    </p>
    <p v-if="!hasDiff">Различий нет — снимок уже совпадает с источником.</p>
    <div v-else>
      <h4>Добавленные ({{ preview.added.length }})</h4>
      <ul><li v-for="item in preview.added" :key="'a-' + item.code">{{ item.code }} {{ item.title }}</li></ul>
      <h4>Удалённые ({{ preview.removed.length }})</h4>
      <ul><li v-for="item in preview.removed" :key="'r-' + item.code">{{ item.code }} {{ item.title }}</li></ul>
      <h4>Переименованные ({{ preview.renamed.length }})</h4>
      <ul>
        <li v-for="item in preview.renamed" :key="'n-' + item.code">
          {{ item.code }}: «{{ item.previous_title }}» → «{{ item.title }}»
        </li>
      </ul>
    </div>
    <h4 v-if="preview.suggestions.length > 0">Предложения привязок ({{ preview.suggestions.length }})</h4>
    <ul v-if="preview.suggestions.length > 0">
      <li v-for="item in preview.suggestions" :key="'s-' + item.element_code">
        {{ item.element_code }} {{ item.element_title }} → {{ item.topic_code }} {{ item.topic_title }}
      </li>
    </ul>
    <button type="button" :disabled="busy" @click="applyImport">
      {{ busy ? 'Применение...' : 'Применить изменения' }}
    </button>
  </section>
</template>
