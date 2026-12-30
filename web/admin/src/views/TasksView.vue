<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import Editor from '../components/Editor.vue'
import ErrorToast from '../components/ErrorToast.vue'
import MarkdownView from '../components/MarkdownView.vue'
import SolutionIllustrations from '../components/SolutionIllustrations.vue'
import ToolIcon from '../components/ToolIcon.vue'
import { kimNumberLabel } from '../labels'
import { loadAllTopics, topicOptionLabel } from '../topics'

const route = useRoute()
const router = useRouter()

const pageSizes = [10, 20, 50, 100]

function normalizePage(value) {
  const page = Number.parseInt(value, 10)
  return Number.isFinite(page) && page >= 1 ? page : 1
}

function normalizePageSize(value) {
  const size = Number.parseInt(value, 10)
  return pageSizes.includes(size) ? size : 20
}

const items = ref([])
const examYears = ref([])
const kimNumbers = ref([])
const topics = ref([])
const exams = ref([])
const error = ref('')
const listError = ref('')
const loading = ref(false)
const actionError = ref('')
const actionDetails = ref([])
const copiedTaskId = ref('')
let copiedTaskTimer = null
const formError = ref('')
const editingId = ref('')
const requestedTaskId = ref('')
const openedTaskId = ref('')
const editorOpen = ref(false)
const dialog = ref(null)
const formSnapshot = ref('')
const importText = ref('')
const uploadFile = ref(null)
const uploadTaskId = ref('')
const uploadAlt = ref('')
const uploadError = ref('')
const uploadedAttachment = ref(null)
const editorUploads = reactive({ statement: false, reference: false })
const optionUploads = reactive({})
const optionErrors = reactive({})
const optionInputs = new Map()
const pendingImageDeletes = ref([])
const ALLOWED_IMAGE_TYPES = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])
const MAX_IMAGE_BYTES = 5 * 1024 * 1024
const optionImagePattern = /!\[([^\]]*)\]\(([^)\s]+)\)/g
const total = ref(0)
const filter = reactive({
  id: '',
  exam_year_id: '',
  kim_number_id: '',
  topic_id: '',
  status: '',
  query: '',
  incomplete: false,
  page: 1,
  page_size: 20
})
const form = reactive({
  exam_year_id: '',
  kim_number_id: '',
  topic_id: '',
  difficulty: 'easy',
  statement_md: '',
  answer_display: '1',
  reference_solution_md: '',
  source: 'seed',
  source_ref: '',
  status: 'draft',
  options: []
})
const formAnswerTypeChoice = ref('short')
const formFilterMode = ref('reset')
const formAutoClearHint = ref('')
const reassignDialog = ref(null)
const reassign = reactive({
  exam_year_id: '',
  kim_number_id: '',
  topic_id: '',
  status: '',
  query: '',
  target_topic_id: ''
})
const reassignBusy = ref(false)
const reassignError = ref('')
const reassignResult = ref(null)
const topicDialog = ref(null)
const topicTask = ref(null)
const topicSuggestion = ref(null)
const topicBusy = ref(false)
const topicAccepting = ref(false)
const topicError = ref('')
const formTopicBusy = ref(false)
const formTopicError = ref('')
const formTopicHint = ref('')
const formTopicKimDescription = ref('')
let formTopicRequestSeq = 0
const topicKimDescription = computed(() => {
  const number = kimNumbers.value.find((item) => item.id === topicTask.value?.kim_number_id)
  return (number?.description || '').trim()
})
const solutionGenerating = ref(false)
const solutionError = ref('')
const solutionHint = ref('')
const pendingSolution = ref(null)
const solutionIllustrationsBusy = ref(false)
const solutionIllustrationsRef = ref(null)
let solutionRequestSeq = 0

const aiFillDialog = ref(null)
const aiFillStats = ref(null)
const aiFillLoading = ref(false)
const aiFillError = ref('')
const aiFillLimit = ref('')
const aiFillStarting = ref(false)
const aiFillAborting = ref(false)
const aiFillRun = ref(null)
const aiFillLog = ref([])
const aiFillLastSeq = ref(0)
const aiFillLogRef = ref(null)
let aiFillPollTimer = null
let aiFillRequestSeq = 0

const historyItems = ref([])
const historyNextCursor = ref(null)
const historyLoading = ref(false)
const historyLoadingMore = ref(false)
const historyError = ref('')
const historyExpanded = reactive(new Set())
let historyRequestSeq = 0
const historyLongValueLimit = 280

const historyActionLabels = {
  update: 'Изменено',
  publish: 'Опубликовано',
  archive: 'В архиве',
  draft: 'Черновик',
  topic_accept: 'Тема принята',
  topic_reassign: 'Тема переназначена',
  ai_fill: 'AI заполнение'
}

const aiFillStepLabels = {
  topic: 'Определение темы',
  solution: 'Генерация решения',
  illustrations: 'Рисунки решения',
  task: 'Обработка задания'
}

const historyRoleLabels = {
  methodist: 'Методист',
  admin: 'Администратор',
  student: 'Ученик',
  parent: 'Родитель'
}

const statusLabels = {
  draft: 'Черновик',
  published: 'Опубликовано',
  archived: 'Архив'
}

const statusOrder = ['draft', 'published', 'archived']

const statusEndpoints = {
  draft: 'draft',
  published: 'publish',
  archived: 'archive'
}

function nextStatus(status) {
  const index = statusOrder.indexOf(status)
  if (index === -1) return statusOrder[0]
  return statusOrder[(index + 1) % statusOrder.length]
}

function nextStatusLabel() {
  return statusLabels[nextStatus(form.status)]
}

function cycleStatus() {
  form.status = nextStatus(form.status)
}

const examTitles = computed(() => {
  const map = {}
  for (const exam of exams.value) map[exam.id] = exam.title
  return map
})

const examYearLabels = computed(() => {
  const map = {}
  for (const year of examYears.value) {
    const title = examTitles.value[year.exam_id]
    map[year.id] = title ? `${title} — ${year.year}` : String(year.year)
  }
  return map
})

const kimNumberLabels = computed(() => {
  const map = {}
  for (const number of kimNumbers.value) {
    map[number.id] = kimNumberLabel(number)
  }
  return map
})

const topicLabels = computed(() => {
  const map = {}
  for (const topic of topics.value) {
    map[topic.id] = `${topic.code}. ${topic.title}`
  }
  return map
})

const topicShortLabels = computed(() => {
  const map = {}
  for (const topic of topics.value) {
    map[topic.id] = shortenWords(`${topic.code}. ${topic.title}`, 5)
  }
  return map
})

const kimNumberNumbers = computed(() => {
  const map = {}
  for (const number of kimNumbers.value) {
    map[number.id] = number.number
  }
  return map
})

const aiFillStatsRows = computed(() => {
  const stats = aiFillStats.value || {}
  return [
    { key: 'topic_missing', label: 'Не определена тема', value: stats.topic_missing ?? 0 },
    { key: 'solution_missing', label: 'Не сгенерировано решение', value: stats.solution_missing ?? 0 },
    { key: 'answer_missing', label: 'Не указан ответ', value: stats.answer_missing ?? 0 },
    { key: 'illustrations_missing', label: 'Не сгенерированы рисунки', value: stats.illustrations_missing ?? 0 },
    { key: 'all', label: 'Все вместе', value: stats.all ?? 0 }
  ]
})

const aiFillAvailable = computed(() => Number(aiFillStats.value?.all || 0))

const aiFillRunning = computed(() => aiFillRun.value?.status === 'running')

const aiFillLimitValidation = computed(() => {
  if (!aiFillStats.value || aiFillAvailable.value === 0) return ''
  const raw = String(aiFillLimit.value ?? '').trim()
  if (!/^[1-9]\d*$/.test(raw)) return 'Введите целое положительное число.'
  const value = Number(raw)
  if (!Number.isSafeInteger(value) || value > aiFillAvailable.value) {
    return `Можно обработать не больше ${aiFillAvailable.value} неполных заданий.`
  }
  return ''
})

const aiFillStartReason = computed(() => {
  if (aiFillLoading.value) return 'Дождитесь загрузки статистики.'
  if (!aiFillStats.value) return 'Статистика ещё не загружена.'
  if (aiFillAvailable.value === 0) return 'Под текущими фильтрами нет неполных черновиков.'
  if (aiFillRunning.value) return 'Запуск уже идёт: дождитесь завершения или прервите пакет.'
  if (aiFillLimitValidation.value) return aiFillLimitValidation.value
  return ''
})

const aiFillStartDisabled = computed(
  () =>
    aiFillLoading.value ||
    aiFillStarting.value ||
    !aiFillStats.value ||
    aiFillAvailable.value === 0 ||
    aiFillRunning.value ||
    !!aiFillLimitValidation.value,
)

const aiFillStatusText = computed(() => {
  const run = aiFillRun.value
  if (!run) return ''
  switch (run.status) {
    case 'running':
      return 'Идёт обработка заданий...'
    case 'completed':
      return `Завершено: обработано ${run.counts.processed} из ${run.limit}, успешно ${run.counts.succeeded}, ошибок ${run.counts.failed}, пропущено ${run.counts.skipped}.`
    case 'aborted':
      return `Пакет прерван: ${run.error || 'прервано пользователем'}. Уже сохранённые шаги остались.`
    case 'failed':
      return `Пакет остановлен из-за системной ошибки: ${run.error || 'неизвестная ошибка'}.`
    default:
      return ''
  }
})

const aiFillOutcomeClass = computed(() => {
  switch (aiFillRun.value?.status) {
    case 'completed':
      return 'admin-success'
    case 'aborted':
      return 'admin-hint--warn'
    case 'failed':
      return 'admin-error'
    default:
      return ''
  }
})

// Обрезает подпись до пяти слов: полное название остаётся в подсказке.
function shortenWords(text, limit) {
  const words = (text || '').split(/\s+/).filter((word) => word !== '')
  if (words.length <= limit) return words.join(' ')

  return `${words.slice(0, limit).join(' ')}…`
}

const filterKimNumbers = computed(() => {
  if (!filter.exam_year_id) return kimNumbers.value
  return kimNumbers.value.filter((number) => number.exam_year_id === filter.exam_year_id)
})

const filterTopics = computed(() => {
  if (!filter.exam_year_id) {
    return filter.topic_id ? topics.value.filter((topic) => topic.id === filter.topic_id) : []
  }
  const year = examYears.value.find((item) => item.id === filter.exam_year_id)
  if (!year) return []
  return topics.value.filter((topic) => topic.exam_id === year.exam_id)
})

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / filter.page_size)))

const pageItems = computed(() => {
  const last = totalPages.value
  const current = Math.min(Math.max(1, filter.page), last)
  const wanted = new Set([1, last, current - 1, current, current + 1])
  const pages = [...wanted].filter((page) => page >= 1 && page <= last).sort((a, b) => a - b)
  const result = []
  let previous = 0
  for (const page of pages) {
    if (previous && page - previous > 1) result.push('…')
    result.push(page)
    previous = page
  }
  return result
})

const answerTypeLabels = {
  short: 'Краткий ответ',
  extended: 'Развёрнутый ответ'
}

function normalizeAnswerType(value) {
  return value === 'extended' ? 'extended' : 'short'
}

// Индексы связей из раздела «Номера КИМ»: одна и та же запись kim_topics
// используется для фильтрации в обоих направлениях.
const kimTopicLinkIndex = computed(() => {
  const index = new Map()
  for (const number of kimNumbers.value) {
    index.set(number.id, new Set((number.topic_links || []).map((link) => link.topic_id)))
  }
  return index
})

const topicKimLinkIndex = computed(() => {
  const index = new Map()
  for (const number of kimNumbers.value) {
    for (const link of number.topic_links || []) {
      let set = index.get(link.topic_id)
      if (!set) {
        set = new Set()
        index.set(link.topic_id, set)
      }
      set.add(number.id)
    }
  }
  return index
})

const formKimNumbers = computed(() =>
  kimNumbers.value.filter(
    (number) =>
      number.exam_year_id === form.exam_year_id &&
      normalizeAnswerType(number.answer_type) === formAnswerTypeChoice.value,
  ),
)

const formKimOptions = computed(() => {
  if (formFilterMode.value !== 'topic-kim' || !form.topic_id) return formKimNumbers.value
  const linked = topicKimLinkIndex.value.get(form.topic_id) || new Set()
  return formKimNumbers.value.filter((number) => linked.has(number.id))
})

const formKimNumbersEmptyHint = computed(() => {
  if (!form.exam_year_id) return 'Выберите учебный год, чтобы увидеть номера КИМ.'
  if (!formKimNumbers.value.length) {
    return `В выбранном году нет номеров КИМ с типом «${answerTypeLabels[formAnswerTypeChoice.value]}». Создайте номер в разделе «Номера КИМ» или выберите другой тип ответа.`
  }
  if (formFilterMode.value === 'topic-kim' && form.topic_id && !formKimOptions.value.length) {
    return 'У выбранной темы нет связанных номеров КИМ для выбранного года и типа ответа.'
  }
  return ''
})

// Ожидаемый тип ответа при определении темы задаёт выбор формы.
const formDetermineAnswerTypeCode = computed(() => formAnswerTypeChoice.value)

const formDetermineAnswerTypeLabel = computed(
  () => answerTypeLabels[formDetermineAnswerTypeCode.value] || formDetermineAnswerTypeCode.value,
)

const shortKinds = ['number', 'text', 'digits', 'interval', 'choice']
const acceptedKinds = ['number', 'text', 'digits', 'interval']

const kindLabels = {
  number: 'Число (number)',
  text: 'Текст (text)',
  digits: 'Цифры (digits)',
  interval: 'Промежуток (interval)',
  choice: 'Выбор варианта (choice)',
  extended: 'Развёрнутый ответ (extended)'
}

// Короткие подписи для таблицы: код типа там лишний, он виден в диалоге.
const kindShortLabels = {
  number: 'Число',
  text: 'Текст',
  digits: 'Цифры',
  interval: 'Промежуток',
  choice: 'Выбор варианта',
  extended: 'Развёрнутый'
}

