<script setup>
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '../api'
import ErrorToast from '../components/ErrorToast.vue'
import { relatedLabel, relatedLink } from '../related'

const route = useRoute()
const allItems = ref([])
const exams = ref([])
const error = ref('')
const actionError = ref('')
const actionDetails = ref([])
const filter = reactive({ exam_id: '', parent_id: '', code: '' })
const form = reactive({ exam_id: '', parent_id: '', code: '', title: '', order_index: 1 })

const dialog = ref(null)
const subtopicTopic = ref(null)
const promptText = ref('')
const promptFile = ref('')
const answerText = ref('')
const subtopicError = ref('')
const subtopicFields = ref({})
const subtopicsBusy = ref(false)
const subtopicsProgress = ref('')
const notice = ref('')

const examTitles = computed(() => {
  const map = {}
  for (const exam of exams.value) map[exam.id] = exam.title
  return map
})

const examById = computed(() => {
  const map = {}
  for (const exam of exams.value) map[exam.id] = exam
  return map
})

const filteredItems = computed(() => {
  let list = allItems.value
  if (filter.exam_id) list = list.filter((topic) => topic.exam_id === filter.exam_id)
  const code = filter.code.trim().toLowerCase()
  if (code) list = list.filter((topic) => topic.code.toLowerCase().includes(code))
  if (filter.parent_id) {
    const byId = new Map(list.map((topic) => [topic.id, topic]))
    if (!byId.has(filter.parent_id)) return []
    const children = new Map()
    for (const topic of list) {
      if (!topic.parent_id) continue
      const siblings = children.get(topic.parent_id) || []
      siblings.push(topic)
      children.set(topic.parent_id, siblings)
    }
    const subtree = new Set()
    const visit = (id) => {
      if (subtree.has(id)) return
      subtree.add(id)
      for (const child of children.get(id) || []) visit(child.id)
    }
    visit(filter.parent_id)
    list = list.filter((topic) => subtree.has(topic.id))
  }
  return list
})

const rows = computed(() => {
  const byId = new Map(filteredItems.value.map((topic) => [topic.id, topic]))
  const children = new Map()
  const roots = []
  for (const topic of filteredItems.value) {
    if (topic.parent_id && byId.has(topic.parent_id)) {
      const list = children.get(topic.parent_id) || []
      list.push(topic)
      children.set(topic.parent_id, list)
    } else {
      roots.push(topic)
    }
  }

  const sortTopics = (a, b) => a.order_index - b.order_index || a.title.localeCompare(b.title)
  const result = []
  const visited = new Set()
  const visit = (topic, depth) => {
    if (visited.has(topic.id)) return
    visited.add(topic.id)
    result.push({ ...topic, depth })
    for (const child of (children.get(topic.id) || []).slice().sort(sortTopics)) {
      visit(child, depth + 1)
    }
  }
  for (const root of roots.slice().sort(sortTopics)) visit(root, 0)

  return result
})

const formParentOptions = computed(() =>
  allItems.value.filter((topic) => topic.exam_id === form.exam_id && topic.node_type !== 'subtopic'),
)

const filterParentOptions = computed(() =>
  filter.exam_id ? allItems.value.filter((topic) => topic.exam_id === filter.exam_id) : [],
)

watch(
  () => form.exam_id,
  () => {
    form.parent_id = ''
  },
)

watch(
  () => filter.exam_id,
  () => {
    filter.parent_id = ''
  },
)

async function load() {
  error.value = ''
  try {
    const items = []
    let cursor = ''
    // Сервер отдаёт не больше 200 тем на страницу, поэтому дерево читается
    // по курсору целиком: иначе хвост дерева пропадал бы молча.
    for (let page = 0; page < 200; page += 1) {
      const query = cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''
      const data = await api(`/admin/topics?limit=200${query}`)
      items.push(...(data.items || []))
      if (!data.next_cursor) break
      cursor = data.next_cursor
    }
    allItems.value = items
  } catch (err) {
    error.value = err.message
  }
}

async function loadExams() {
  try {
    const data = await api('/admin/exams?limit=200')
    exams.value = data.items || []
    if (!form.exam_id && exams.value.length > 0) form.exam_id = exams.value[0].id
  } catch (err) {
    error.value = err.message
  }
}

async function create() {
  error.value = ''
  actionError.value = ''
  try {
    const payload = { ...form, parent_id: form.parent_id || null }
    await api('/admin/topics', { method: 'POST', body: JSON.stringify(payload) })
    form.code = ''
    form.title = ''
    await load()
  } catch (err) {
    actionError.value = err.message
  }
}

async function remove(item) {
  error.value = ''
  actionError.value = ''
  actionDetails.value = []
  if (!window.confirm(`Удалить тему «${item.title}»?`)) return
  try {
    await api(`/admin/topics/${item.id}`, { method: 'DELETE' })
    await load()
  } catch (err) {
    actionError.value = err.message
    actionDetails.value = err.details || []
  }
}

function promptFileFor(topic) {
  const exam = examById.value[topic.exam_id]
  return exam ? (exam.subtopic_prompt_file || '') : ''
}

