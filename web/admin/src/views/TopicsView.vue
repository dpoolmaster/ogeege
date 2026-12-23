<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import ErrorToast from '../components/ErrorToast.vue'
import { relatedLabel, relatedLink } from '../related'
import { orderTopicsForTree, topicOptionLabel } from '../topics'

const route = useRoute()
const router = useRouter()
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

const theoryDialog = ref(null)
const theoryTopic = ref(null)
const theoryPromptText = ref('')
const theoryPromptFile = ref('')
const theoryAnswerText = ref('')
const theoryError = ref('')
const theoryFields = ref({})
const theoryBusy = ref(false)
const theoryProgress = ref('')
const theorySuccess = ref('')

const batchDialog = ref(null)
const batchTopic = ref(null)
const batchLoading = ref(false)
const batchError = ref('')
const batchStatus = ref(null)
const batchRun = ref(null)
const batchShowProgress = ref(false)
const batchStarting = ref(false)
const batchConfirmRegenerate = ref(false)
let batchPollTimer = null

const batchItemStatusLabels = {
  pending: 'ожидает',
  running: 'в работе',
  done: 'черновик сохранён',
  skipped: 'пропущена',
  error: 'ошибка',
}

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

const topicIDsWithChildren = computed(() => {
  const ids = new Set()
  for (const topic of allItems.value) {
    if (topic.parent_id) ids.add(topic.parent_id)
  }
  return ids
})

function isLeafTopic(topic) {
  return (
    (topic.node_type === 'topic' || topic.node_type === 'subtopic') &&
    !topicIDsWithChildren.value.has(topic.id)
  )
}

function isTopicWithSubtopics(topic) {
  return topic.node_type === 'topic' && topicIDsWithChildren.value.has(topic.id)
}

function subtopicsOf(topic) {
  return allItems.value.filter((item) => item.parent_id === topic.id)
}

function allSubtopicsHaveTheory(topic) {
  const children = subtopicsOf(topic)
  return children.length > 0 && children.every((child) => child.has_theory)
}

function theoryButtonClass(topic) {
  return topic.has_theory ? 'admin-theory-button--ready' : 'admin-theory-button--empty'
}

function theoryButtonTitle(topic) {
  const reason = theoryUnavailableReason(topic)
  if (reason) return reason
  return topic.has_theory ? 'Теория для темы уже создана' : 'Теория для темы ещё не создана'
}

function batchTheoryUnavailableReason(topic) {
  if (!isTopicWithSubtopics(topic)) {
    return 'Пакетная генерация доступна только для крупной темы с подтемами'
  }
  if (!theoryPromptFileFor(topic)) {
    return 'В треке не задан файл промпта теории — задайте его в разделе «Треки»'
  }
  return ''
}

function batchTheoryButtonClass(topic) {
  return allSubtopicsHaveTheory(topic) ? 'admin-theory-button--ready' : 'admin-theory-button--empty'
}

function batchTheoryButtonTitle(topic) {
  const reason = batchTheoryUnavailableReason(topic)
  if (reason) return reason
  return allSubtopicsHaveTheory(topic)
    ? 'У всех подтем уже есть теория'
    : 'Не у всех подтем есть теория: можно сгенерировать черновики пакетом'
}

// Родительская тема выбирается только из тем того же трека. Список строится
// в порядке дерева с отступом по уровню, иначе одноимённые узлы теряются.
const formParentOptions = computed(() =>
  orderTopicsForTree(
    allItems.value.filter((topic) => topic.exam_id === form.exam_id && topic.node_type !== 'subtopic'),
  ),
)

const filterParentOptions = computed(() =>
  filter.exam_id
    ? orderTopicsForTree(allItems.value.filter((topic) => topic.exam_id === filter.exam_id))
    : [],
)

watch(
  () => form.exam_id,
  () => {
    form.parent_id = ''
  },
)

// Фильтр запоминается при любом изменении выбора. Watcher вместо @change
// надёжнее: не зависит от порядка обработчиков v-model и @change.
watch(
  () => filter.exam_id,
  () => {
    if (filterRestoring) return
    // Родительская тема принадлежит треку: при смене трека выбор сбрасывается.
    filter.parent_id = ''
    rememberFilter()
  },
)

watch(
  () => filter.parent_id,
  () => {
    if (filterRestoring) return
    rememberFilter()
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
    // Запомненная родительская тема могла быть удалена или сменить трек:
    // иначе фильтр молча показывал бы пустой список.
    if (
      filter.parent_id &&
      !items.some((topic) => topic.id === filter.parent_id && topic.exam_id === filter.exam_id)
    ) {
      filter.parent_id = ''
      rememberFilter()
    }
  } catch (err) {
    error.value = err.message
  }
}