const knownFieldKeys = new Set([
  'kind',
  'accepted',
  'option_ids',
  'tolerance',
  'units',
  'case_sensitive',
  'ignore_yo',
  'ignore_hyphen',
  'length',
  'order_matters'
])

const answerSpec = reactive({
  kind: 'number',
  accepted: ['1'],
  units: [],
  toleranceEnabled: false,
  toleranceType: 'absolute',
  toleranceValue: '',
  case_sensitive: false,
  ignore_yo: false,
  ignore_hyphen: false,
  length: '',
  order_matters: true
})

const unknownKeys = ref({})

const kindOptions = computed(() => {
  const options = formAnswerTypeChoice.value === 'extended' ? ['extended'] : [...shortKinds]
  if (answerSpec.kind && !options.includes(answerSpec.kind)) {
    options.push(answerSpec.kind)
  }
  return options
})

const kindSelectDisabled = computed(
  () => !form.kim_number_id || (formAnswerTypeChoice.value === 'extended' && answerSpec.kind === 'extended'),
)

const unknownKeyList = computed(() => Object.keys(unknownKeys.value))

const showOptions = computed(
  () => answerSpec.kind === 'choice' || (answerSpec.kind === '' && form.options.length > 0),
)

const choiceAnswerError = computed(() => {
  if (answerSpec.kind !== 'choice') return ''
  if (form.options.length < 2) return 'Для типа «Выбор варианта» добавьте не менее двух вариантов ответа.'
  if (!form.options.some((option) => option.is_correct)) return 'Отметьте хотя бы один правильный вариант ответа.'
  return ''
})

const optionUploading = computed(() =>
  form.options.some((option) => (optionUploads[option.id] || 0) > 0),
)

const editorUploading = computed(
  () => editorUploads.statement || editorUploads.reference,
)

const formUploading = computed(() => editorUploading.value || optionUploading.value)

function onEditorUploading(source, value) {
  editorUploads[source] = value
}

function extractUnknownKeys(parsed) {
  const extra = {}
  for (const [key, value] of Object.entries(parsed)) {
    if (!knownFieldKeys.has(key)) extra[key] = value
  }
  return extra
}

function loadAnswerSpec(raw) {
  let parsed = {}
  if (raw && typeof raw === 'object') {
    parsed = raw
  } else if (typeof raw === 'string') {
    try {
      parsed = JSON.parse(raw)
    } catch {
      parsed = {}
    }
  }
  const parsedKind = typeof parsed.kind === 'string' ? parsed.kind.trim() : ''
  const knownKind = Object.prototype.hasOwnProperty.call(kindLabels, parsedKind)
  answerSpec.kind = parsedKind === ''
    ? ''
    : (knownKind ? parsedKind : (kindOptions.value[0] || 'number'))
  answerSpec.accepted =
    Array.isArray(parsed.accepted) && parsed.accepted.length
      ? parsed.accepted.map((item) => String(item))
      : ['']
  answerSpec.units = Array.isArray(parsed.units) ? parsed.units.map((item) => String(item)) : []
  answerSpec.case_sensitive = !!parsed.case_sensitive
  answerSpec.ignore_yo = !!parsed.ignore_yo
  answerSpec.ignore_hyphen = !!parsed.ignore_hyphen
  answerSpec.length = parsed.length != null ? String(parsed.length) : ''
  answerSpec.order_matters = parsed.order_matters !== false
  answerSpec.toleranceEnabled = parsed.tolerance != null
  answerSpec.toleranceType = parsed.tolerance?.type === 'relative' ? 'relative' : 'absolute'
  answerSpec.toleranceValue = parsed.tolerance?.value != null ? String(parsed.tolerance.value) : ''
  unknownKeys.value = extractUnknownKeys(parsed)
}

function resetAnswerSpec() {
  answerSpec.kind = kindOptions.value.includes('number')
    ? 'number'
    : (kindOptions.value[0] || 'number')
  answerSpec.accepted = ['1']
  answerSpec.units = []
  answerSpec.toleranceEnabled = false
  answerSpec.toleranceType = 'absolute'
  answerSpec.toleranceValue = ''
  answerSpec.case_sensitive = false
  answerSpec.ignore_yo = false
  answerSpec.ignore_hyphen = false
  answerSpec.length = ''
  answerSpec.order_matters = true
  unknownKeys.value = {}
}

function fillAcceptedFromDisplay(kind) {
  if (!acceptedKinds.includes(kind)) return
  if (cleanList(answerSpec.accepted).length > 0) return
  const display = (form.answer_display || '').trim()
  if (display) answerSpec.accepted = [display]
}

function onKindChange(event) {
  const next = event.target.value
  const hasChoiceOptions = answerSpec.kind === 'choice' || (answerSpec.kind === '' && form.options.length > 0)
  if (hasChoiceOptions && next !== 'choice') {
    if (!window.confirm('Переключение с типа «Выбор варианта» удалит варианты ответа. Продолжить?')) {
      event.target.value = answerSpec.kind
      return
    }
    form.options = []
  }
  answerSpec.kind = next
  fillAcceptedFromDisplay(next)
}

function cleanList(list) {
  return list.map((item) => item.trim()).filter((item) => item !== '')
}

function buildAnswerSpec() {
  if (!answerSpec.kind) {
    return { ...unknownKeys.value }
  }
  const result = { ...unknownKeys.value, kind: answerSpec.kind }
  switch (answerSpec.kind) {
    case 'number':
      result.accepted = cleanList(answerSpec.accepted)
      if (answerSpec.units.length) {
        result.units = cleanList(answerSpec.units)
      }
      if (answerSpec.toleranceEnabled) {
        result.tolerance = {
          type: answerSpec.toleranceType,
          value: Number(answerSpec.toleranceValue) || 0
        }
      }
      break
    case 'text':
      result.accepted = cleanList(answerSpec.accepted)
      result.case_sensitive = !!answerSpec.case_sensitive
      result.ignore_yo = !!answerSpec.ignore_yo
      result.ignore_hyphen = !!answerSpec.ignore_hyphen
      break
    case 'digits':
      result.accepted = cleanList(answerSpec.accepted)
      if (answerSpec.length !== '' && answerSpec.length !== null) {
        result.length = Number(answerSpec.length)
      }
      result.order_matters = !!answerSpec.order_matters
      break
    case 'interval':
      result.accepted = cleanList(answerSpec.accepted)
      break
    case 'choice':
      result.option_ids = form.options
        .filter((option) => option.is_correct)
        .map((option) => option.id)
      break
    default:
      break
  }
  return result
}

function onFormAnswerTypeChange(event) {
  const next = normalizeAnswerType(event.target.value)
  if (next === formAnswerTypeChoice.value) return
  const hasChoiceOptions = answerSpec.kind === 'choice' || (answerSpec.kind === '' && form.options.length > 0)
  if (hasChoiceOptions && next === 'extended') {
    if (!window.confirm('Переключение с типа «Выбор варианта» удалит варианты ответа. Продолжить?')) {
      event.target.value = formAnswerTypeChoice.value
      return
    }
    form.options = []
  }
  formAnswerTypeChoice.value = next
  form.kim_number_id = ''
  form.topic_id = ''
  formTopicRequestSeq += 1
  formTopicBusy.value = false
  formTopicError.value = ''
  formTopicHint.value = ''
  formTopicKimDescription.value = ''
  formAutoClearHint.value = ''
  if (next === 'extended') {
    answerSpec.kind = 'extended'
  } else if (!shortKinds.includes(answerSpec.kind)) {
    answerSpec.kind = 'number'
  }
  fillAcceptedFromDisplay(answerSpec.kind)
}

const formTopics = computed(() => {
  const year = examYears.value.find((item) => item.id === form.exam_year_id)
  if (!year) return []
  return topics.value.filter((topic) => topic.exam_id === year.exam_id && topic.node_type !== 'section')
})

const formTopicOptions = computed(() => {
  if (formFilterMode.value !== 'kim-topic' || !form.kim_number_id) return formTopics.value
  const linked = kimTopicLinkIndex.value.get(form.kim_number_id) || new Set()
  return formTopics.value.filter((topic) => linked.has(topic.id))
})

const formTopicFilterHint = computed(() => {
  if (formFilterMode.value !== 'kim-topic' || !form.kim_number_id) return ''
  if (formTopicOptions.value.length) return ''
  return 'У выбранного номера КИМ нет связанных тем.'
})

function isTopicLinkedToKim(kimID, topicID) {
  return !!kimTopicLinkIndex.value.get(kimID)?.has(topicID)
}

function isKimLinkedToTopic(topicID, kimID) {
  return !!topicKimLinkIndex.value.get(topicID)?.has(kimID)
}

// Очищает зависимое значение фильтрующего режима, если выбранная пара
// перестала быть связанной через раздел «Номера КИМ».
function applyTopicKimFilterCompatibility() {
  if (!form.kim_number_id || !form.topic_id) return
  if (formFilterMode.value === 'kim-topic') {
    if (!isTopicLinkedToKim(form.kim_number_id, form.topic_id)) {
      form.topic_id = ''
      formAutoClearHint.value = 'Тема сброшена: не связана с выбранным номером КИМ.'
    }
  } else if (formFilterMode.value === 'topic-kim') {
    if (!isKimLinkedToTopic(form.topic_id, form.kim_number_id)) {
      form.kim_number_id = ''
      formAutoClearHint.value = 'Номер КИМ сброшен: не связан с выбранной темой.'
    }
  }
}

function onFormKimChange(event) {
  form.kim_number_id = event.target.value
  formAutoClearHint.value = ''
  applyTopicKimFilterCompatibility()
}

function onFormTopicChange(event) {
  form.topic_id = event.target.value
  formAutoClearHint.value = ''
  applyTopicKimFilterCompatibility()
}

function onFormFilterModeChange(mode) {
  formFilterMode.value = mode
  formAutoClearHint.value = ''
  if (mode === 'reset') return
  applyTopicKimFilterCompatibility()
}

const formTopicIsSubtopic = computed(() => {
  const topic = topics.value.find((item) => item.id === form.topic_id)
  return topic?.node_type === 'subtopic'
})

const canDetermineFormTopic = computed(
  () => !!form.exam_year_id && !!(form.statement_md || '').trim(),
)

const solutionAvailability = computed(() => {
  if (!form.exam_year_id) return 'Выберите учебный год, чтобы сгенерировать решение.'
  if (!form.kim_number_id) return 'Выберите номер КИМ, чтобы сгенерировать решение.'
  if (!form.topic_id || !formTopicIsSubtopic.value) {
    return 'Выберите листовую тему задания (подтему), чтобы сгенерировать решение.'
  }
  if (!(form.statement_md || '').trim()) return 'Заполните условие задания, чтобы сгенерировать решение.'
  return ''
})

const canGenerateSolution = computed(() => !solutionAvailability.value)

const saveDisabled = computed(
  () =>
    formUploading.value ||
    solutionGenerating.value ||
    solutionIllustrationsBusy.value ||
    !!choiceAnswerError.value,
)

const reassignKimNumbers = computed(() => {
  if (!reassign.exam_year_id) return kimNumbers.value
  return kimNumbers.value.filter((number) => number.exam_year_id === reassign.exam_year_id)
})

const reassignTopics = computed(() => {
  const year = examYears.value.find((item) => item.id === reassign.exam_year_id)
  if (!year) return []
  return topics.value.filter((topic) => topic.exam_id === year.exam_id)
})

const reassignTargetTopics = computed(() => reassignTopics.value.filter((topic) => topic.node_type !== 'section'))

// Связи тем с номером КИМ подгружаются для выбранного номера, чтобы заранее
// предупредить о невозможности публикации, а не после неудачного сохранения.
const kimTopicLinks = reactive({ kimID: '', loaded: false, topicIDs: [] })

const topicNotLinkedToKim = computed(() => {
  if (!form.topic_id || !form.kim_number_id) return false
  if (kimTopicLinks.kimID !== form.kim_number_id || !kimTopicLinks.loaded) return false
  return !kimTopicLinks.topicIDs.includes(form.topic_id)
})

async function loadKimTopicLinks(kimID) {
  kimTopicLinks.kimID = kimID || ''
  kimTopicLinks.loaded = false
  kimTopicLinks.topicIDs = []
  if (!kimID) return
  try {
    const data = await api(`/admin/kim-numbers/${kimID}/topics`)
    if (kimTopicLinks.kimID !== kimID) return
    kimTopicLinks.topicIDs = (data.items || []).map((link) => link.topic_id)
    kimTopicLinks.loaded = true
  } catch {
    // Предупреждение необязательное: при ошибке просто не показываем его,
    // сохранение всё равно проверит связи на сервере.
    kimTopicLinks.loaded = false
  }
}

watch(() => form.kim_number_id, loadKimTopicLinks)

const imagePattern = /!\[[^\]]*\]\(([^)\s]+)\)/
const allImagePattern = /!\[(?:\\.|[^\]\\])*\]\([^)\r\n]+\)/g

function countMarkdownImages(markdown) {
  return ((markdown || '').match(allImagePattern) || []).length
}

const solutionImageCount = computed(() => {
  let count = countMarkdownImages(form.statement_md)
  for (const option of form.options) {
    count += countMarkdownImages(option.content_md)
  }
  return count
})

const solutionImageHint = computed(() =>
  solutionImageCount.value > 0 ? `Будет передано рисунков: ${solutionImageCount.value}` : ''
)

const hasSolutionDraft = computed(() => !!(form.reference_solution_md || '').trim())

function statusLabel(status) {
  return statusLabels[status] || status
}

function hasReferenceSolution(item) {
  return !!(item.reference_solution_md || '').trim()
}

function answerKind(item) {
  let spec = item.answer_spec
  if (typeof spec === 'string') {
    try {
      spec = JSON.parse(spec)
    } catch {
      spec = {}
    }
  }
  return spec?.kind || ''
}

function answerKindLabel(item) {
  const kind = answerKind(item)
  if (!kind) return '—'
  return kindShortLabels[kind] || kindLabels[kind] || kind
}