async function openSubtopics(topic) {
  subtopicTopic.value = topic
  promptText.value = ''
  promptFile.value = promptFileFor(topic)
  answerText.value = ''
  subtopicError.value = ''
  subtopicFields.value = {}
  actionDetails.value = []
  notice.value = ''
  subtopicsProgress.value = 'Загрузка промпта...'
  subtopicsBusy.value = true
  await nextTick()
  dialog.value?.showModal()
  try {
    const data = await api(`/admin/topics/${topic.id}/subtopics/prompt`, { method: 'POST' })
    promptText.value = data.prompt || ''
    promptFile.value = data.prompt_file || ''
  } catch (err) {
    subtopicError.value = err.message
    subtopicFields.value = err.fields || {}
  } finally {
    subtopicsProgress.value = ''
    subtopicsBusy.value = false
  }
}

async function generate() {
  if (!subtopicTopic.value) return
  subtopicError.value = ''
  subtopicFields.value = {}
  notice.value = ''
  subtopicsProgress.value = 'Модель готовит ответ...'
  subtopicsBusy.value = true
  try {
    const data = await api(`/admin/topics/${subtopicTopic.value.id}/subtopics/generate`, { method: 'POST' })
    answerText.value = data.answer || ''
  } catch (err) {
    subtopicError.value = err.message
  } finally {
    subtopicsProgress.value = ''
    subtopicsBusy.value = false
  }
}

async function saveSubtopics() {
  if (!subtopicTopic.value) return
  subtopicError.value = ''
  subtopicFields.value = {}
  actionDetails.value = []
  notice.value = ''
  if (!answerText.value.trim()) {
    subtopicError.value = 'Ответ модели пуст'
    subtopicFields.value = { answer: 'вставьте ответ модели или получите его заново' }
    return
  }
  subtopicsProgress.value = 'Сохранение подтем...'
  subtopicsBusy.value = true
  try {
    const data = await api(`/admin/topics/${subtopicTopic.value.id}/subtopics/apply`, {
      method: 'POST',
      body: JSON.stringify({ answer: answerText.value })
    })
    notice.value = `Подтемы сохранены: создано ${data.created}, освобождено привязок КИМ ${data.released_kim_links}, КЭС ${data.released_kes_links}.`
    await load()
    closeDialog()
  } catch (err) {
    subtopicError.value = err.message
    subtopicFields.value = err.fields || {}
    // Блокеры показываются внутри диалога: модальное окно перекрывает
    // всплывающее уведомление, и ссылки на связанные данные были бы недоступны.
    actionDetails.value = err.details || []
  } finally {
    subtopicsProgress.value = ''
    subtopicsBusy.value = false
  }
}

function closeDialog() {
  dialog.value?.close()
  subtopicTopic.value = null
  subtopicFields.value = {}
  actionDetails.value = []
}

function fieldError(name) {
  return subtopicFields.value[name] || ''
}

// itemErrorMessages возвращает ошибки отдельных элементов набора подтем:
// сервер адресует их как items[0], items[1] и так далее.
function itemErrorMessages() {
  return Object.entries(subtopicFields.value)
    .filter(([field]) => field.startsWith('items'))
    .map(([, message]) => message)
}

function detailText(item) {
  return item.count ? `${relatedLabel(item)} (${item.count})` : relatedLabel(item)
}

const nodeTypeLabels = { section: 'Раздел', topic: 'Крупная тема', subtopic: 'Подтема' }

function nodeTypeLabel(value) {
  return nodeTypeLabels[value] || value
}

function applyRouteQuery() {
  filter.exam_id = route.query.exam_id ? String(route.query.exam_id) : ''
}

watch(
  () => route.query,
  () => {
    applyRouteQuery()
    load()
  },
)

onMounted(() => {
  applyRouteQuery()
  load()
  loadExams()
})
</script>