async function loadExams() {
  try {
    const data = await api('/admin/exams?limit=200')
    exams.value = data.items || []
    if (!form.exam_id && exams.value.length > 0) form.exam_id = exams.value[0].id
    // Запомненный трек мог быть удалён: сбрасываем фильтр, чтобы список
    // не выглядел пустым без объяснения.
    if (filter.exam_id && !exams.value.some((exam) => exam.id === filter.exam_id)) {
      filter.exam_id = ''
      filter.parent_id = ''
      rememberFilter()
    }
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

function theoryPromptFileFor(topic) {
  const exam = examById.value[topic.exam_id]
  return exam ? (exam.theory_prompt_file || '') : ''
}

function resolvedTargetGrade(topic) {
  const byId = new Map(allItems.value.map((item) => [item.id, item]))
  const seen = new Set()
  let current = topic
  while (current && !seen.has(current.id)) {
    seen.add(current.id)
    if (current.target_grade !== null && current.target_grade !== undefined && current.target_grade !== '') {
      return Number(current.target_grade)
    }
    current = current.parent_id ? byId.get(current.parent_id) : null
  }
  const exam = examById.value[topic.exam_id]
  if (exam && exam.target_grade !== null && exam.target_grade !== undefined && exam.target_grade !== '') {
    return Number(exam.target_grade)
  }
  return null
}

function theoryUnavailableReason(topic) {
  if (!topic || (topic.node_type !== 'topic' && topic.node_type !== 'subtopic')) {
    return 'Генерация теории доступна только для крупной темы и подтемы'
  }
  if (!theoryPromptFileFor(topic)) {
    return 'В треке не задан файл промпта теории — задайте его в разделе «Треки»'
  }
  if (resolvedTargetGrade(topic) === null) {
    return 'Не задан целевой класс — заполните его у темы, её предка или в разделе «Треки»'
  }
  return ''
}

function theoryFieldError(name) {
  return theoryFields.value[name] || ''
}

async function openTheory(topic) {
  theoryTopic.value = topic
  theoryPromptText.value = ''
  theoryPromptFile.value = theoryPromptFileFor(topic)
  theoryAnswerText.value = ''
  theoryError.value = ''
  theoryFields.value = {}
  theorySuccess.value = ''
  theoryProgress.value = 'Загрузка промпта...'
  theoryBusy.value = true
  await nextTick()
  theoryDialog.value?.showModal()
  try {
    const data = await api(`/admin/topics/${topic.id}/theory/prompt`, { method: 'POST' })
    theoryPromptText.value = data.prompt || ''
    theoryPromptFile.value = data.prompt_file || theoryPromptFile.value
  } catch (err) {
    theoryError.value = err.message
    theoryFields.value = err.fields || {}
  } finally {
    theoryProgress.value = ''
    theoryBusy.value = false
  }
}

async function generateTheory() {
  if (!theoryTopic.value) return
  theoryError.value = ''
  theoryFields.value = {}
  theorySuccess.value = ''
  theoryProgress.value = 'Модель готовит теорию...'
  theoryBusy.value = true
  try {
    const data = await api(`/admin/topics/${theoryTopic.value.id}/theory/generate`, { method: 'POST' })
    theoryAnswerText.value = data.answer || ''
    if (!theoryAnswerText.value.trim()) {
      theoryError.value = 'Модель вернула пустой ответ: повторите отправку в модель'
    } else {
      theorySuccess.value = `Ответ получен${data.model ? ` (${data.model})` : ''} — проверьте текст и при необходимости отредактируйте его.`
    }
  } catch (err) {
    theoryError.value = err.message
    theoryFields.value = err.fields || {}
  } finally {
    theoryProgress.value = ''
    theoryBusy.value = false
  }
}

function closeTheoryDialog() {
  theoryDialog.value?.close()
  theoryTopic.value = null
  theoryPromptText.value = ''
  theoryPromptFile.value = ''
  theoryAnswerText.value = ''
  theoryError.value = ''
  theoryFields.value = {}
  theoryProgress.value = ''
  theorySuccess.value = ''
}

function insertTheory() {
  if (!theoryTopic.value || !theoryAnswerText.value.trim()) return
  const topicID = theoryTopic.value.id
  const text = theoryAnswerText.value
  closeTheoryDialog()
  router.push({ path: '/theory', query: { topic_id: topicID }, state: { theoryDraft: text } })
}

const batchSummary = computed(() => batchStatus.value?.summary || { total: 0, with_theory: 0, without_theory: 0 })

const batchProcessedCount = computed(() => {
  const counts = batchRun.value?.counts
  if (!counts) return 0
  return (counts.done || 0) + (counts.skipped || 0) + (counts.errors || 0)
})

const batchStartDisabled = computed(() => {
  if (batchLoading.value || batchStarting.value) return true
  const summary = batchSummary.value
  return summary.total === 0 || summary.without_theory === 0
})

const batchCanRegenerate = computed(
  () =>
    Boolean(batchStatus.value?.subtopics?.length) &&
    batchSummary.value.with_theory > 0,
)

const batchCanRetry = computed(
  () => batchRun.value && batchRun.value.status !== 'running' && batchSummary.value.without_theory > 0,
)

const batchOutcome = computed(() => {
  const run = batchRun.value
  if (!run) return ''
  switch (run.status) {
    case 'running':
      return 'Генерация выполняется...'
    case 'completed':
      return 'Готово: черновики теории сохранены. Опубликуйте их в разделе «Теория».'
    case 'completed_with_errors':
      return 'Завершено с ошибками: успешные черновики сохранены, ошибочные подтемы можно запустить повторно.'
    case 'failed':
      return `Пакет остановлен: ${run.error || 'системная ошибка AI'}`
    default:
      return ''
  }
})

const batchOutcomeClass = computed(() => {
  switch (batchRun.value?.status) {
    case 'completed':
      return 'admin-success'
    case 'completed_with_errors':
      return 'admin-hint--warn'
    case 'failed':
      return 'admin-error'
    default:
      return ''
  }
})

function stopBatchPolling() {
  if (batchPollTimer !== null) {
    clearTimeout(batchPollTimer)
    batchPollTimer = null
  }
}

function scheduleBatchPolling() {
  stopBatchPolling()
  batchPollTimer = setTimeout(() => {
    batchPollTimer = null
    pollBatchStatus()
  }, 2000)
}

async function loadBatchStatus() {
  if (!batchTopic.value) return
  const topicID = batchTopic.value.id
  batchLoading.value = true
  batchError.value = ''
  try {
    const data = await api(`/admin/topics/${topicID}/theory/subtopics/status`)
    if (!batchTopic.value || batchTopic.value.id !== topicID) return
    batchStatus.value = data
    if (data.run && data.run.status === 'running') {
      batchRun.value = data.run
      batchShowProgress.value = true
      scheduleBatchPolling()
    } else if (!batchShowProgress.value) {
      batchRun.value = null
    }
  } catch (err) {
    if (!batchTopic.value || batchTopic.value.id !== topicID) return
    batchError.value = err.message
  } finally {
    if (batchTopic.value && batchTopic.value.id === topicID) {
      batchLoading.value = false
    }
  }
}

async function pollBatchStatus() {
  if (!batchTopic.value) return
  const topicID = batchTopic.value.id
  try {
    const data = await api(`/admin/topics/${topicID}/theory/subtopics/status`)
    if (!batchTopic.value || batchTopic.value.id !== topicID) return
    batchStatus.value = data
    batchError.value = ''
    if (data.run) {
      batchRun.value = data.run
      if (data.run.status === 'running') {
        scheduleBatchPolling()
      } else {
        stopBatchPolling()
        await load()
      }
    } else {
      stopBatchPolling()
      await load()
    }
  } catch (err) {
    if (!batchTopic.value || batchTopic.value.id !== topicID) return
    stopBatchPolling()
    batchError.value = err.message
  }
}

async function openSubtopicsTheory(topic) {
  batchTopic.value = topic
  batchLoading.value = false
  batchError.value = ''
  batchStatus.value = null
  batchRun.value = null
  batchShowProgress.value = false
  batchStarting.value = false
  batchConfirmRegenerate.value = false
  await nextTick()
  batchDialog.value?.showModal()
  await loadBatchStatus()
}

function askSubtopicsRegeneration() {
  if (!batchCanRegenerate.value || batchStarting.value || batchLoading.value) return
  batchError.value = ''
  batchConfirmRegenerate.value = true
}

function cancelSubtopicsRegeneration() {
  if (batchStarting.value) return
  batchConfirmRegenerate.value = false
}

async function startSubtopicsTheory(regenerate = false) {
  if (!batchTopic.value || batchStarting.value) return
  const topicID = batchTopic.value.id
  batchStarting.value = true
  batchError.value = ''
  try {
    const options = { method: 'POST' }
    if (regenerate) options.body = JSON.stringify({ regenerate: true })
    const run = await api(`/admin/topics/${topicID}/theory/subtopics/start`, options)
    if (!batchTopic.value || batchTopic.value.id !== topicID) return
    batchConfirmRegenerate.value = false
    batchRun.value = run
    batchShowProgress.value = true
    stopBatchPolling()
    if (run.status === 'running') {
      scheduleBatchPolling()
    } else {
      await load()
    }
  } catch (err) {
    if (!batchTopic.value || batchTopic.value.id !== topicID) return
    batchError.value = err.message
  } finally {
    if (batchTopic.value && batchTopic.value.id === topicID) {
      batchStarting.value = false
    }
  }
}

async function confirmSubtopicsRegeneration() {
  await startSubtopicsTheory(true)
}

async function retryBatch() {
  batchError.value = ''
  if (batchShowProgress.value) {
    await pollBatchStatus()
  } else {
    await loadBatchStatus()
  }
}

function resetBatchDialog() {
  stopBatchPolling()
  batchTopic.value = null
  batchLoading.value = false
  batchError.value = ''
  batchStatus.value = null
  batchRun.value = null
  batchShowProgress.value = false
  batchStarting.value = false
  batchConfirmRegenerate.value = false
}

function closeBatchDialog() {
  batchDialog.value?.close()
  resetBatchDialog()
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
    notice.value = `Подтемы сохранены: создано ${data.created}, обновлено ${data.updated}, удалено ${data.deleted}, освобождено привязок КИМ ${data.released_kim_links}, КЭС ${data.released_kes_links}.`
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

const importanceLabels = { high: 'высокая', medium: 'средняя', low: 'вспомогательная' }

// Структурированные поля рубрикатора: ключи и подписи сверены с
// docs/spec_dop_fields_of_topics.md и internal/content/validation.go.
const structuredFieldGroups = [
  {
    key: 'content',
    title: 'Содержание',
    entries: [
      { key: 'concepts', label: 'Понятия', kind: 'list' },
      { key: 'skills', label: 'Навыки', kind: 'list' },
      { key: 'knowledge', label: 'Знания', kind: 'list' },
      { key: 'boundaries', label: 'Границы содержания', kind: 'list' },
    ],
  },
  {
    key: 'learning_outcomes',
    title: 'Ожидаемые результаты',
    entries: [
      { key: 'knowledge', label: 'Знания', kind: 'list' },
      { key: 'skills', label: 'Умения', kind: 'list' },
      { key: 'competencies', label: 'Компетенции', kind: 'list' },
    ],
  },
  {
    key: 'oge_significance',
    title: 'Значимость для ОГЭ',
    entries: [
      { key: 'importance', label: 'Значимость', kind: 'enum', map: importanceLabels },
      { key: 'description', label: 'Обоснование', kind: 'text' },
      { key: 'exam_usage', label: 'Применение на экзамене', kind: 'list' },
      { key: 'prerequisite', label: 'Необходимая предпосылка', kind: 'bool' },
    ],
  },
  {
    key: 'oge_relevance',
    title: 'Связь с ОГЭ',
    entries: [
      { key: 'relevance', label: 'Релевантность', kind: 'enum', map: importanceLabels },
      { key: 'description', label: 'Обоснование', kind: 'text' },
      { key: 'related_content', label: 'Связанное содержание', kind: 'list' },
      { key: 'application', label: 'Области применения', kind: 'list' },
    ],
  },
  {
    key: 'methodological_recommendations',
    title: 'Методические рекомендации',
    entries: [
      { key: 'recommended_sequence', label: 'Рекомендуемая последовательность', kind: 'list' },
      { key: 'teaching_approach', label: 'Методические подходы', kind: 'list' },
      { key: 'common_difficulties', label: 'Типичные трудности', kind: 'list' },
      { key: 'revision_focus', label: 'Фокус повторения', kind: 'list' },
    ],
  },
]

const detailTopic = ref(null)
const detailDialog = ref(null)

const detailParents = computed(() => {
  const topic = detailTopic.value
  if (!topic) return []
  const byId = new Map(allItems.value.map((item) => [item.id, item]))
  const chain = []
  const seen = new Set([topic.id])
  let current = topic.parent_id ? byId.get(topic.parent_id) : null
  while (current && !seen.has(current.id)) {
    seen.add(current.id)
    chain.unshift(current)
    current = current.parent_id ? byId.get(current.parent_id) : null
  }
  return chain
})

const detailMainFields = computed(() => {
  const topic = detailTopic.value
  if (!topic) return []
  return [
    { key: 'order_index', label: 'Порядок', value: String(topic.order_index) },
    { key: 'description', label: 'Описание', value: topic.description || '' },
    { key: 'target_grade', label: 'Целевой класс', value: topic.target_grade == null ? '' : String(topic.target_grade) },
    { key: 'introduced_in_grade', label: 'Класс введения', value: topic.introduced_in_grade == null ? '' : String(topic.introduced_in_grade) },
    { key: 'recommended_grades', label: 'Рекомендуемые классы', value: Array.isArray(topic.recommended_grades) ? topic.recommended_grades.join(', ') : '' },
  ]
})

const detailSections = computed(() => {
  const topic = detailTopic.value
  if (!topic) return []
  return structuredFieldGroups.map((group) => {
    const raw = topic[group.key]
    const object = raw && typeof raw === 'object' && !Array.isArray(raw) ? raw : null
    const entries = group.entries.map((entry) => ({
      key: entry.key,
      label: entry.label,
      kind: entry.kind,
      map: entry.map,
      value: object ? object[entry.key] : undefined,
    }))
    if (object) {
      const known = new Set(group.entries.map((entry) => entry.key))
      for (const [key, value] of Object.entries(object)) {
        if (known.has(key)) continue
        entries.push({ key, label: key, kind: 'json', value })
      }
    } else if (raw !== null && raw !== undefined) {
      // Поле не объект: показываем как есть, чтобы данные не терялись.
      entries.push({ key: group.key, label: group.title, kind: 'json', value: raw })
    }
    return { key: group.key, title: group.title, entries }
  })
})

function isEmptyValue(value) {
  if (value === null || value === undefined) return true
  if (Array.isArray(value)) return value.length === 0
  if (typeof value === 'string') return value.trim() === ''
  return false
}

function entryMode(entry) {
  if (isEmptyValue(entry.value)) return 'empty'
  if (entry.kind === 'list' && Array.isArray(entry.value)) return 'list'
  if (entry.kind === 'json' || typeof entry.value === 'object') return 'json'
  return 'text'
}

function formatEntryValue(entry) {
  const value = entry.value
  if (entry.kind === 'enum') return entry.map[value] || String(value)
  if (entry.kind === 'bool') return value ? 'да' : 'нет'
  if (typeof value === 'object') return JSON.stringify(value, null, 2)
  return String(value)
}

function openDetails(row) {
  detailTopic.value = row
  nextTick(() => detailDialog.value?.showModal())
}

function closeDetails() {
  detailDialog.value?.close()
  detailTopic.value = null
}

const FILTER_KEY = 'admin-topics-filter'

// Восстановление фильтра не должно считаться выбором пользователя: иначе
// watcher перезапишет сохранённую родительскую тему пустым значением.
let filterRestoring = false

function rememberedFilter() {
  try {
    const saved = JSON.parse(localStorage.getItem(FILTER_KEY) || '{}')
    return { exam_id: saved.exam_id || '', parent_id: saved.parent_id || '' }
  } catch (err) {
    // Недоступное или повреждённое хранилище не должно мешать фильтру.
    return { exam_id: '', parent_id: '' }
  }
}

function rememberFilter() {
  try {
    localStorage.setItem(
      FILTER_KEY,
      JSON.stringify({ exam_id: filter.exam_id, parent_id: filter.parent_id }),
    )
  } catch (err) {
    // Запоминание фильтра не должно ломать страницу.
  }
}

function applyRouteQuery() {
  const saved = rememberedFilter()
  // Ссылка с явным треком важнее запомненного значения. Родительскую тему
  // восстанавливаем только вместе с её треком.
  filterRestoring = true
  filter.exam_id = route.query.exam_id ? String(route.query.exam_id) : saved.exam_id
  filter.parent_id = saved.exam_id === filter.exam_id ? saved.parent_id : ''
  // Watcher'ы отрабатывают до рендера, поэтому флаг снимаем в nextTick.
  nextTick(() => {
    filterRestoring = false
  })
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

onBeforeUnmount(() => {
  stopBatchPolling()
})
</script>

<template>
  <h2>Темы</h2>
  <ErrorToast :message="actionError" :details="actionDetails" @close="actionError = ''; actionDetails = []" />
  <ErrorToast
    :message="notice"
    role="status"
    variant="success"
    :duration="10000"
    @close="notice = ''"
  />
  <p v-if="error" class="admin-error">{{ error }}</p>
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
        <option v-for="topic in filterParentOptions" :key="topic.id" :value="topic.id">{{ topicOptionLabel(topic) }}</option>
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
        <option v-for="topic in formParentOptions" :key="topic.id" :value="topic.id">{{ topicOptionLabel(topic) }}</option>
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
  <div class="admin-table-scroll">
    <table>
      <thead>
        <tr><th>Порядок</th><th>Код</th><th>Название</th><th>Тип</th><th>Трек</th><th></th></tr>
      </thead>
      <tbody>
        <tr
          v-for="row in rows"
          :key="row.id"
          :class="{ 'admin-row--section': row.node_type === 'section' }"
        >
          <td>{{ row.order_index }}</td>
          <td :style="{ paddingLeft: row.depth * 1.5 + 'rem' }">{{ row.code }}</td>
          <td
            :class="{ 'admin-title--topic': row.node_type === 'topic' }"
            :style="{ paddingLeft: row.depth * 1.5 + 'rem' }"
          >
            <span v-if="row.depth > 0">└ </span>{{ row.title }}
          </td>
          <td>{{ nodeTypeLabel(row.node_type) }}</td>
          <td>{{ examTitles[row.exam_id] || row.exam_id }}</td>
          <td>
            <div class="admin-actions admin-actions--nowrap">
              <button class="secondary" @click="openDetails(row)">Подробнее</button>
              <button
                v-if="row.node_type === 'topic'"
                :disabled="!promptFileFor(row)"
                :title="promptFileFor(row) ? '' : 'В треке не задан файл промпта'"
                @click="openSubtopics(row)"
              >Создать подтемы</button>
              <button
                v-if="isLeafTopic(row)"
                class="secondary"
                :class="theoryButtonClass(row)"
                :disabled="!!theoryUnavailableReason(row)"
                :title="theoryButtonTitle(row)"
                @click="openTheory(row)"
              >Сгенерировать теорию</button>
              <button
                v-if="isTopicWithSubtopics(row)"
                class="secondary"
                :class="batchTheoryButtonClass(row)"
                :disabled="!!batchTheoryUnavailableReason(row)"
                :title="batchTheoryButtonTitle(row)"
                @click="openSubtopicsTheory(row)"
              >Сгенерировать теорию подтем</button>
              <button class="secondary" @click="remove(row)">Удалить</button>
            </div>
            <small v-if="row.node_type === 'topic' && !promptFileFor(row)" class="admin-hint">
              Задайте файл промпта в разделе «Треки»
            </small>
            <small
              v-if="isLeafTopic(row) && theoryUnavailableReason(row)"
              class="admin-hint"
            >
              {{ theoryUnavailableReason(row) }}
            </small>
            <small
              v-if="isTopicWithSubtopics(row) && batchTheoryUnavailableReason(row)"
              class="admin-hint"
            >
              {{ batchTheoryUnavailableReason(row) }}
            </small>
          </td>
        </tr>
      </tbody>
    </table>
  </div>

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
        <p class="subtopics-dialog__warning" role="alert">
          Внимание: при сохранении все существующие подтемы этой темы будут удалены и заменены новыми.
        </p>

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

  <dialog ref="theoryDialog" class="review-dialog subtopics-dialog" @close="closeTheoryDialog">
    <article v-if="theoryTopic">
      <header class="review-work__head">
        <div>
          <h3>Генерация теории: {{ theoryTopic.title }}</h3>
          <p class="review-work__meta">
            Код {{ theoryTopic.code }} · класс: {{ resolvedTargetGrade(theoryTopic) ?? 'не задан' }} ·
            файл промпта: {{ theoryPromptFile || 'не задан' }}
          </p>
        </div>
        <button
          type="button"
          class="review-dialog__close"
          aria-label="Закрыть"
          :disabled="theoryBusy"
          @click="closeTheoryDialog"
        >×</button>
      </header>

      <div class="subtopics-dialog__body">
        <p class="subtopics-dialog__warning">
          Текст не сохраняется автоматически: после вставки в редактор проверьте его и создайте версию штатным действием.
        </p>

        <div aria-live="polite">
          <p v-if="theoryProgress" class="subtopics-dialog__status" aria-busy="true">{{ theoryProgress }}</p>
          <p v-else-if="theoryError" class="admin-error subtopics-dialog__status" role="alert">{{ theoryError }}</p>
          <p v-else-if="theorySuccess" class="subtopics-dialog__status" role="status">{{ theorySuccess }}</p>
          <p v-else-if="!theoryPromptText" class="admin-hint subtopics-dialog__status">Промпт ещё не загружен.</p>
        </div>

        <div v-if="theoryFieldError('target_grade')" class="admin-error subtopics-dialog__status" role="alert">
          Целевой класс: {{ theoryFieldError('target_grade') }}
        </div>
        <div v-if="theoryFieldError('theory_prompt_file')" class="admin-error subtopics-dialog__status" role="alert">
          Файл промпта теории: {{ theoryFieldError('theory_prompt_file') }}
        </div>

        <div class="subtopics-dialog__grid">
          <section class="subtopics-dialog__pane">
            <label>
              Промпт (только для чтения)
              <textarea :value="theoryPromptText" readonly></textarea>
            </label>
            <div v-if="theoryFieldError('prompt')" class="admin-error">{{ theoryFieldError('prompt') }}</div>
          </section>

          <section class="subtopics-dialog__pane">
            <label>
              Ответ модели (текст теории, можно редактировать)
              <textarea
                v-model="theoryAnswerText"
                :readonly="theoryBusy"
                :aria-invalid="theoryFieldError('answer') ? 'true' : 'false'"
              ></textarea>
            </label>
            <div v-if="theoryFieldError('answer')" class="admin-error">{{ theoryFieldError('answer') }}</div>
            <p v-if="!theoryBusy && !theoryAnswerText.trim()" class="admin-hint">
              Ответ модели ещё не получен.
            </p>
            <p v-else-if="theoryBusy && theoryAnswerText.trim()" class="admin-hint">
              Идёт запрос к модели: дождитесь ответа перед редактированием.
            </p>
          </section>
        </div>
      </div>

      <footer class="review-dialog__footer">
        <div class="admin-actions">
          <button type="button" :disabled="theoryBusy || !theoryPromptText" @click="generateTheory">
            {{ theoryBusy ? 'Подождите...' : 'Отправить в модель' }}
          </button>
          <button type="button" :disabled="theoryBusy || !theoryAnswerText.trim()" @click="insertTheory">
            Вставить в редактор
          </button>
        </div>
        <button type="button" class="secondary" :disabled="theoryBusy" @click="closeTheoryDialog">
          Отмена
        </button>
      </footer>
    </article>
  </dialog>

  <dialog ref="batchDialog" class="review-dialog theory-batch-dialog" @close="resetBatchDialog">
    <article v-if="batchTopic">
      <header class="review-work__head">
        <div>
          <h3>Генерация теории подтем: {{ batchTopic.title }}</h3>
          <p class="review-work__meta">
            Код {{ batchTopic.code }} · файл промпта: {{ theoryPromptFileFor(batchTopic) || 'не задан' }}
          </p>
        </div>
        <button type="button" class="review-dialog__close" aria-label="Закрыть" @click="closeBatchDialog">×</button>
      </header>

      <div class="subtopics-dialog__body">
        <div v-if="batchLoading" class="subtopics-dialog__status" aria-live="polite">
          <p aria-busy="true">Загрузка состояния подтем...</p>
        </div>

        <div v-else-if="batchError" class="subtopics-dialog__status" role="alert">
          <p class="admin-error">{{ batchError }}</p>
          <button type="button" class="secondary" @click="retryBatch">Повторить</button>
        </div>

        <template v-else-if="batchShowProgress && batchRun">
          <p class="theory-batch-summary">
            <span>Обработано {{ batchProcessedCount }} из {{ batchRun.counts.total }}</span>
            <span>Черновиков: {{ batchRun.counts.done }}</span>
            <span>Пропущено: {{ batchRun.counts.skipped }}</span>
            <span>Ошибок: {{ batchRun.counts.errors }}</span>
          </p>
          <p
            v-if="batchRun.status === 'running'"
            class="admin-hint subtopics-dialog__status"
            aria-busy="true"
          >
            Идёт генерация теорий подтем. Окно можно закрыть — генерация продолжится на сервере.
          </p>
          <p
            v-else
            class="subtopics-dialog__status"
            :class="batchOutcomeClass"
            role="status"
          >
            {{ batchOutcome }}
          </p>
          <ul class="theory-batch-list">
            <li
              v-for="item in batchRun.items"
              :key="item.topic_id"
              class="theory-batch-item"
              :class="`theory-batch-item--${item.status}`"
            >
              <span class="theory-batch-item__title">{{ item.title }}</span>
              <span class="theory-batch-item__meta">{{ item.code }}</span>
              <span class="theory-batch-item__state">
                {{ batchItemStatusLabels[item.status] || item.status }}
              </span>
              <span v-if="item.error" class="admin-error theory-batch-item__error" role="alert">
                {{ item.error }}
              </span>
            </li>
          </ul>
        </template>

        <template v-else-if="batchConfirmRegenerate">
          <p class="subtopics-dialog__warning" role="alert">
            Существующие черновики подтем будут перезаписаны новым текстом модели. Опубликованные версии не изменятся.
          </p>
          <p class="admin-hint subtopics-dialog__status">
            Перегенерация последовательно обработает все подтемы крупной темы: {{ batchSummary.total }}.
          </p>
        </template>

        <template v-else-if="batchStatus">
          <p class="theory-batch-summary">
            <span>Всего подтем: {{ batchStatus.summary.total }}</span>
            <span>Уже с теорией: {{ batchStatus.summary.with_theory }}</span>
            <span>К генерации: {{ batchStatus.summary.without_theory }}</span>
          </p>
          <p
            v-if="batchStatus.summary.total === 0"
            class="admin-hint subtopics-dialog__status"
            role="status"
          >
            У крупной темы нет подтем — сначала создайте подтемы.
          </p>
          <p
            v-else-if="batchStatus.summary.without_theory === 0"
            class="admin-hint subtopics-dialog__status"
            role="status"
          >
            Генерировать новые черновики нечего: у всех подтем уже есть теория. Можно запустить перегенерацию.
          </p>
          <p v-else class="admin-hint subtopics-dialog__status">
            Будет сгенерирована черновая версия теории для подтем без теории. Уже заполненные подтемы будут пропущены.
          </p>
          <ul v-if="batchStatus.subtopics.length" class="theory-batch-list">
            <li
              v-for="item in batchStatus.subtopics"
              :key="item.topic_id"
              class="theory-batch-item"
              :class="{ 'theory-batch-item--skipped': item.has_theory }"
            >
              <span class="theory-batch-item__title">{{ item.title }}</span>
              <span class="theory-batch-item__meta">{{ item.code }}</span>
              <span class="theory-batch-item__state">
                {{ item.has_theory ? 'уже есть теория' : 'будет создана' }}
              </span>
            </li>
          </ul>
        </template>
      </div>

      <footer class="review-dialog__footer">
        <div class="admin-actions">
          <template v-if="batchShowProgress && batchRun">
            <button
              v-if="batchCanRetry"
              type="button"
              :disabled="batchStarting || batchLoading"
              @click="startSubtopicsTheory(false)"
            >
              {{ batchStarting ? 'Запуск...' : 'Запустить оставшиеся' }}
            </button>
          </template>
          <template v-else-if="batchConfirmRegenerate">
            <button
              type="button"
              :disabled="batchStarting"
              @click="confirmSubtopicsRegeneration"
            >
              {{ batchStarting ? 'Запуск...' : 'Подтвердить перегенерацию' }}
            </button>
            <button
              type="button"
              class="secondary"
              :disabled="batchStarting"
              @click="cancelSubtopicsRegeneration"
            >
              Назад
            </button>
          </template>
          <template v-else>
            <button
              type="button"
              :disabled="batchStartDisabled"
              @click="startSubtopicsTheory(false)"
            >
              {{ batchStarting ? 'Запуск...' : 'Запустить генерацию' }}
            </button>
            <button
              v-if="batchCanRegenerate"
              type="button"
              :disabled="batchStarting || batchLoading"
              @click="askSubtopicsRegeneration"
            >
              {{ batchStarting ? 'Запуск...' : 'Запустить перегенерацию' }}
            </button>
          </template>
        </div>
        <button type="button" class="secondary" @click="closeBatchDialog">Закрыть</button>
      </footer>
    </article>
  </dialog>

  <dialog ref="detailDialog" class="review-dialog topic-card" @close="closeDetails">
    <article v-if="detailTopic">
      <header class="review-work__head">
        <div>
          <h3>{{ detailTopic.title }}</h3>
          <p class="review-work__meta">
            Код {{ detailTopic.code }} · {{ nodeTypeLabel(detailTopic.node_type) }} · {{ examTitles[detailTopic.exam_id] || detailTopic.exam_id }}
          </p>
          <p v-if="detailParents.length" class="review-work__meta">
            Родители: {{ detailParents.map((parent) => parent.title).join(' → ') }}
          </p>
          <p v-else class="review-work__meta">Корневой узел</p>
        </div>
        <button type="button" class="review-dialog__close" aria-label="Закрыть" @click="closeDetails">×</button>
      </header>

      <div class="topic-card__body">
        <section class="topic-card__section">
          <h4>Основные поля</h4>
          <dl class="topic-card__fields">
            <div v-for="field in detailMainFields" :key="field.key" class="topic-card__field">
              <dt>{{ field.label }}</dt>
              <dd>
                <span v-if="isEmptyValue(field.value)" class="topic-card__empty">не заполнено</span>
                <span v-else>{{ field.value }}</span>
              </dd>
            </div>
          </dl>
        </section>

        <section v-for="section in detailSections" :key="section.key" class="topic-card__section">
          <h4>{{ section.title }}</h4>
          <dl class="topic-card__fields">
            <div v-for="entry in section.entries" :key="entry.key" class="topic-card__field">
              <dt>{{ entry.label }}</dt>
              <dd>
                <span v-if="entryMode(entry) === 'empty'" class="topic-card__empty">не заполнено</span>
                <ul v-else-if="entryMode(entry) === 'list'">
                  <li v-for="(item, index) in entry.value" :key="index">{{ item }}</li>
                </ul>
                <pre v-else-if="entryMode(entry) === 'json'" class="topic-card__json">{{ formatEntryValue(entry) }}</pre>
                <span v-else>{{ formatEntryValue(entry) }}</span>
              </dd>
            </div>
          </dl>
        </section>
      </div>

      <footer class="review-dialog__footer">
        <button type="button" class="secondary" @click="closeDetails">Отмена</button>
      </footer>
    </article>
  </dialog>
</template>