function incompleteReasons(item) {
  const spec = answerKind(item)
  if (!spec) {
    return ['ответ не задан']
  }
  if (spec !== 'extended') {
    return []
  }
  const reasons = []
  if (!(item.reference_solution_md || '').trim()) {
    reasons.push('нет эталонного решения')
  }
  if (!item.has_published_rubric) {
    reasons.push('нет опубликованной рубрики')
  }
  return reasons
}

function statementImage(markdown) {
  const match = (markdown || '').match(imagePattern)
  return match ? match[1] : ''
}

function statementText(markdown) {
  return (markdown || '').replace(imagePattern, '').replace(/\s+/g, ' ').trim().slice(0, 80)
}

function onFilterYearChange() {
  filter.kim_number_id = ''
  filter.topic_id = ''
}

async function copyTaskId(taskId) {
  error.value = ''
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(taskId)
    } else {
      const area = document.createElement('textarea')
      area.value = taskId
      area.setAttribute('readonly', '')
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.appendChild(area)
      area.select()
      document.execCommand('copy')
      document.body.removeChild(area)
    }
    copiedTaskId.value = taskId
    if (copiedTaskTimer !== null) clearTimeout(copiedTaskTimer)
    copiedTaskTimer = setTimeout(() => {
      copiedTaskId.value = ''
      copiedTaskTimer = null
    }, 1500)
  } catch (err) {
    error.value = 'Не удалось скопировать ID задания: ' + (err.message || 'буфер обмена недоступен')
  }
}

function copyTaskIdLabel(taskId) {
  return copiedTaskId.value === taskId ? 'ID задания скопирован' : 'Копировать ID задания'
}

function onFormYearChange() {
  form.kim_number_id = ''
  form.topic_id = ''
  formTopicError.value = ''
  formTopicHint.value = ''
  formTopicKimDescription.value = ''
  formAutoClearHint.value = ''
}

function solutionRequestPayload() {
  return {
    exam_year_id: form.exam_year_id,
    kim_number_id: form.kim_number_id,
    topic_id: form.topic_id || null,
    difficulty: form.difficulty,
    statement_md: form.statement_md,
    answer_spec: buildAnswerSpec(),
    answer_display: form.answer_display,
    options: form.options.map((option) => ({
      id: option.id,
      position: option.position,
      content_md: option.content_md,
      is_correct: option.is_correct
    }))
  }
}

function applyGeneratedAnswer(answer) {
  const value = (answer || '').trim()
  if (!value) return false
  form.answer_display = value
  fillAcceptedFromDisplay(answerSpec.kind)
  return true
}

function resetSolutionState() {
  solutionRequestSeq += 1
  solutionGenerating.value = false
  solutionError.value = ''
  solutionHint.value = ''
  pendingSolution.value = null
}

async function generateSolution() {
  if (
    !canGenerateSolution.value ||
    solutionGenerating.value ||
    solutionIllustrationsBusy.value ||
    formUploading.value
  ) {
    return
  }
  const seq = ++solutionRequestSeq
  solutionError.value = ''
  solutionHint.value = ''
  pendingSolution.value = null
  const payload = solutionRequestPayload()
  const snapshot = JSON.stringify(payload)
  solutionGenerating.value = true
  try {
    const data = await api('/admin/tasks/solution', {
      method: 'POST',
      body: JSON.stringify(payload)
    })
    if (
      seq !== solutionRequestSeq ||
      !dialog.value?.open ||
      JSON.stringify(solutionRequestPayload()) !== snapshot
    ) {
      return
    }
    const content = (data.content || '').trim()
    const answer = (data.answer || '').trim()
    if (!content) {
      solutionError.value = 'Модель вернула пустой ответ.'
      return
    }
    const answerUpdated = applyGeneratedAnswer(answer)
    if ((form.reference_solution_md || '').trim()) {
      pendingSolution.value = { content, answerUpdated }
      solutionHint.value = answerUpdated
        ? 'Ответ вставлен в поле «Отображаемый ответ» (и в допустимые ответы, если они были пусты). Подтвердите замену поля «Эталонное решение».'
        : ''
    } else {
      form.reference_solution_md = content
      solutionHint.value = `${
        answerUpdated
          ? 'Ответ вставлен в поле «Отображаемый ответ» (и в допустимые ответы, если они были пусты), эталонное'
          : 'Эталонное'
      } решение вставлено в поле «Эталонное решение». Задание не сохранено — проверьте текст перед сохранением.`
    }
  } catch (err) {
    if (seq !== solutionRequestSeq || !dialog.value?.open) return
    solutionError.value =
      err?.fields?.statement_md ||
      err?.fields?.options ||
      err?.fields?.answer_spec ||
      err?.fields?.reference_solution_md ||
      err?.message ||
      'Не удалось сгенерировать решение'
  } finally {
    if (seq === solutionRequestSeq) {
      solutionGenerating.value = false
    }
  }
}

function applyPendingSolution() {
  if (!pendingSolution.value) return
  form.reference_solution_md = pendingSolution.value.content
  pendingSolution.value = null
  solutionHint.value = 'Прежний текст эталона заменён. Задание не сохранено — проверьте ответ и решение перед сохранением.'
}

function cancelPendingSolution() {
  const answerUpdated = pendingSolution.value?.answerUpdated
  pendingSolution.value = null
  solutionHint.value = answerUpdated
    ? 'Замена эталона отменена: прежний текст сохранён. Ответ в поле «Отображаемый ответ» оставлен.'
    : 'Замена отменена: прежний текст эталона сохранён.'
}

async function determineFormTopic() {
  if (formTopicBusy.value || !canDetermineFormTopic.value) return
  const seq = ++formTopicRequestSeq
  const yearID = form.exam_year_id
  const statement = form.statement_md
  const kimID = form.kim_number_id
  const answerKind = answerSpec.kind
  const expectedAnswerType = formDetermineAnswerTypeCode.value
  formTopicBusy.value = true
  formTopicError.value = ''
  formTopicHint.value = ''
  formTopicKimDescription.value = ''
  formAutoClearHint.value = ''
  try {
    const data = await api('/admin/tasks/determine-topic', {
      method: 'POST',
      body: JSON.stringify({
        exam_year_id: yearID,
        kim_number_id: kimID || '',
        answer_kind: answerKind,
        statement_md: statement,
        options: form.options.map((option) => option.content_md || '').filter((text) => text.trim() !== ''),
        answer_display: form.answer_display,
        reference_solution_md: form.reference_solution_md
      })
    })
    if (
      !dialog.value?.open ||
      form.exam_year_id !== yearID ||
      form.statement_md !== statement ||
      form.kim_number_id !== kimID ||
      answerSpec.kind !== answerKind ||
      formAnswerTypeChoice.value !== expectedAnswerType
    ) {
      return
    }
    let nextKim = null
    if (data.kim_number_id) {
      nextKim = kimNumbers.value.find(
        (item) =>
          item.id === data.kim_number_id &&
          item.exam_year_id === yearID &&
          (item.answer_type || 'short') === expectedAnswerType,
      )
      if (!nextKim) {
        formTopicError.value = 'Сервер вернул номер КИМ другого типа ответа — тема и номер КИМ не изменены.'
        return
      }
    }
    form.topic_id = data.topic_id
    const currentKim = nextKim || kimNumbers.value.find((item) => item.id === form.kim_number_id)
    const kimDescription = (currentKim?.description || '').trim()
    if (kimDescription) {
      formTopicKimDescription.value = `Описание КИМ №${currentKim.number}: ${kimDescription}`
    }
    if (nextKim) {
      form.kim_number_id = nextKim.id
      formTopicHint.value = `Определена тема: ${data.code}. ${data.title}. Назначен КИМ №${data.kim_number}. Тип ответа не изменён: ${answerTypeLabels[expectedAnswerType] || expectedAnswerType}.`
    } else if (form.kim_number_id) {
      formTopicHint.value = `Определена тема: ${data.code}. ${data.title}. Выбранный КИМ сохранён; тип ответа не изменён.`
    } else if (formFilterMode.value === 'topic-kim' && !formKimOptions.value.length) {
      formTopicHint.value = `Определена тема: ${data.code}. ${data.title}. Связанный КИМ не найден: у темы нет связанных номеров КИМ для выбранного года и типа ответа. Смените режим или тип ответа либо выберите номер КИМ вручную.`
    } else {
      formTopicHint.value = `Определена тема: ${data.code}. ${data.title}. Связанный КИМ не найден — выберите номер КИМ вручную.`
    }
  } catch (err) {
    if (
      !dialog.value?.open ||
      form.exam_year_id !== yearID ||
      form.statement_md !== statement ||
      form.kim_number_id !== kimID ||
      answerSpec.kind !== answerKind ||
      formAnswerTypeChoice.value !== expectedAnswerType
    ) {
      return
    }
    const message = err.message || 'Не удалось определить тему'
    formTopicError.value =
      err.code === 'no_compatible_topics'
        ? `${message}. Проверьте связи тем с номерами КИМ в разделе «Номера КИМ».`
        : message
  } finally {
    if (seq === formTopicRequestSeq) formTopicBusy.value = false
  }
}

function aiFillFilterPayload() {
  const payload = {}
  for (const key of ['id', 'exam_year_id', 'kim_number_id', 'topic_id', 'status', 'query']) {
    if (filter[key]) payload[key] = filter[key]
  }
  return payload
}

function aiFillStepLabel(step) {
  return aiFillStepLabels[step] || step || 'Обработка задания'
}

function aiFillErrorText(item) {
  const step = aiFillStepLabel(item.ai_fill_error_step)
  const message = item.ai_fill_error_message || 'причина не указана'
  return `${step}: ${message}`
}

function kimChangedText(item) {
  const current = kimNumberNumbers.value[item.kim_number_id]
  const currentLabel = current != null ? `№${current}` : 'текущий номер'
  const previousLabel = item.previous_kim_number != null ? `№${item.previous_kim_number}` : '—'
  return `КИМ: ${previousLabel} → ${currentLabel}`
}

function aiFillLogTime(value) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleTimeString('ru-RU')
}

function stopAIFillPolling() {
  if (aiFillPollTimer !== null) {
    clearTimeout(aiFillPollTimer)
    aiFillPollTimer = null
  }
}

function scheduleAIFillPolling() {
  stopAIFillPolling()
  aiFillPollTimer = setTimeout(() => {
    aiFillPollTimer = null
    pollAIFillStatus()
  }, 1000)
}

function resetAIFillState() {
  stopAIFillPolling()
  aiFillStats.value = null
  aiFillError.value = ''
  aiFillLimit.value = ''
  aiFillStarting.value = false
  aiFillAborting.value = false
  aiFillRun.value = null
  aiFillLog.value = []
  aiFillLastSeq.value = 0
}

async function scrollAIFillLog() {
  await nextTick()
  const element = aiFillLogRef.value
  if (element) element.scrollTop = element.scrollHeight
}

function mergeAIFillLog(entries) {
  const incoming = Array.isArray(entries) ? entries : []
  if (!incoming.length) return
  const seen = new Set(aiFillLog.value.map((entry) => entry.seq))
  for (const entry of incoming) {
    if (!seen.has(entry.seq)) {
      aiFillLog.value.push(entry)
      seen.add(entry.seq)
    }
  }
  aiFillLog.value.sort((a, b) => a.seq - b.seq)
}

async function fetchAIFillStats() {
  const params = new URLSearchParams(aiFillFilterPayload())
  const query = params.toString()
  return api('/admin/tasks/ai-fill/stats' + (query ? `?${query}` : ''))
}

async function fetchAIFillStatus(afterSeq = 0) {
  const query = afterSeq > 0 ? `?after_seq=${encodeURIComponent(afterSeq)}` : ''
  return api('/admin/tasks/ai-fill/status' + query)
}

async function loadAIFill() {
  const seq = ++aiFillRequestSeq
  stopAIFillPolling()
  aiFillLoading.value = true
  aiFillError.value = ''
  try {
    const [stats, status] = await Promise.all([fetchAIFillStats(), fetchAIFillStatus(0)])
    if (seq !== aiFillRequestSeq || !aiFillDialog.value?.open) return
    aiFillStats.value = stats
    aiFillLimit.value = stats.all > 0 ? String(Math.min(10, stats.all)) : ''
    aiFillRun.value = status.run || null
    aiFillLog.value = Array.isArray(status.log) ? status.log : []
    aiFillLastSeq.value = status.last_seq || 0
    await scrollAIFillLog()
    if (aiFillRun.value?.status === 'running') scheduleAIFillPolling()
  } catch (err) {
    if (seq !== aiFillRequestSeq || !aiFillDialog.value?.open) return
    aiFillError.value = err.message || 'Не удалось загрузить AI-заполнение'
  } finally {
    if (seq === aiFillRequestSeq) aiFillLoading.value = false
  }
}

async function openAIFill() {
  resetAIFillState()
  await nextTick()
  aiFillDialog.value?.showModal()
  await loadAIFill()
}

function closeAIFillDialog() {
  aiFillDialog.value?.close()
}

function onAIFillDialogClose() {
  aiFillRequestSeq += 1
  resetAIFillState()
}

async function retryAIFill() {
  await loadAIFill()
}

async function refreshAIFillAfterRun() {
  try {
    const [stats] = await Promise.all([fetchAIFillStats(), load()])
    if (!aiFillDialog.value?.open) return
    aiFillStats.value = stats
    aiFillLimit.value = stats.all > 0 ? String(Math.min(10, stats.all)) : ''
  } catch (err) {
    if (aiFillDialog.value?.open) {
      aiFillError.value = err.message || 'Не удалось обновить статистику AI-заполнения'
    }
  }
}