<template>
  <h2>Темы</h2>
  <ErrorToast :message="actionError" :details="actionDetails" @close="actionError = ''; actionDetails = []" />
  <p v-if="error" class="admin-error">{{ error }}</p>
  <p v-if="notice" role="status">{{ notice }}</p>
  <form class="admin-form" @submit.prevent="load">
    <label>
      Трек
      <select v-model="filter.exam_id">
        <option value="">Все треки</option>
        <option v-for="exam in exams" :key="exam.id" :value="exam.id">{{ exam.title }}</option>
      </select>
    </label>
    <label>
      Родительская тема
      <select v-model="filter.parent_id" :disabled="!filter.exam_id">
        <option value="">{{ filter.exam_id ? 'Любая родительская тема' : 'Сначала выберите трек' }}</option>
        <option v-for="topic in filterParentOptions" :key="topic.id" :value="topic.id">{{ topic.title }}</option>
      </select>
    </label>
    <label>
      Код
      <input v-model="filter.code" placeholder="Часть кода" />
    </label>
    <button type="submit">Фильтр</button>
  </form>
  <form class="admin-form" @submit.prevent="create">
    <label>
      Трек
      <select v-model="form.exam_id" required>
        <option value="" disabled>Выберите трек</option>
        <option v-for="exam in exams" :key="exam.id" :value="exam.id">{{ exam.title }}</option>
      </select>
    </label>
    <label>
      Родительская тема
      <select v-model="form.parent_id">
        <option value="">Без родителя</option>
        <option v-for="topic in formParentOptions" :key="topic.id" :value="topic.id">{{ topic.title }}</option>
      </select>
    </label>
    <label>
      Код
      <input v-model="form.code" placeholder="Код" required />
    </label>
    <label>
      Название
      <input v-model="form.title" placeholder="Название" required />
    </label>
    <label>
      Порядок
      <input v-model.number="form.order_index" type="number" placeholder="Порядок" />
    </label>
    <button type="submit">Создать</button>
  </form>
  <table>
    <thead>
      <tr><th>Порядок</th><th>Код</th><th>Название</th><th>Тип</th><th>Трек</th><th></th></tr>
    </thead>
    <tbody>
      <tr v-for="row in rows" :key="row.id">
        <td>{{ row.order_index }}</td>
        <td>{{ row.code }}</td>
        <td :style="{ paddingLeft: row.depth * 1.5 + 'rem' }">
          <span v-if="row.depth > 0">└ </span>{{ row.title }}
        </td>
        <td>{{ nodeTypeLabel(row.node_type) }}</td>
        <td>{{ examTitles[row.exam_id] || row.exam_id }}</td>
        <td class="admin-actions">
          <button
            v-if="row.node_type === 'topic'"
            :disabled="!promptFileFor(row)"
            :title="promptFileFor(row) ? '' : 'В треке не задан файл промпта'"
            @click="openSubtopics(row)"
          >Создать подтемы</button>
          <small v-if="row.node_type === 'topic' && !promptFileFor(row)" class="admin-hint">
            Задайте файл промпта в разделе «Треки»
          </small>
          <button class="secondary" @click="remove(row)">Удалить</button>
        </td>
      </tr>
    </tbody>
  </table>

  <dialog ref="dialog" class="review-dialog subtopics-dialog" @close="closeDialog">
    <article v-if="subtopicTopic">
      <header class="review-work__head">
        <div>
          <h3>Подтемы: {{ subtopicTopic.title }}</h3>
          <p class="review-work__meta">
            Код {{ subtopicTopic.code }} · файл промпта: {{ promptFile || 'не задан' }}
          </p>
        </div>
        <button
          type="button"
          class="review-dialog__close"
          aria-label="Закрыть"
          :disabled="subtopicsBusy"
          @click="closeDialog"
        >×</button>
      </header>

      <div class="subtopics-dialog__body">
        <div aria-live="polite">
          <p v-if="subtopicsProgress" class="subtopics-dialog__status" aria-busy="true">{{ subtopicsProgress }}</p>
          <p v-else-if="subtopicError" class="admin-error subtopics-dialog__status" role="alert">{{ subtopicError }}</p>
          <p v-else-if="!promptText" class="admin-hint subtopics-dialog__status">Промпт ещё не загружен.</p>
        </div>

        <div v-if="actionDetails.length" class="admin-error subtopics-dialog__status">
          <p>Связанные данные, которые мешают замене:</p>
          <ul>
            <li v-for="item in actionDetails" :key="`${item.kind}-${item.id}`">
              <a v-if="relatedLink(item)" :href="relatedLink(item)">{{ detailText(item) }}</a>
              <span v-else>{{ detailText(item) }}</span>
            </li>
          </ul>
        </div>

        <div class="subtopics-dialog__grid">
          <section class="subtopics-dialog__pane">
            <label>
              Промпт (только для чтения)
              <textarea :value="promptText" readonly></textarea>
            </label>
            <div v-if="fieldError('prompt')" class="admin-error">{{ fieldError('prompt') }}</div>
            <div v-if="fieldError('subtopic_prompt_file')" class="admin-error">
              {{ fieldError('subtopic_prompt_file') }}
            </div>
          </section>

          <section class="subtopics-dialog__pane">
            <label>
              Ответ модели (JSON-массив подтем)
              <textarea
                v-model="answerText"
                :readonly="subtopicsBusy"
                :aria-invalid="fieldError('answer') || itemErrorMessages().length ? 'true' : 'false'"
              ></textarea>
            </label>
            <div v-if="fieldError('answer')" class="admin-error">{{ fieldError('answer') }}</div>
            <div v-for="(message, index) in itemErrorMessages()" :key="index" class="admin-error">
              {{ message }}
            </div>
          </section>
        </div>
      </div>

      <footer class="review-dialog__footer">
        <button type="button" :disabled="subtopicsBusy || !promptText" @click="generate">
          {{ subtopicsBusy ? 'Подождите...' : 'Отправить в LLM' }}
        </button>
        <div class="admin-actions">
          <button type="button" :disabled="subtopicsBusy || !answerText.trim()" @click="saveSubtopics">
            Сохранить
          </button>
          <button type="button" class="secondary" :disabled="subtopicsBusy" @click="closeDialog">
            Отмена
          </button>
        </div>
      </footer>
    </article>
  </dialog>
</template>