async function startAIFill() {
  if (aiFillStartDisabled.value) return
  aiFillError.value = ''
  aiFillStarting.value = true
  try {
    const payload = { ...aiFillFilterPayload(), limit: Number(aiFillLimit.value) }
    const data = await api('/admin/tasks/ai-fill/start', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    if (!aiFillDialog.value?.open) return
    aiFillRun.value = data.run || null
    aiFillLog.value = Array.isArray(data.log) ? data.log : []
    aiFillLastSeq.value = data.last_seq || 0
    await scrollAIFillLog()
    if (aiFillRun.value?.status === 'running') {
      scheduleAIFillPolling()
    } else {
      await refreshAIFillAfterRun()
    }
  } catch (err) {
    if (!aiFillDialog.value?.open) return
    aiFillError.value =
      err?.fields?.limit ||
      err?.fields?.status ||
      err?.message ||
      'Не удалось запустить AI-заполнение'
  } finally {
    aiFillStarting.value = false
  }
}

async function pollAIFillStatus() {
  const seq = aiFillRequestSeq
  try {
    const data = await fetchAIFillStatus(aiFillLastSeq.value)
    if (seq !== aiFillRequestSeq || !aiFillDialog.value?.open) return
    mergeAIFillLog(data.log)
    if (data.last_seq != null) {
      aiFillLastSeq.value = Math.max(aiFillLastSeq.value, data.last_seq)
    }
    if (data.run) aiFillRun.value = data.run
    aiFillError.value = ''
    await scrollAIFillLog()
    if (aiFillRun.value?.status === 'running') {
      scheduleAIFillPolling()
    } else {
      stopAIFillPolling()
      await refreshAIFillAfterRun()
    }
  } catch (err) {
    if (seq !== aiFillRequestSeq || !aiFillDialog.value?.open) return
    stopAIFillPolling()
    aiFillError.value = err.message || 'Не удалось получить статус AI-заполнения'
  }
}

async function abortAIFill() {
  if (!aiFillRunning.value || aiFillAborting.value) return
  aiFillError.value = ''
  aiFillAborting.value = true
  try {
    const data = await api('/admin/tasks/ai-fill/abort', { method: 'POST' })
    if (!aiFillDialog.value?.open) return
    mergeAIFillLog(data.log)
    if (data.last_seq != null) {
      aiFillLastSeq.value = Math.max(aiFillLastSeq.value, data.last_seq)
    }
    if (data.run) aiFillRun.value = data.run
    await scrollAIFillLog()
    stopAIFillPolling()
    await refreshAIFillAfterRun()
  } catch (err) {
    if (!aiFillDialog.value?.open) return
    aiFillError.value =
      err?.fields?.status ||
      err?.message ||
      'Не удалось прервать AI-заполнение'
  } finally {
    aiFillAborting.value = false
  }
}

function openReassign() {
  reassignError.value = ''
  reassignResult.value = null
  reassign.exam_year_id = filter.exam_year_id
  reassign.kim_number_id = filter.kim_number_id
  reassign.topic_id = filter.topic_id
  reassign.status = filter.status
  reassign.query = filter.query
  reassign.target_topic_id = ''
  reassignDialog.value?.showModal()
}

function closeReassign() {
  reassignDialog.value?.close()
}

function topicButtonLabel(item) {
  if (item.topic_is_subtopic) {
    return 'Тема задания — листовая подтема. Открыть диалог темы.'
  }
  if (item.topic_id) {
    return 'Назначенная тема не является листовой подтемой. Открыть диалог темы.'
  }
  return 'Тема не определена. Открыть диалог определения темы.'
}

function topicButtonTitle(item) {
  if (item.topic_is_subtopic) {
    return 'Тема задания — листовая подтема'
  }
  if (item.topic_id) {
    return 'Назначенная тема не является листовой подтемой — требуется определить подтему'
  }
  return 'Тема не определена — требуется определить тему'
}

function topicStateText(item) {
  if (!item?.topic_id) return 'Тема не определена — требуется определить тему.'
  if (item.topic_is_subtopic) return 'Назначена листовая подтема.'
  return 'Назначенная тема не является листовой подтемой.'
}

function openTopic(item) {
  topicTask.value = item
  topicSuggestion.value = null
  topicBusy.value = false
  topicAccepting.value = false
  topicError.value = ''
  topicDialog.value?.showModal()
}

function closeTopicDialog() {
  topicDialog.value?.close()
}

function onTopicDialogClose() {
  topicTask.value = null
  topicSuggestion.value = null
  topicBusy.value = false
  topicAccepting.value = false
  topicError.value = ''
}

async function determineTopic() {
  const task = topicTask.value
  if (!task || !task.has_kim_subtopics || topicBusy.value || topicAccepting.value) return
  topicBusy.value = true
  topicError.value = ''
  topicSuggestion.value = null
  try {
    const data = await api(`/admin/tasks/${encodeURIComponent(task.id)}/determine-topic`, {
      method: 'POST',
    })
    if (!topicTask.value || topicTask.value.id !== task.id) return
    topicSuggestion.value = data
  } catch (err) {
    if (!topicTask.value || topicTask.value.id !== task.id) return
    topicError.value = err.status === 404
      ? 'Задание больше не существует. Обновите список.'
      : (err.message || 'Не удалось определить тему')
  } finally {
    if (topicTask.value && topicTask.value.id === task.id) {
      topicBusy.value = false
    }
  }
}

async function acceptTopic() {
  const task = topicTask.value
  const suggestion = topicSuggestion.value
  if (!task || !suggestion || topicAccepting.value || topicBusy.value) return
  topicAccepting.value = true
  topicError.value = ''
  try {
    const updated = await api(`/admin/tasks/${encodeURIComponent(task.id)}/topic`, {
      method: 'PUT',
      body: JSON.stringify({ topic_id: suggestion.topic_id }),
    })
    const index = items.value.findIndex((item) => item.id === updated.id)
    if (index >= 0) {
      const current = items.value[index]
      items.value[index] = {
        ...current,
        ...updated,
        options: updated.options?.length ? updated.options : current.options,
      }
    }
    if (editingId.value === updated.id) await loadHistory()
    topicSuggestion.value = null
    closeTopicDialog()
  } catch (err) {
    topicSuggestion.value = null
    topicError.value = err.status === 404
      ? 'Задание больше не существует. Обновите список.'
      : (err.message || 'Не удалось принять тему')
  } finally {
    topicAccepting.value = false
  }
}

function onReassignYearChange() {
  reassign.kim_number_id = ''
  reassign.topic_id = ''
  reassign.target_topic_id = ''
}

async function submitReassign() {
  reassignError.value = ''
  reassignResult.value = null
  if (!reassign.target_topic_id) {
    reassignError.value = 'Выберите тему назначения'
    return
  }
  reassignBusy.value = true
  try {
    const payload = { target_topic_id: reassign.target_topic_id, query: reassign.query }
    if (reassign.exam_year_id) payload.exam_year_id = reassign.exam_year_id
    if (reassign.kim_number_id) payload.kim_number_id = reassign.kim_number_id
    if (reassign.topic_id) payload.topic_id = reassign.topic_id
    if (reassign.status) payload.status = reassign.status
    reassignResult.value = await api('/admin/tasks/reassign', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    await load()
  } catch (err) {
    reassignError.value = err.message
  } finally {
    reassignBusy.value = false
  }
}

function buildQuery(state = filter) {
  const query = {}
  for (const key of ['id', 'exam_year_id', 'kim_number_id', 'topic_id', 'status', 'query']) {
    if (state[key]) query[key] = state[key]
  }
  if (state.incomplete) query.incomplete = 'true'
  query.page = String(state.page)
  query.page_size = String(state.page_size)
  return query
}

function queryForPage(page) {
  return buildQuery({ ...filter, page })
}

function applyFilters() {
  filter.page = 1
  router.push({ query: buildQuery() })
}

function onPageSizeChange() {
  filter.page = 1
  router.push({ query: buildQuery() })
}

function clearTaskIdQuery() {
  if (!route.query.task_id) return
  const query = { ...route.query }
  delete query.task_id
  router.replace({ query })
}

async function load() {
  listError.value = ''
  loading.value = true
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(filter)) {
    if (value === '' || value === false || value === null || value === undefined) continue
    params.set(key, String(value))
  }
  try {
    const data = await api('/admin/tasks?' + params.toString())
    items.value = data.items || []
    total.value = data.total || 0
  } catch (err) {
    listError.value = err.message
  } finally {
    loading.value = false
  }
}

// loadAllKimNumbers читает номера КИМ по курсору, чтобы связи тем
// не обрывались на одной странице API.
async function loadAllKimNumbers() {
  const items = []
  let cursor = ''
  while (true) {
    const query = new URLSearchParams({ limit: '200' })
    if (cursor) query.set('cursor', cursor)
    const data = await api('/admin/kim-numbers?' + query.toString())
    const page = data.items || []
    items.push(...page)
    if (!data.next_cursor) break
    cursor = data.next_cursor
  }
  return items
}

async function loadRefs() {
  try {
    const [years, numbers, topicList, examList] = await Promise.all([
      api('/admin/exam-years?limit=200'),
      loadAllKimNumbers(),
      loadAllTopics(),
      api('/admin/exams?limit=200')
    ])
    examYears.value = years.items || []
    kimNumbers.value = numbers
    topics.value = topicList || []
    exams.value = examList.items || []
  } catch (err) {
    error.value = err.message
  }
}

function snapshotForm() {
  return JSON.stringify({ ...form, answer_spec: buildAnswerSpec() })
}

function isDirty() {
  return snapshotForm() !== formSnapshot.value
}

function openDialog() {
  formError.value = ''
  formTopicRequestSeq += 1
  formTopicBusy.value = false
  formTopicError.value = ''
  formTopicHint.value = ''
  formTopicKimDescription.value = ''
  formFilterMode.value = 'reset'
  formAutoClearHint.value = ''
  resetSolutionState()
  solutionIllustrationsBusy.value = false
  dialog.value?.showModal()
  editorOpen.value = true
  formSnapshot.value = snapshotForm()
}

function closeDialog() {
  dialog.value?.close()
}

function requestClose() {
  if (isDirty() && !window.confirm('Закрыть без сохранения изменений?')) {
    return
  }
  closeDialog()
}

function closeOnBackdrop(event) {
  if (event.target === dialog.value) {
    requestClose()
  }
}

function onCancel(event) {
  event.preventDefault()
  requestClose()
}

function onDialogClose() {
  solutionRequestSeq += 1
  solutionIllustrationsRef.value?.clearPreviews?.()
  resetSolutionState()
  solutionIllustrationsBusy.value = false
  editorOpen.value = false
  editorUploads.statement = false
  editorUploads.reference = false
  formError.value = ''
  formTopicRequestSeq += 1
  formTopicBusy.value = false
  formTopicError.value = ''
  formTopicHint.value = ''
  formTopicKimDescription.value = ''
  resetOptionState()
  resetHistory()
  clearTaskIdQuery()
}

function syncTaskIdQuery(taskId) {
  if (String(route.query.task_id || '') === taskId) return
  const query = { ...route.query }
  query.task_id = taskId
  router.replace({ query })
}

function historyActionLabel(action) {
  return historyActionLabels[action] || action || 'Изменение'
}

function historyRoleLabel(role) {
  return historyRoleLabels[role] || role || 'Роль неизвестна'
}

function historyAuthor(entry) {
  const role = historyRoleLabel(entry.actor_role)
  if (entry.actor_email) return `${entry.actor_email} · ${role}`
  return `${role} · автор недоступен`
}

function historyTime(value) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value || '—'
  return date.toLocaleString('ru-RU')
}

function historyChangeKey(entry, change, index) {
  return `${entry.id}:${change.field}:${index}`
}

function isHistoryChangeLong(change) {
  return (change.before || '').length > historyLongValueLimit || (change.after || '').length > historyLongValueLimit
}

function isHistoryExpanded(key) {
  return historyExpanded.has(key)
}

function toggleHistoryChange(key) {
  if (historyExpanded.has(key)) {
    historyExpanded.delete(key)
  } else {
    historyExpanded.add(key)
  }
}

function historyValue(value, expanded) {
  const text = value ?? ''
  if (expanded || text.length <= historyLongValueLimit) return text
  return `${text.slice(0, historyLongValueLimit).trimEnd()}…`
}

function resetHistory() {
  historyRequestSeq += 1
  historyItems.value = []
  historyNextCursor.value = null
  historyLoading.value = false
  historyLoadingMore.value = false
  historyError.value = ''
  historyExpanded.clear()
}

async function loadHistory({ append = false } = {}) {
  const taskId = editingId.value
  if (!taskId) {
    resetHistory()
    return
  }
  if (append && (historyLoadingMore.value || !historyNextCursor.value)) return

  const requestId = ++historyRequestSeq
  if (append) {
    historyLoadingMore.value = true
  } else {
    historyLoading.value = true
    historyError.value = ''
    historyItems.value = []
    historyNextCursor.value = null
    historyExpanded.clear()
  }
  try {
    const params = new URLSearchParams({ limit: '10' })
    if (append && historyNextCursor.value) params.set('cursor', historyNextCursor.value)
    const data = await api(`/admin/tasks/${encodeURIComponent(taskId)}/changes?${params.toString()}`)
    if (requestId !== historyRequestSeq || editingId.value !== taskId) return
    const incoming = Array.isArray(data.items) ? data.items : []
    if (append) {
      const seen = new Set(historyItems.value.map((item) => item.id))
      historyItems.value = [...historyItems.value, ...incoming.filter((item) => !seen.has(item.id))]
    } else {
      historyItems.value = incoming
    }
    historyNextCursor.value = data.next_cursor || null
    historyError.value = ''
  } catch (err) {
    if (requestId !== historyRequestSeq || editingId.value !== taskId) return
    historyError.value = err.message || 'Не удалось загрузить историю изменений'
  } finally {
    if (requestId === historyRequestSeq) {
      historyLoading.value = false
      historyLoadingMore.value = false
    }
  }
}

async function loadMoreHistory() {
  await loadHistory({ append: true })
}

function edit(item) {
  resetOptionState()
  editingId.value = item.id
  openedTaskId.value = item.id
  requestedTaskId.value = item.id
  syncTaskIdQuery(item.id)
  form.exam_year_id = item.exam_year_id
  const kimNumber = kimNumbers.value.find((number) => number.id === item.kim_number_id)
  formAnswerTypeChoice.value = kimNumber
    ? normalizeAnswerType(kimNumber.answer_type)
    : normalizeAnswerType(answerKind(item) === 'extended' ? 'extended' : 'short')
  form.kim_number_id = item.kim_number_id
  form.topic_id = item.topic_id || ''
  form.difficulty = item.difficulty
  form.statement_md = item.statement_md
  loadAnswerSpec(item.answer_spec)
  form.answer_display = item.answer_display
  form.reference_solution_md = item.reference_solution_md || ''
  form.source = item.source
  form.source_ref = item.source_ref
  form.status = item.status
  form.options = (item.options || []).map((option) => ({ ...option }))
  openDialog()
  loadHistory()
}

async function openRequestedTask() {
  const taskId = requestedTaskId.value
  if (!taskId) {
    openedTaskId.value = ''
    return
  }
  if (taskId === openedTaskId.value) return
  openedTaskId.value = taskId
  error.value = ''
  try {
    const task = await api(`/admin/tasks/${encodeURIComponent(taskId)}`)
    if (requestedTaskId.value !== taskId) return
    edit(task)
  } catch (err) {
    if (requestedTaskId.value !== taskId) return
    openedTaskId.value = ''
    error.value = err.message || 'Не удалось загрузить задание'
    clearTaskIdQuery()
  }
}

function openCreate() {
  resetForm()
  openDialog()
}

function resetForm() {
  resetOptionState()
  resetHistory()
  editingId.value = ''
  formAnswerTypeChoice.value = 'short'
  const inheritedKim = kimNumbers.value.find((number) => number.id === form.kim_number_id)
  if (inheritedKim && normalizeAnswerType(inheritedKim.answer_type) !== 'short') {
    form.kim_number_id = ''
    form.topic_id = ''
  }
  form.statement_md = ''
  resetAnswerSpec()
  form.answer_display = '1'
  form.reference_solution_md = ''
  form.source_ref = ''
  form.status = 'draft'
  form.options = []
}

function addOption() {
  form.options.push({
    id: crypto.randomUUID(),
    position: form.options.length + 1,
    content_md: '',
    is_correct: false
  })
}

function removeOption(index) {
  const [removed] = form.options.splice(index, 1)
  if (removed) {
    for (const image of optionImages(removed)) {
      queueImageDeletion(image.url)
    }
  }
  form.options.forEach((option, position) => {
    option.position = position + 1
  })
}

function imageFiles(files) {
  return Array.from(files || []).filter((file) => ALLOWED_IMAGE_TYPES.has(file.type))
}

// Возвращает серверный ключ только для собственных изображений: внешние
// ссылки показываем, но удалять из хранилища по ним нельзя.
function serverImageKey(url) {
  if (!url || !url.startsWith('/media/tasks/')) return ''
  const key = url.slice('/media/'.length)
  const pattern = /^tasks\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.(png|jpe?g|gif|webp)$/i
  return pattern.test(key) ? key : ''
}

function optionImages(option) {
  const result = []
  const seen = new Set()
  for (const match of (option.content_md || '').matchAll(optionImagePattern)) {
    const url = match[2]
    if (seen.has(url)) continue
    seen.add(url)
    result.push({ alt: match[1], url, key: serverImageKey(url) })
  }
  return result
}

function setOptionInput(id, element) {
  if (element) {
    optionInputs.set(id, element)
  } else {
    optionInputs.delete(id)
  }
}

function imageAlt(name) {
  return (name || '').replace(/[\[\]\r\n]/g, ' ').trim() || 'изображение'
}

function insertOptionImage(option, url, alt) {
  const input = optionInputs.get(option.id)
  const snippet = `![${imageAlt(alt)}](${url})`
  if (!input) {
    option.content_md = `${option.content_md}${snippet}`
    return
  }
  const start = input.selectionStart ?? option.content_md.length
  const end = input.selectionEnd ?? start
  option.content_md = option.content_md.slice(0, start) + snippet + option.content_md.slice(end)
  nextTick(() => {
    const position = start + snippet.length
    input.focus()
    input.setSelectionRange(position, position)
  })
}

async function uploadOptionImages(option, files) {
  const list = imageFiles(files)
  if (!list.length) return
  optionErrors[option.id] = ''
  for (const file of list) {
    if (file.size > MAX_IMAGE_BYTES) {
      optionErrors[option.id] = 'Файл больше 5 МиБ'
      continue
    }
    optionUploads[option.id] = (optionUploads[option.id] || 0) + 1
    try {
      const data = new FormData()
      data.append('file', file)
      const result = await api('/admin/tasks/images', { method: 'POST', body: data })
      insertOptionImage(option, result.url, file.name)
    } catch (err) {
      optionErrors[option.id] = err.message || 'Не удалось загрузить изображение'
    } finally {
      const left = (optionUploads[option.id] || 1) - 1
      if (left > 0) {
        optionUploads[option.id] = left
      } else {
        delete optionUploads[option.id]
      }
    }
  }
}

function onOptionFile(option, event) {
  uploadOptionImages(option, event.target.files)
  event.target.value = ''
}

function onOptionPaste(option, event) {
  const files = imageFiles(event.clipboardData?.files)
  if (!files.length) return
  event.preventDefault()
  uploadOptionImages(option, files)
}

function onOptionDrop(option, event) {
  const files = imageFiles(event.dataTransfer?.files)
  if (!files.length) return
  event.preventDefault()
  uploadOptionImages(option, files)
}

function removeImageLink(markdown, url) {
  const pattern = /!\[[^\]]*\]\(([^)\s]+)\)/g
  let result = ''
  let last = 0
  let match
  while ((match = pattern.exec(markdown || '')) !== null) {
    if (match[1] !== url) continue
    result += markdown.slice(last, match.index)
    last = match.index + match[0].length
    if (markdown[last] === '\n') last += 1
  }
  return result + markdown.slice(last)
}

function queueImageDeletion(url) {
  const key = serverImageKey(url)
  if (key && !pendingImageDeletes.value.includes(key)) {
    pendingImageDeletes.value.push(key)
  }
}

function removeOptionImage(option, image) {
  option.content_md = removeImageLink(option.content_md, image.url)
  queueImageDeletion(image.url)
}

function resetOptionState() {
  for (const key of Object.keys(optionUploads)) delete optionUploads[key]
  for (const key of Object.keys(optionErrors)) delete optionErrors[key]
  optionInputs.clear()
  pendingImageDeletes.value = []
}

async function deletePendingImages() {
  const keys = [...pendingImageDeletes.value]
  pendingImageDeletes.value = []
  let failure = ''
  for (const key of keys) {
    try {
      await api('/admin/tasks/images?key=' + encodeURIComponent(key), { method: 'DELETE' })
    } catch (err) {
      if (err.status !== 409) failure = err.message
    }
  }
  if (failure) error.value = failure
}

function buildPayload() {
  return {
    ...form,
    topic_id: form.topic_id || null,
    answer_spec: buildAnswerSpec(),
    options: form.options.map((option) => ({
      id: option.id,
      position: option.position,
      content_md: option.content_md,
      is_correct: option.is_correct
    }))
  }
}

async function save() {
  if (choiceAnswerError.value) {
    formError.value = choiceAnswerError.value
    return
  }
  if (saveDisabled.value) {
    return
  }
  formError.value = ''
  const desiredStatus = form.status
  const wasEditing = !!editingId.value
  try {
    const payload = buildPayload()
    delete payload.status
    let task
    if (editingId.value) {
      task = await api(`/admin/tasks/${editingId.value}`, { method: 'PATCH', body: JSON.stringify(payload) })
    } else {
      task = await api('/admin/tasks', { method: 'POST', body: JSON.stringify(payload) })
      editingId.value = task.id
    }
    // Удаляем только после успешного сохранения: отмена или ошибка сохранения
    // не должны оставить задание со ссылкой на удалённый файл.
    await deletePendingImages()
    await applyStatus(task, desiredStatus)
    await load()
    if (wasEditing) await loadHistory()
    formSnapshot.value = snapshotForm()
    closeDialog()
  } catch (err) {
    formError.value = err.message
  }
}

async function applyStatus(task, desired) {
  if (!desired || desired === task.status) return
  await api(`/admin/tasks/${task.id}/${statusEndpoints[desired]}`, { method: 'POST' })
}

// Переключение статуса из списка: та же логика, что у кнопки в диалоге.
async function cycleItemStatus(item) {
  const target = nextStatus(item.status)
  if (!statusEndpoints[target]) return
  error.value = ''
  try {
    await api(`/admin/tasks/${item.id}/${statusEndpoints[target]}`, { method: 'POST' })
    await load()
    if (editingId.value === item.id) await loadHistory()
  } catch (err) {
    error.value = err.message
  }
}

async function remove(item) {
  error.value = ''
  actionError.value = ''
  actionDetails.value = []
  if (!window.confirm('Удалить задание? Удалять можно только черновики.')) return
  try {
    await api(`/admin/tasks/${item.id}`, { method: 'DELETE' })
    await load()
  } catch (err) {
    actionError.value = err.message
    actionDetails.value = err.details || []
  }
}

async function importTasks() {
  error.value = ''
  try {
    const items = JSON.parse(importText.value)
    const report = await api('/admin/tasks/import', { method: 'POST', body: JSON.stringify({ items }) })
    error.value = `Создано: ${report.created.length}, пропущено: ${report.skipped.length}, отклонено: ${report.rejected.length}`
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function upload() {
  uploadError.value = ''
  uploadedAttachment.value = null
  if (!uploadTaskId.value || !uploadFile.value) {
    uploadError.value = 'Выберите задание и файл изображения'
    return
  }
  const alt = uploadAlt.value.trim()
  if (!alt) {
    uploadError.value = 'Описание изображения обязательно'
    return
  }
  error.value = ''
  const data = new FormData()
  data.append('file', uploadFile.value)
  data.append('alt', alt)
  try {
    uploadedAttachment.value = await api(`/admin/tasks/${uploadTaskId.value}/attachments`, { method: 'POST', body: data })
    uploadFile.value = null
    uploadAlt.value = ''
  } catch (err) {
    uploadError.value = err.message
  }
}

function onEditorError(message) {
  formError.value = message
}

const listQueryKeys = ['id', 'exam_year_id', 'kim_number_id', 'topic_id', 'status', 'query', 'incomplete', 'page', 'page_size']

function listQuerySignature(query) {
  return listQueryKeys.map((key) => {
    const value = query[key]
    return Array.isArray(value) ? value.join(',') : String(value ?? '')
  }).join('\u0000')
}

function applyRouteQuery() {
  for (const key of ['id', 'exam_year_id', 'kim_number_id', 'topic_id', 'status', 'query']) {
    filter[key] = route.query[key] ? String(route.query[key]) : ''
  }
  filter.incomplete = route.query.incomplete === 'true'
  filter.page = normalizePage(route.query.page)
  filter.page_size = normalizePageSize(route.query.page_size)
  requestedTaskId.value = route.query.task_id ? String(route.query.task_id) : ''
}

watch(
  () => route.query,
  async (query, previousQuery) => {
    // task_id меняется при открытии и закрытии формы — список в этом случае
    // перезагружать не нужно, иначе он схлопывается и страница прыгает вверх.
    const reloadList = listQuerySignature(query) !== listQuerySignature(previousQuery || {})
    applyRouteQuery()
    if (reloadList) {
      load()
    }
    await openRequestedTask()
  },
)

onMounted(async () => {
  applyRouteQuery()
  load()
  await loadRefs()
  await openRequestedTask()
})

onBeforeUnmount(() => {
  if (copiedTaskTimer !== null) clearTimeout(copiedTaskTimer)
})
</script>

<template>
  <h2>Задания</h2>
  <ErrorToast :message="actionError" :details="actionDetails" @close="actionError = ''; actionDetails = []" />
  <p v-if="error" class="admin-error">{{ error }}</p>

  <section class="admin-panel">
    <h3>Фильтры</h3>
    <form class="admin-form" @submit.prevent="applyFilters">
      <label>
        ID задания
        <input v-model="filter.id" placeholder="UUID задания" />
      </label>
      <label>
        Учебный год
        <select v-model="filter.exam_year_id" @change="onFilterYearChange">
          <option value="">Все годы</option>
          <option v-for="year in examYears" :key="year.id" :value="year.id">{{ examYearLabels[year.id] }}</option>
        </select>
      </label>
      <label>
        Номер КИМ
        <select v-model="filter.kim_number_id">
          <option value="">Все номера</option>
          <option v-for="number in filterKimNumbers" :key="number.id" :value="number.id">{{ kimNumberLabels[number.id] }}</option>
        </select>
      </label>
      <label>
        Тема
        <select v-model="filter.topic_id" :disabled="!filter.exam_year_id">
          <option value="">{{ filter.exam_year_id ? 'Все темы' : 'Сначала выберите год' }}</option>
          <option v-for="topic in filterTopics" :key="topic.id" :value="topic.id">{{ topicOptionLabel(topic) }}</option>
        </select>
      </label>
      <label>
        Статус
        <select v-model="filter.status">
          <option value="">Любой статус</option>
          <option value="draft">Черновик</option>
          <option value="published">Опубликовано</option>
          <option value="archived">Архив</option>
        </select>
      </label>
      <label>
        Поиск
        <input v-model="filter.query" placeholder="Условие или код ФИПИ" />
      </label>
      <label class="admin-field">
        <input v-model="filter.incomplete" type="checkbox" />
        Только неполные
      </label>
      <button type="submit">Фильтр</button>
    </form>
  </section>

  <section class="admin-panel">
    <div class="admin-panel__head">
      <h3>Список заданий</h3>
      <div class="admin-actions">
        <button type="button" class="secondary" @click="openReassign">Переназначить тему</button>
        <button type="button" class="secondary" @click="openAIFill">AI заполнение</button>
        <button type="button" @click="openCreate">Создать</button>
      </div>
    </div>

    <nav v-if="totalPages > 1" class="admin-pagination admin-pagination--top" aria-label="Страницы заданий сверху">
      <template v-for="(entry, index) in pageItems" :key="index">
        <span v-if="entry === '…'" class="admin-pagination__gap" aria-hidden="true">…</span>
        <span v-else-if="entry === filter.page" class="admin-pagination__link is-current" aria-current="page">{{ entry }}</span>
        <RouterLink v-else class="admin-pagination__link" :aria-current-value="null" :to="{ query: queryForPage(entry) }">{{ entry }}</RouterLink>
      </template>
    </nav>

    <p v-if="loading && items.length === 0" aria-busy="true">Загрузка...</p>
    <p v-else-if="listError" class="admin-error" role="alert">{{ listError }}</p>
    <p v-else-if="items.length === 0" class="admin-empty">
      <template v-if="total > 0">На этой странице заданий нет. Всего заданий: {{ total }}. Вернитесь на первую страницу.</template>
      <template v-else>Задания не найдены. Измените фильтры или создайте новое задание.</template>
    </p>
    <div v-else class="admin-table-scroll">
      <table>
        <thead><tr><th>Условие</th><th>Год / КИМ</th><th>Тема</th><th>Проверка</th><th>Код ФИПИ</th><th>Статус</th><th>Версия</th><th></th></tr></thead>
        <tbody>
          <tr v-for="item in items" :key="item.id">
            <td>
              <span>{{ statementText(item.statement_md) }}</span>
              <img v-if="statementImage(item.statement_md)" :src="statementImage(item.statement_md)" alt="" class="admin-task-thumb" />
            </td>
            <td>
              <div>{{ examYearLabels[item.exam_year_id] || '—' }}</div>
              <div class="admin-hint">{{ kimNumberLabels[item.kim_number_id] || '—' }}</div>
            </td>
            <td class="admin-topic-cell">
              <span v-if="item.topic_id" :title="topicLabels[item.topic_id]">{{ topicShortLabels[item.topic_id] || '—' }}</span>
              <span v-else>—</span>
            </td>
            <td>
              <span
                v-if="answerKind(item)"
                class="admin-badge"
                :class="{ 'admin-badge--extended': answerKind(item) === 'extended' }"
              >{{ answerKindLabel(item) }}</span>
              <span v-else class="admin-hint">Ответ не задан</span>
            </td>
            <td>
              <a v-if="item.external_url" :href="item.external_url" target="_blank" rel="noopener noreferrer">{{ item.external_id || item.external_url }}</a>
              <span v-else-if="item.external_id">{{ item.external_id }}</span>
              <span v-else>—</span>
            </td>
            <td>
              <span class="admin-badge" :class="{ 'admin-badge--warn': item.status === 'archived' }">{{ statusLabel(item.status) }}</span>
              <span
                v-if="!hasReferenceSolution(item)"
                class="admin-badge admin-badge--missing-solution"
                title="Эталонное решение не заполнено"
              >Нет решения</span>
              <span
                v-if="incompleteReasons(item).length"
                class="admin-badge admin-badge--warn"
                :title="incompleteReasons(item).join(', ')"
              >Неполное</span>
              <span
                v-if="item.ai_fill_error_step || item.ai_fill_error_message"
                class="admin-badge admin-badge--missing-solution"
                :title="aiFillErrorText(item)"
                :aria-label="'Ошибка AI: ' + aiFillErrorText(item)"
              >Ошибка AI</span>
              <span
                v-if="item.kim_changed_at && item.previous_kim_number != null"
                class="admin-badge admin-badge--staged"
                :title="kimChangedText(item)"
                :aria-label="'КИМ изменён. ' + kimChangedText(item)"
              >КИМ изменён</span>
              <div v-if="incompleteReasons(item).length" class="admin-hint">{{ incompleteReasons(item).join(', ') }}</div>
              <div
                v-if="item.ai_fill_error_step || item.ai_fill_error_message"
                class="admin-hint"
              >{{ aiFillErrorText(item) }}</div>
              <div
                v-if="item.kim_changed_at && item.previous_kim_number != null"
                class="admin-hint"
              >{{ kimChangedText(item) }}</div>
            </td>
            <td>{{ item.version }}</td>
            <td class="admin-actions admin-actions--nowrap">
              <div class="admin-task-actions">
                <div class="admin-task-actions__row">
                  <button
                    type="button"
                    class="secondary admin-copy-button"
                    :class="{ 'is-copied': copiedTaskId === item.id }"
                    :title="copyTaskIdLabel(item.id)"
                    :aria-label="copyTaskIdLabel(item.id)"
                    @click="copyTaskId(item.id)"
                  >
                    <ToolIcon name="copy" :size="16" />
                  </button>
                  <button
                    type="button"
                    class="admin-topic-button"
                    :class="item.topic_is_subtopic ? 'admin-topic-button--subtopic' : 'admin-topic-button--missing'"
                    :title="topicButtonTitle(item)"
                    :aria-label="topicButtonLabel(item)"
                    @click="openTopic(item)"
                  >
                    Тема
                  </button>
                  <button
                    type="button"
                    class="admin-status-toggle"
                    :class="`admin-status-toggle--${item.status}`"
                    :title="`Следующий статус: ${statusLabel(nextStatus(item.status))}`"
                    :aria-label="`Статус: ${statusLabel(item.status)}. Нажмите, чтобы переключить на «${statusLabel(nextStatus(item.status))}».`"
                    @click="cycleItemStatus(item)"
                  >
                    {{ statusLabel(item.status) }}
                  </button>
                </div>
                <div class="admin-task-actions__row">
                  <button @click="edit(item)">Изменить</button>
                  <button class="secondary" title="Удалить" @click="remove(item)">Del</button>
                </div>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div class="admin-pagination-bar">
      <label class="admin-pagination__size">
        На странице
        <select v-model.number="filter.page_size" @change="onPageSizeChange">
          <option v-for="size in pageSizes" :key="size" :value="size">{{ size }}</option>
        </select>
      </label>
      <span class="admin-pagination__total">Всего: {{ total }}</span>
    </div>

    <nav v-if="totalPages > 1" class="admin-pagination admin-pagination--bottom" aria-label="Страницы заданий снизу">
      <template v-for="(entry, index) in pageItems" :key="index">
        <span v-if="entry === '…'" class="admin-pagination__gap" aria-hidden="true">…</span>
        <span v-else-if="entry === filter.page" class="admin-pagination__link is-current" aria-current="page">{{ entry }}</span>
        <RouterLink v-else class="admin-pagination__link" :aria-current-value="null" :to="{ query: queryForPage(entry) }">{{ entry }}</RouterLink>
      </template>
    </nav>
  </section>

  <details class="admin-panel">
    <summary>Служебные инструменты</summary>

    <h3>Импорт</h3>
    <div class="admin-field">
      <span>JSON для импорта</span>
      <textarea v-model="importText" placeholder='[{"exam_year_id":"...","kim_number_id":"...","difficulty":"easy","statement_md":"...","answer_spec":{"kind":"choice","option_ids":["<uuid>"]},"source":"seed","options":[{"id":"<uuid>","position":1,"content_md":"...","is_correct":true}]}]'></textarea>
    </div>
    <button @click="importTasks">Импортировать</button>

    <h3>Изображение задания</h3>
    <form class="admin-form" @submit.prevent="upload">
      <label>
        ID задания
        <input v-model="uploadTaskId" placeholder="ID задания" required />
      </label>
      <label>
        Описание изображения
        <input
          v-model="uploadAlt"
          placeholder="Например: график функции на координатной плоскости"
          required
          aria-describedby="upload-alt-hint"
        />
      </label>
      <span id="upload-alt-hint" class="admin-hint">Обязательное описание для атрибута alt: что изображено на рисунке.</span>
      <label>
        Файл изображения
        <input type="file" accept="image/png,image/jpeg,image/gif,image/webp" @change="uploadFile = $event.target.files[0]" />
      </label>
      <p v-if="uploadError" class="admin-error" role="alert">{{ uploadError }}</p>
      <button type="submit">Загрузить</button>
    </form>
    <figure v-if="uploadedAttachment" class="admin-attachment-preview">
      <img :src="uploadedAttachment.url" :alt="uploadedAttachment.alt" class="admin-task-thumb" />
      <figcaption class="admin-hint">{{ uploadedAttachment.alt }}</figcaption>
    </figure>
  </details>

  <dialog
    ref="topicDialog"
    class="admin-help-dialog"
    aria-labelledby="topic-dialog-title"
    @click.self="closeTopicDialog"
    @close="onTopicDialogClose"
  >
    <article>
      <header>
        <strong id="topic-dialog-title">Тема задания</strong>
        <button type="button" class="admin-help-close" aria-label="Закрыть" @click="closeTopicDialog">×</button>
      </header>
      <template v-if="topicTask">
        <p>
          <strong>Текущая тема:</strong>
          <span v-if="topicTask.topic_id">{{ topicLabels[topicTask.topic_id] || '—' }}</span>
          <span v-else>не назначена</span>
        </p>
        <p class="admin-hint">{{ topicStateText(topicTask) }}</p>
        <p v-if="!topicTask.has_kim_subtopics" class="admin-hint admin-hint--warn">
          У номера КИМ этого задания нет связанных подтем. Сначала свяжите подтемы с номером КИМ
          в разделе «Номера КИМ», затем повторите определение темы.
        </p>
        <div class="admin-actions">
          <button
            type="button"
            class="admin-topic-determine"
            :class="topicTask.topic_is_subtopic ? 'admin-topic-determine--ready' : 'admin-topic-determine--missing'"
            :disabled="!topicTask.has_kim_subtopics || topicBusy || topicAccepting"
            :aria-busy="topicBusy"
            @click="determineTopic"
          >
            {{ topicBusy ? 'Определение темы...' : 'Определить тему' }}
          </button>
        </div>
        <p v-if="topicBusy" class="admin-hint" role="status" aria-live="polite">Запрос к AI выполняется...</p>
        <p v-if="topicError" class="admin-error" role="alert">{{ topicError }}</p>
        <div v-if="topicSuggestion" class="admin-field">
          <p><strong>Предложенная тема:</strong> {{ topicSuggestion.code }}. {{ topicSuggestion.title }}</p>
          <p v-if="topicKimDescription"><strong>Описание номера КИМ:</strong> {{ topicKimDescription }}</p>
          <p v-if="topicSuggestion.model" class="admin-hint">Модель: {{ topicSuggestion.model }}</p>
          <div class="admin-actions">
            <button type="button" :disabled="topicAccepting || topicBusy" @click="acceptTopic">
              {{ topicAccepting ? 'Сохранение...' : 'Принять' }}
            </button>
            <button type="button" class="secondary" :disabled="topicAccepting || topicBusy" @click="closeTopicDialog">
              Отклонить
            </button>
          </div>
        </div>
      </template>
    </article>
  </dialog>

  <dialog ref="reassignDialog" class="admin-help-dialog" aria-labelledby="reassign-dialog-title" @click.self="closeReassign">
    <article>
      <header>
        <strong id="reassign-dialog-title">Массовое переназначение темы</strong>
        <button type="button" class="admin-help-close" aria-label="Закрыть" @click="closeReassign">×</button>
      </header>
      <p class="admin-hint">
        Тема назначения должна быть крупной темой или подтемой того же трека. Для опубликованных
        заданий сохраняется предыдущая версия. Задания другого трека будут отклонены с причиной.
      </p>
      <p v-if="reassignError" class="admin-error" role="alert">{{ reassignError }}</p>
      <form class="admin-form" @submit.prevent="submitReassign">
        <label>
          Учебный год
          <select v-model="reassign.exam_year_id" @change="onReassignYearChange">
            <option value="">Все годы</option>
            <option v-for="year in examYears" :key="year.id" :value="year.id">{{ examYearLabels[year.id] }}</option>
          </select>
        </label>
        <label>
          Номер КИМ
          <select v-model="reassign.kim_number_id">
            <option value="">Все номера</option>
            <option v-for="number in reassignKimNumbers" :key="number.id" :value="number.id">{{ kimNumberLabels[number.id] }}</option>
          </select>
        </label>
        <label>
          Текущая тема
          <select v-model="reassign.topic_id">
            <option value="">Все темы</option>
            <option v-for="topic in reassignTopics" :key="topic.id" :value="topic.id">{{ topicOptionLabel(topic) }}</option>
          </select>
        </label>
        <label>
          Статус
          <select v-model="reassign.status">
            <option value="">Любой статус</option>
            <option value="draft">Черновик</option>
            <option value="published">Опубликовано</option>
            <option value="archived">Архив</option>
          </select>
        </label>
        <label>
          Поиск
          <input v-model="reassign.query" placeholder="Условие или код ФИПИ" />
        </label>
        <label class="admin-wide">
          Тема назначения
          <select v-model="reassign.target_topic_id" required>
            <option value="" disabled>Выберите тему</option>
            <option v-for="topic in reassignTargetTopics" :key="topic.id" :value="topic.id">{{ topicOptionLabel(topic) }}</option>
          </select>
        </label>
        <button type="submit" :disabled="reassignBusy">{{ reassignBusy ? 'Применение...' : 'Переназначить' }}</button>
      </form>
      <template v-if="reassignResult">
        <p class="admin-success">
          Обновлено: {{ reassignResult.updated }}, пропущено: {{ reassignResult.skipped }}.
        </p>
        <div v-if="reassignResult.rejected.length" class="admin-field">
          <span>Отклонённые задания</span>
          <ul>
            <li v-for="item in reassignResult.rejected" :key="item.task_id">
              {{ item.task_id }} — {{ item.reason }}
            </li>
          </ul>
        </div>
      </template>
    </article>
  </dialog>

  <dialog
    ref="aiFillDialog"
    class="review-dialog theory-batch-dialog task-ai-fill-dialog"
    aria-labelledby="ai-fill-dialog-title"
    @click.self="closeAIFillDialog"
    @close="onAIFillDialogClose"
  >
    <article>
      <header class="review-work__head">
        <div>
          <h3 id="ai-fill-dialog-title">AI заполнение</h3>
          <p class="admin-hint">Только черновики под текущими фильтрами списка заданий.</p>
        </div>
        <button type="button" class="review-dialog__close" aria-label="Закрыть" @click="closeAIFillDialog">×</button>
      </header>

      <div class="subtopics-dialog__body">
        <div v-if="aiFillLoading && !aiFillStats" class="subtopics-dialog__status" aria-live="polite">
          <p aria-busy="true">Загрузка статистики AI-заполнения...</p>
        </div>

        <div v-else-if="aiFillError && !aiFillStats" class="subtopics-dialog__status" role="alert">
          <p class="admin-error">{{ aiFillError }}</p>
          <button type="button" class="secondary" @click="retryAIFill">Повторить</button>
        </div>

        <template v-else-if="aiFillStats">
          <p v-if="aiFillError" class="admin-error" role="alert">{{ aiFillError }}</p>

          <dl class="task-ai-fill-stats" aria-label="Статистика неполных черновиков">
            <div
              v-for="row in aiFillStatsRows"
              :key="row.key"
              class="task-ai-fill-stat"
              :class="{ 'task-ai-fill-stat--total': row.key === 'all' }"
            >
              <dt>{{ row.label }}</dt>
              <dd>{{ row.value }}</dd>
            </div>
          </dl>

          <p
            v-if="aiFillAvailable === 0"
            class="admin-hint subtopics-dialog__status"
            role="status"
          >
            Под текущими фильтрами нет неполных черновиков. Измените фильтры списка и откройте окно снова.
          </p>
          <p v-else class="admin-hint">
            Каждый успешный шаг сохраняется сразу. Ошибка задания не останавливает пакет, системная ошибка AI — останавливает.
          </p>

          <form class="admin-form task-ai-fill-form" @submit.prevent="startAIFill">
            <label class="admin-field">
              Обработать N заданий
              <input
                v-model="aiFillLimit"
                type="number"
                min="1"
                step="1"
                inputmode="numeric"
                :disabled="aiFillRunning || aiFillStarting || aiFillAvailable === 0"
                :aria-invalid="aiFillLimitValidation ? 'true' : 'false'"
                aria-describedby="ai-fill-limit-hint ai-fill-limit-error"
              />
            </label>
            <p
              v-if="aiFillLimitValidation && aiFillAvailable > 0"
              id="ai-fill-limit-error"
              class="admin-error"
              role="alert"
            >
              {{ aiFillLimitValidation }}
            </p>
            <p id="ai-fill-limit-hint" class="admin-hint">
              {{ aiFillAvailable > 0 ? `Доступно неполных черновиков: ${aiFillAvailable}. По умолчанию — не больше 10.` : 'Нет доступных заданий для обработки.' }}
            </p>
            <div class="admin-actions">
              <button
                type="submit"
                :disabled="aiFillStartDisabled"
                :aria-busy="aiFillStarting"
              >
                {{ aiFillStarting ? 'Запуск...' : 'Запустить заполнение' }}
              </button>
              <button
                v-if="aiFillRunning"
                type="button"
                class="secondary"
                :disabled="aiFillAborting"
                :aria-busy="aiFillAborting"
                @click="abortAIFill"
              >
                {{ aiFillAborting ? 'Прерывание...' : 'Прервать' }}
              </button>
            </div>
            <p
              v-if="aiFillStartReason && !aiFillRunning"
              class="admin-hint"
              role="status"
            >{{ aiFillStartReason }}</p>
            <p v-else-if="aiFillRunning" class="admin-hint" role="status">
              Запуск уже идёт: дождитесь завершения или нажмите «Прервать».
            </p>
          </form>

          <template v-if="aiFillRun">
            <p class="theory-batch-summary">
              <span>Обработано {{ aiFillRun.counts.processed }} из {{ aiFillRun.limit }}</span>
              <span>Успешно: {{ aiFillRun.counts.succeeded }}</span>
              <span>Ошибок: {{ aiFillRun.counts.failed }}</span>
              <span>Пропущено: {{ aiFillRun.counts.skipped }}</span>
            </p>
            <p
              v-if="aiFillRun.status === 'running'"
              class="admin-hint subtopics-dialog__status"
              aria-busy="true"
              role="status"
              aria-live="polite"
            >
              Идёт обработка. Окно можно закрыть — пакет продолжится на сервере.
              <template v-if="aiFillRun.current_task">
                Текущее задание: {{ aiFillRun.current_task.statement }} ({{ aiFillRun.current_task.task_id }}).
              </template>
            </p>
            <p
              v-else
              class="subtopics-dialog__status"
              :class="aiFillOutcomeClass"
              role="status"
              aria-live="polite"
            >
              {{ aiFillStatusText }}
            </p>

            <div
              ref="aiFillLogRef"
              class="task-ai-fill-log"
              role="log"
              aria-live="polite"
              aria-label="Журнал AI-заполнения"
            >
              <p v-if="!aiFillLog.length" class="admin-hint">Записей пока нет.</p>
              <ul v-else class="task-ai-fill-log__list">
                <li
                  v-for="entry in aiFillLog"
                  :key="entry.seq"
                  class="task-ai-fill-log__entry"
                  :class="`task-ai-fill-log__entry--${entry.kind}`"
                >
                  <span class="task-ai-fill-log__time">{{ aiFillLogTime(entry.at) }}</span>
                  <span
                    v-if="entry.task_label"
                    class="task-ai-fill-log__task"
                    :title="entry.task_id || ''"
                  >{{ entry.task_label }}</span>
                  <span class="task-ai-fill-log__message">{{ entry.message }}</span>
                </li>
              </ul>
            </div>
          </template>
        </template>
      </div>

      <footer class="review-dialog__footer">
        <div class="admin-actions"></div>
        <button type="button" class="secondary" @click="closeAIFillDialog">Закрыть</button>
      </footer>
    </article>
  </dialog>

  <dialog
    ref="dialog"
    class="task-dialog"
    aria-labelledby="task-dialog-title"
    @cancel="onCancel"
    @close="onDialogClose"
    @click="closeOnBackdrop"
  >
    <article>
      <header>
        <div>
          <h3 id="task-dialog-title">{{ editingId ? 'Изменить задание' : 'Новое задание' }}</h3>
          <p v-if="!editingId && form.exam_year_id && form.kim_number_id" class="admin-hint">
            Год и номер КИМ унаследованы от предыдущего задания — проверьте их.
          </p>
        </div>
        <button type="button" class="review-dialog__close" aria-label="Закрыть" @click="requestClose">×</button>
      </header>

      <div class="task-dialog__body">
        <p v-if="formError" class="admin-error" role="alert">{{ formError }}</p>

        <form id="task-form" class="admin-form" @submit.prevent="save">
          <label>
            Учебный год
            <select v-model="form.exam_year_id" required @change="onFormYearChange">
              <option value="" disabled>Выберите год</option>
              <option v-for="year in examYears" :key="year.id" :value="year.id">{{ examYearLabels[year.id] }}</option>
            </select>
          </label>
          <label>
            Номер КИМ
            <select
              :value="form.kim_number_id"
              required
              :aria-describedby="formKimNumbersEmptyHint ? 'task-form-kim-hint' : undefined"
              @change="onFormKimChange"
            >
              <option value="" disabled>Выберите номер</option>
              <option v-for="number in formKimOptions" :key="number.id" :value="number.id">{{ kimNumberLabels[number.id] }}</option>
            </select>
          </label>
          <p v-if="formKimNumbersEmptyHint" id="task-form-kim-hint" class="admin-hint">
            {{ formKimNumbersEmptyHint }}
          </p>
          <label>
            Сложность
            <select v-model="form.difficulty">
              <option value="easy">Лёгкое</option>
              <option value="medium">Среднее</option>
              <option value="hard">Сложное</option>
            </select>
          </label>
          <label>
            Тип ответа КИМ
            <select :value="formAnswerTypeChoice" @change="onFormAnswerTypeChange">
              <option value="short">{{ answerTypeLabels.short }}</option>
              <option value="extended">{{ answerTypeLabels.extended }}</option>
            </select>
          </label>
          <label>
            Источник
            <input v-model="form.source" placeholder="Источник" required />
          </label>
          <label>
            Ссылка на источник
            <input v-model="form.source_ref" placeholder="Ссылка на источник" />
          </label>
          <div class="admin-field admin-topic-field">
            <fieldset class="admin-topic-mode">
              <legend>Режим связи темы и КИМ</legend>
              <div class="admin-topic-mode__options">
                <label>
                  <input
                    type="radio"
                    name="task-topic-mode"
                    value="kim-topic"
                    :checked="formFilterMode === 'kim-topic'"
                    @change="onFormFilterModeChange('kim-topic')"
                  />
                  КИМ-тема
                </label>
                <label>
                  <input
                    type="radio"
                    name="task-topic-mode"
                    value="topic-kim"
                    :checked="formFilterMode === 'topic-kim'"
                    @change="onFormFilterModeChange('topic-kim')"
                  />
                  Тема-КИМ
                </label>
                <label>
                  <input
                    type="radio"
                    name="task-topic-mode"
                    value="reset"
                    :checked="formFilterMode === 'reset'"
                    @change="onFormFilterModeChange('reset')"
                  />
                  Сброс
                </label>
              </div>
            </fieldset>
            <div class="admin-topic-field__row">
              <label class="admin-topic">
                Тема
                <select
                  :value="form.topic_id"
                  :aria-describedby="[formTopicFilterHint && 'task-form-topic-filter-hint', formAutoClearHint && 'task-form-topic-clear-hint', topicNotLinkedToKim && 'task-form-topic-link-hint'].filter(Boolean).join(' ') || undefined"
                  @change="onFormTopicChange"
                >
                  <option value="">Без темы</option>
                  <option v-for="topic in formTopicOptions" :key="topic.id" :value="topic.id">{{ topicOptionLabel(topic) }}</option>
                </select>
              </label>
              <button
                type="button"
                class="admin-topic-determine"
                :class="formTopicIsSubtopic ? 'admin-topic-determine--ready' : 'admin-topic-determine--missing'"
                :disabled="!canDetermineFormTopic || formTopicBusy"
                :aria-busy="formTopicBusy"
                :title="canDetermineFormTopic ? `Определить тему по году и условию задания (тип ответа: ${formDetermineAnswerTypeLabel})` : 'Выберите учебный год и заполните условие задания'"
                @click="determineFormTopic"
              >
                {{ formTopicBusy ? 'Определение темы...' : 'Определить тему' }}
              </button>
            </div>
            <span v-if="!canDetermineFormTopic" class="admin-hint">
              Выберите учебный год и заполните условие задания, чтобы определить тему.
            </span>
            <span v-if="canDetermineFormTopic && !formTopicBusy" class="admin-hint">
              Поиск идёт только по темам и номерам КИМ типа «{{ formDetermineAnswerTypeLabel }}». Тип ответа не меняется.
            </span>
            <span v-if="formTopicBusy" class="admin-hint" role="status" aria-live="polite">Запрос к AI выполняется...</span>
            <p v-if="formTopicError" class="admin-error" role="alert">{{ formTopicError }}</p>
            <p v-if="formTopicHint" class="admin-success" role="status">{{ formTopicHint }}</p>
            <p v-if="formTopicKimDescription" class="admin-hint" role="status">{{ formTopicKimDescription }}</p>
            <p v-if="formTopicFilterHint" id="task-form-topic-filter-hint" class="admin-hint">
              {{ formTopicFilterHint }}
            </p>
            <p v-if="formAutoClearHint" id="task-form-topic-clear-hint" class="admin-hint admin-hint--warn" role="status">
              {{ formAutoClearHint }}
            </p>
            <span v-if="topicNotLinkedToKim" id="task-form-topic-link-hint" class="admin-hint admin-hint--warn">
              Тема не связана с выбранным номером КИМ — опубликовать задание не получится.
              Свяжите тему с номером в разделе «Номера КИМ».
            </span>
          </div>
          <div class="admin-field">
            <span>Условие</span>
            <Editor
              v-if="editorOpen"
              v-model="form.statement_md"
              upload-url="/admin/tasks/images"
              @uploading="onEditorUploading('statement', $event)"
              @error="onEditorError"
            />
          </div>
          <div class="admin-pair">
            <div class="admin-pair__top">
              <label class="admin-pair__answer">
                Отображаемый ответ
                <input v-model="form.answer_display" placeholder="Отображаемый ответ" />
              </label>
              <button
                type="button"
                class="admin-solution-generate"
                :class="{ 'admin-solution-generate--ready': hasSolutionDraft }"
                :disabled="!canGenerateSolution || solutionGenerating || solutionIllustrationsBusy || formUploading"
                :aria-busy="solutionGenerating"
                :title="solutionAvailability || 'Сгенерировать эталонное решение по текущим данным формы'"
                @click="generateSolution"
              >
                {{ solutionGenerating ? 'Генерация...' : 'Сгенерировать решение' }}
              </button>
            </div>
            <div class="admin-pair__solution">
              <div class="admin-pair__solution-labels">
                <span>Эталонное решение</span>
                <span>Предпросмотр</span>
              </div>
              <div class="admin-solution-actions">
                <span v-if="solutionImageHint" class="admin-hint" role="status">
                  {{ solutionImageHint }}
                </span>
                <span v-if="solutionAvailability" class="admin-hint">{{ solutionAvailability }}</span>
                <span v-else-if="formUploading" class="admin-hint">Дождитесь окончания загрузки изображений.</span>
                <span v-else-if="solutionIllustrationsBusy" class="admin-hint" role="status">
                  Дождитесь завершения генерации иллюстраций.
                </span>
                <span v-else class="admin-hint">Использует текущие данные формы и не сохраняет задание.</span>
              </div>
              <p v-if="solutionGenerating" class="admin-hint" role="status" aria-live="polite">
                Запрос к AI выполняется...
              </p>
              <p v-if="solutionError" class="admin-error" role="alert">{{ solutionError }}</p>
              <p v-if="solutionHint" class="admin-success" role="status">{{ solutionHint }}</p>
              <div
                v-if="pendingSolution"
                class="admin-solution-confirm"
                role="alertdialog"
                aria-label="Подтверждение замены эталонного решения"
                aria-live="assertive"
              >
                <p>Поле «Эталонное решение» уже заполнено. Заменить прежний текст новым решением?</p>
                <div class="admin-actions">
                  <button type="button" @click="applyPendingSolution">Заменить</button>
                  <button type="button" class="secondary" @click="cancelPendingSolution">Отмена</button>
                </div>
              </div>
              <div class="admin-pair__solution-editor">
                <Editor
                  v-if="editorOpen"
                  v-model="form.reference_solution_md"
                  :disabled="solutionGenerating || solutionIllustrationsBusy"
                  upload-url="/admin/tasks/images"
                  @uploading="onEditorUploading('reference', $event)"
                  @error="onEditorError"
                />
              </div>
              <SolutionIllustrations
                v-if="editorOpen"
                ref="solutionIllustrationsRef"
                v-model="form.reference_solution_md"
                :disabled="solutionGenerating"
                @busy="solutionIllustrationsBusy = $event"
              />
            </div>
          </div>
          <div class="admin-field answer-spec">
            <span class="answer-spec__title">Правила проверки ответа</span>
            <label>
              Тип проверки (kind)
              <select :value="answerSpec.kind" :disabled="kindSelectDisabled" @change="onKindChange">
                <option v-if="!answerSpec.kind" value="" disabled>Ответ не задан — выберите тип проверки</option>
                <option v-for="kind in kindOptions" :key="kind" :value="kind">{{ kindLabels[kind] }}</option>
              </select>
            </label>
            <p v-if="!form.kim_number_id" class="admin-hint">
              Сначала выберите номер КИМ, чтобы настроить правило проверки ответа.
            </p>
            <p v-else-if="kindSelectDisabled" class="admin-hint">
              Для развёрнутого ответа используется только тип extended.
            </p>
            <p v-if="!answerSpec.kind" class="admin-hint admin-hint--warn" role="status">
              Ответ не задан: правила проверки не настроены. Выберите тип проверки, чтобы заполнить ответ,
              или сохраните черновик как есть — опубликовать его без правил нельзя.
            </p>
            <p v-if="choiceAnswerError" class="admin-error" role="alert">{{ choiceAnswerError }}</p>
            <p v-if="formAnswerTypeChoice === 'short' && answerSpec.kind === 'extended'" class="answer-spec__warning" role="status">
              У номера КИМ краткий ответ, но задание настроено как развёрнутое. Проверьте номер КИМ или тип проверки.
            </p>
            <p v-if="unknownKeyList.length" class="answer-spec__warning" role="status">
              В answer_spec есть настройки, которые форма не отображает и сохранит без изменений:
              <code>{{ unknownKeyList.join(', ') }}</code>.
            </p>

            <div v-if="answerSpec.kind === 'number'" class="answer-spec__section">
              <div class="answer-spec__list">
                <span class="answer-spec__label">Допустимые ответы (accepted)</span>
                <div v-for="(item, index) in answerSpec.accepted" :key="'accepted-' + index" class="answer-spec__row">
                  <input v-model="answerSpec.accepted[index]" placeholder="Например, 2.5" />
                  <button type="button" class="secondary" :disabled="answerSpec.accepted.length <= 1" @click="answerSpec.accepted.splice(index, 1)">Удалить</button>
                </div>
                <button type="button" class="secondary" @click="answerSpec.accepted.push('')">Добавить ответ</button>
              </div>

              <div class="answer-spec__list">
                <span class="answer-spec__label">Единицы измерения (units)</span>
                <div v-for="(item, index) in answerSpec.units" :key="'unit-' + index" class="answer-spec__row">
                  <input v-model="answerSpec.units[index]" placeholder="Например, см" />
                  <button type="button" class="secondary" @click="answerSpec.units.splice(index, 1)">Удалить</button>
                </div>
                <button type="button" class="secondary" @click="answerSpec.units.push('')">Добавить единицу</button>
              </div>

              <div class="answer-spec__tolerance">
                <label class="answer-spec__check">
                  <input v-model="answerSpec.toleranceEnabled" type="checkbox" />
                  Задать допуск
                </label>
                <template v-if="answerSpec.toleranceEnabled">
                  <label>
                    Тип допуска
                    <select v-model="answerSpec.toleranceType">
                      <option value="absolute">Абсолютный</option>
                      <option value="relative">Относительный</option>
                    </select>
                  </label>
                  <label>
                    Значение допуска
                    <input v-model="answerSpec.toleranceValue" type="number" step="any" min="0" />
                  </label>
                </template>
              </div>
            </div>

            <div v-else-if="answerSpec.kind === 'text'" class="answer-spec__section">
              <div class="answer-spec__list">
                <span class="answer-spec__label">Допустимые ответы (accepted)</span>
                <div v-for="(item, index) in answerSpec.accepted" :key="'accepted-' + index" class="answer-spec__row">
                  <input v-model="answerSpec.accepted[index]" placeholder="Например, Москва" />
                  <button type="button" class="secondary" :disabled="answerSpec.accepted.length <= 1" @click="answerSpec.accepted.splice(index, 1)">Удалить</button>
                </div>
                <button type="button" class="secondary" @click="answerSpec.accepted.push('')">Добавить ответ</button>
              </div>
              <label class="answer-spec__check">
                <input v-model="answerSpec.case_sensitive" type="checkbox" />
                Учитывать регистр (case_sensitive)
              </label>
              <label class="answer-spec__check">
                <input v-model="answerSpec.ignore_yo" type="checkbox" />
                Не различать «ё» и «е» (ignore_yo)
              </label>
              <label class="answer-spec__check">
                <input v-model="answerSpec.ignore_hyphen" type="checkbox" />
                Не различать дефис и пробел (ignore_hyphen)
              </label>
            </div>

            <div v-else-if="answerSpec.kind === 'digits'" class="answer-spec__section">
              <div class="answer-spec__list">
                <span class="answer-spec__label">Допустимые ответы (accepted)</span>
                <div v-for="(item, index) in answerSpec.accepted" :key="'accepted-' + index" class="answer-spec__row">
                  <input v-model="answerSpec.accepted[index]" placeholder="Например, 1324" />
                  <button type="button" class="secondary" :disabled="answerSpec.accepted.length <= 1" @click="answerSpec.accepted.splice(index, 1)">Удалить</button>
                </div>
                <button type="button" class="secondary" @click="answerSpec.accepted.push('')">Добавить ответ</button>
              </div>
              <label>
                Количество цифр (length)
                <input v-model="answerSpec.length" type="number" step="1" min="0" placeholder="Без ограничения" />
              </label>
              <label class="answer-spec__check">
                <input v-model="answerSpec.order_matters" type="checkbox" />
                Порядок цифр важен (order_matters)
              </label>
            </div>

            <div v-else-if="answerSpec.kind === 'interval'" class="answer-spec__section">
              <div class="answer-spec__list">
                <span class="answer-spec__label">Допустимые ответы (accepted)</span>
                <div v-for="(item, index) in answerSpec.accepted" :key="'accepted-' + index" class="answer-spec__row">
                  <input v-model="answerSpec.accepted[index]" placeholder="Например, [-3;2]" />
                  <button type="button" class="secondary" :disabled="answerSpec.accepted.length <= 1" @click="answerSpec.accepted.splice(index, 1)">Удалить</button>
                </div>
                <button type="button" class="secondary" @click="answerSpec.accepted.push('')">Добавить ответ</button>
              </div>
            </div>

            <p v-else-if="answerSpec.kind === 'choice'" class="admin-hint">
              Правильные варианты отмечаются в карточках «Варианты ответа» ниже — форма соберёт option_ids автоматически.
            </p>
            <p v-else-if="answerSpec.kind === 'extended'" class="admin-hint">
              Для развёрнутого ответа правила проверки не требуются: ответ проверяет методист.
            </p>
          </div>
          <fieldset v-if="showOptions" class="admin-field">
            <legend>Варианты ответа (для choice)</legend>
            <div v-if="form.options.length" class="admin-option-list">
              <article v-for="(option, index) in form.options" :key="option.id" class="admin-option-card">
                <header class="admin-option-card__head">
                  <span class="admin-option-card__position">Вариант {{ option.position }}</span>
                  <label class="admin-option-card__correct">
                    <input v-model="option.is_correct" type="checkbox" />
                    Правильный
                  </label>
                  <button type="button" class="secondary" @click="removeOption(index)">Удалить вариант</button>
                </header>
                <div class="admin-option-card__body">
                  <label class="admin-option-card__field">
                    Содержимое (Markdown)
                    <textarea
                      :ref="(element) => setOptionInput(option.id, element)"
                      v-model="option.content_md"
                      rows="3"
                      placeholder="Текст варианта, формула $x^2$ или изображение"
                      @paste="onOptionPaste(option, $event)"
                      @drop.prevent="onOptionDrop(option, $event)"
                      @dragover.prevent
                    ></textarea>
                  </label>
                  <div class="admin-option-card__upload">
                    <label class="admin-option-card__file">
                      Загрузить изображение
                      <input
                        type="file"
                        accept="image/png,image/jpeg,image/gif,image/webp"
                        @change="onOptionFile(option, $event)"
                      />
                    </label>
                    <span class="admin-hint">Можно вставить из буфера обмена или перетащить файл в поле.</span>
                  </div>
                  <p v-if="optionErrors[option.id]" class="admin-error" role="alert">{{ optionErrors[option.id] }}</p>
                  <p v-if="optionUploads[option.id]" class="admin-hint" role="status">Загрузка изображения…</p>
                  <div v-if="optionImages(option).length" class="admin-option-thumbs">
                    <figure v-for="image in optionImages(option)" :key="image.url" class="admin-option-thumb">
                      <img :src="image.url" :alt="image.alt || ''" />
                      <figcaption>
                        <button type="button" class="secondary" @click="removeOptionImage(option, image)">Убрать</button>
                      </figcaption>
                    </figure>
                  </div>
                  <div class="admin-option-card__preview">
                    <span class="admin-hint">Предпросмотр</span>
                    <MarkdownView v-if="(option.content_md || '').trim()" :source="option.content_md" />
                    <p v-else class="admin-hint">Предпросмотр появится после ввода содержимого.</p>
                  </div>
                </div>
              </article>
            </div>
            <button type="button" class="secondary" @click="addOption">Добавить вариант</button>
          </fieldset>
        </form>

        <section
          v-if="editingId"
          class="task-history"
          aria-labelledby="task-history-title"
          :aria-busy="historyLoading || historyLoadingMore"
        >
          <h4 id="task-history-title" class="task-history__title">История изменений</h4>
          <p v-if="historyLoading" class="admin-hint" role="status">Загрузка истории…</p>
          <p v-else-if="historyError && !historyItems.length" class="admin-error" role="alert">{{ historyError }}</p>
          <p v-else-if="!historyItems.length" class="admin-hint">История изменений пока пуста.</p>
          <template v-else>
            <ol class="task-history__list">
              <li v-for="entry in historyItems" :key="entry.id" class="task-history__entry">
                <div class="task-history__meta">
                  <span class="task-history__time">{{ historyTime(entry.created_at) }}</span>
                  <span
                    class="task-history__author"
                    :class="{ 'task-history__author--missing': !entry.actor_email }"
                  >{{ historyAuthor(entry) }}</span>
                  <span class="admin-badge">{{ historyActionLabel(entry.action) }}</span>
                </div>
                <ul v-if="entry.changes && entry.changes.length" class="task-history__changes">
                  <li
                    v-for="(change, index) in entry.changes"
                    :key="historyChangeKey(entry, change, index)"
                    class="task-history__change"
                  >
                    <div class="task-history__field">{{ change.label }}</div>
                    <div class="task-history__pair">
                      <div class="task-history__side task-history__side--before">
                        <span class="task-history__caption">Было</span>
                        <pre class="task-history__value">{{ historyValue(change.before, isHistoryExpanded(historyChangeKey(entry, change, index))) }}</pre>
                      </div>
                      <div class="task-history__side task-history__side--after">
                        <span class="task-history__caption">Стало</span>
                        <pre class="task-history__value">{{ historyValue(change.after, isHistoryExpanded(historyChangeKey(entry, change, index))) }}</pre>
                      </div>
                    </div>
                    <button
                      v-if="isHistoryChangeLong(change)"
                      type="button"
                      class="secondary task-history__toggle"
                      :aria-expanded="isHistoryExpanded(historyChangeKey(entry, change, index))"
                      @click="toggleHistoryChange(historyChangeKey(entry, change, index))"
                    >
                      {{ isHistoryExpanded(historyChangeKey(entry, change, index)) ? 'Свернуть' : 'Показать полностью' }}
                    </button>
                  </li>
                </ul>
              </li>
            </ol>
            <div class="task-history__footer">
              <p v-if="historyError" class="admin-error" role="alert">{{ historyError }}</p>
              <button
                v-if="historyNextCursor"
                type="button"
                class="secondary task-history__more"
                :disabled="historyLoadingMore"
                @click="loadMoreHistory"
              >
                {{ historyLoadingMore ? 'Загрузка...' : 'Показать ещё' }}
              </button>
            </div>
          </template>
        </section>
      </div>

      <footer class="task-dialog__footer">
        <button
          type="button"
          class="admin-status-toggle task-dialog__footer-status"
          :class="`admin-status-toggle--${form.status}`"
          :title="`Следующий статус: ${nextStatusLabel()}`"
          :aria-label="`Статус: ${statusLabel(form.status)}. Нажмите, чтобы переключить на «${nextStatusLabel()}».`"
          @click="cycleStatus"
        >
          {{ statusLabel(form.status) }}
        </button>
        <button type="button" class="secondary" @click="requestClose">Отмена</button>
        <button type="submit" form="task-form" :disabled="saveDisabled">
          {{
            formUploading
              ? 'Загрузка...'
              : (solutionGenerating || solutionIllustrationsBusy ? 'Дождитесь генерации...' : 'Сохранить')
          }}
        </button>
      </footer>
    </article>
  </dialog>
</template>
