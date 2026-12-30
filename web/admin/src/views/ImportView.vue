<script setup>
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import { kimNumberLabel } from '../labels'
import { loadAllTopics, topicOptionLabel } from '../topics'
import MarkdownView from '../components/MarkdownView.vue'
import HelpButton from '../components/HelpButton.vue'

const route = useRoute()
const router = useRouter()
const role = ref('')
const jobs = ref([])
const items = ref([])
const itemsNextCursor = ref('')
const itemsLoadingMore = ref(false)
const loadedItemPages = ref(1)
const examYears = ref([])
const exams = ref([])
const loading = ref(true)
const itemsLoading = ref(false)
const error = ref('')
const selectedJob = ref(null)
const selectedItem = ref(null)
const card = ref(null)
const dialog = ref(null)
const saving = ref(false)
const confirmAnswerValue = ref('')
const confirming = ref(false)
const creatingDraft = ref(false)
const kimNumbers = ref([])
const topics = ref([])
const mappingForm = reactive({ answer_type: 'short', kim_number_id: '', topic_id: '' })
const savingMapping = ref(false)
const cloneForm = reactive({ source_exam_year_id: '', target_exam_year_id: '' })
const cloneResult = ref(null)
const cloning = ref(false)
const refreshing = ref(false)
let pollTimer = null
let itemsRequestSeq = 0
const pollInterval = 5000

const jobFilters = reactive({ status: '', kind: '', exam_year_id: '', unfinished: true })
const itemFilters = reactive({ status: '', source: '', min_score: '', incomplete: false })
const createFormDefaults = {
  kind: 'fipi_scan',
  source_bank: 'ege',
  exam_year_id: '',
  page_size: 50,
  delay_ms: 1000,
  max_attempts: 3,
  max_items_per_day: 0,
  concurrency: 1,
  use_external_answer: false,
  project_guid: '',
  list_url: '',
  sdamgia_url: '',
  kes_codes: '',
  page_from: 1,
  page_to: 0
}
const createForm = reactive({ ...createFormDefaults })

let routeSyncTimer = null

const kindLabels = { fipi_scan: 'Обход ФИПИ', sdamgia_sync: 'Синхронизация решений' }
const bankLabels = { ege: 'ЕГЭ', oge: 'ОГЭ' }
const statusLabels = {
  pending: 'Ожидает',
  running: 'Выполняется',
  paused: 'Пауза',
  completed: 'Завершена',
  failed: 'Ошибка',
  cancelled: 'Отменена'
}
const itemStatusLabels = {
  pending: 'Ожидает',
  fetched: 'Получен',
  parsed: 'Разобран',
  mapped: 'Сопоставлен',
  awaiting_answer: 'Ожидает ответа',
  verified: 'Подтверждён',
  needs_review: 'Требует проверки',
  imported: 'Импортирован',
  duplicate: 'Дубликат',
  failed: 'Ошибка'
}

const isAdmin = computed(() => role.value === 'admin')
const canDecide = computed(() => ['methodist', 'admin'].includes(role.value))
const canControl = computed(() => isAdmin.value)
const hasActiveJobs = computed(() => jobs.value.some((job) => ['pending', 'running'].includes(job.status)))
const displayedJobs = computed(() => {
  if (!selectedJob.value || jobs.value.some((job) => job.id === selectedJob.value.id)) {
    return jobs.value
  }
  // Выбранная работа остаётся в списке, даже если завершилась и не проходит фильтр.
  return [selectedJob.value, ...jobs.value]
})
const remaining = computed(() => {
  if (!selectedJob.value) {
    return 0
  }
  return Math.max(0, selectedJob.value.total - selectedJob.value.processed)
})
const proposedMatches = computed(() => (card.value?.matches || []).filter((match) => match.status === 'proposed'))

const draftUnavailableReason = computed(() => {
  const item = card.value?.item
  if (!item || item.task_id) return ''
  if (!item.answer_type) return 'Сначала сохраните тип ответа в сопоставлении — без него черновик без ответа создать нельзя.'
  if (!item.kim_number_id) return 'Сначала сохраните номер КИМ в сопоставлении — без него черновик без ответа создать нельзя.'
  if (!item.topic_id) return 'Сначала сохраните тему в сопоставлении — без неё черновик без ответа создать нельзя.'
  return ''
})

const canCreateDraft = computed(() => !draftUnavailableReason.value)

const examYearLabels = computed(() => {
  const examTitles = {}
  for (const exam of exams.value) examTitles[exam.id] = exam.title
  const map = {}
  for (const year of examYears.value) {
    const title = examTitles[year.exam_id]
    map[year.id] = title ? `${title} — ${year.year}` : String(year.year)
  }
  return map
})

function label(dictionary, value) {
  return dictionary[value] || value || '—'
}

function canRetryItem(item) {
  if (!item) return false
  if (['needs_review', 'failed', 'imported', 'duplicate'].includes(item.status)) return true
  return item.status === 'verified' && !item.task_id
}

function itemReason(item) {
  if (!item) return ''
  // У элемента с созданным заданием причина проверки уже отработана:
  // показываем только актуальную ошибку, если она есть.
  if (item.task_id) return item.error || ''
  return item.review_reason || item.error || ''
}

function itemKimLabel(item) {
  if (!item?.kim_number_id) return '—'
  const number = kimNumbers.value.find((row) => row.id === item.kim_number_id)
  return number ? kimNumberLabel(number) : item.kim_number_id
}

function itemTopicLabel(item) {
  if (!item?.topic_id) return '—'
  const topic = topics.value.find((row) => row.id === item.topic_id)
  return topic ? topicOptionLabel(topic) : item.topic_id
}

function canEditMapping(item) {
  if (!item || item.task_id) return false
  return ['needs_review', 'mapped', 'awaiting_answer', 'verified'].includes(item.status)
}

function formatDate(value) {
  return value ? new Date(value).toLocaleString('ru-RU') : '—'
}

async function loadRole() {
  try {
    const data = await api('/me')
    role.value = data.role || ''
  } catch (err) {
    role.value = ''
  }
}

async function loadExamYears() {
  try {
    const [years, examList] = await Promise.all([
      api('/admin/exam-years?limit=200'),
      api('/admin/exams?limit=200')
    ])
    examYears.value = years.items || []
    exams.value = examList.items || []
  } catch (err) {
    error.value = err.message
  }
}

async function loadJobs(silent = false) {
  if (!silent) {
    loading.value = true
    error.value = ''
  }
  try {
    const params = new URLSearchParams({ limit: '100' })
    if (jobFilters.status) params.set('status', jobFilters.status)
    if (jobFilters.kind) params.set('kind', jobFilters.kind)
    if (jobFilters.exam_year_id) params.set('exam_year_id', jobFilters.exam_year_id)
    if (jobFilters.unfinished) params.set('unfinished', 'true')
    const data = await api('/admin/import/jobs?' + params.toString())
    jobs.value = data.items || []
    if (selectedJob.value) {
      const listed = jobs.value.find((job) => job.id === selectedJob.value.id)
      if (listed) {
        selectedJob.value = listed
      } else {
        try {
          selectedJob.value = await api(`/admin/import/jobs/${selectedJob.value.id}`)
        } catch (err) {
          if (err.status === 404) {
            selectedJob.value = null
            items.value = []
            itemsNextCursor.value = ''
            loadedItemPages.value = 1
          }
        }
      }
    }
  } catch (err) {
    error.value = err.message
  } finally {
    loading.value = false
  }
}

async function loadPreset() {
  const yearID = createForm.exam_year_id.trim()
  if (!yearID) {
    return
  }
  try {
    const preset = await api(`/admin/import/presets?exam_year_id=${encodeURIComponent(yearID)}`)
    if (preset.project_guid) {
      createForm.project_guid = preset.project_guid
    }
    if (preset.list_url) {
      createForm.list_url = preset.list_url
    }
    if (preset.sdamgia_url) {
      createForm.sdamgia_url = preset.sdamgia_url
    }
    if (preset.source_bank) {
      createForm.source_bank = preset.source_bank
    }
  } catch (err) {
    error.value = err.message
  }
}

async function createJob() {
  error.value = ''
  saving.value = true
  try {
    const payload = {
      kind: createForm.kind,
      exam_year_id: createForm.exam_year_id,
      settings: {
        page_size: Number(createForm.page_size),
        delay_ms: Number(createForm.delay_ms),
        max_attempts: Number(createForm.max_attempts),
        max_items_per_day: Number(createForm.max_items_per_day),
        concurrency: Number(createForm.concurrency),
        use_external_answer: createForm.use_external_answer,
        source_bank: createForm.source_bank,
        project_guid: createForm.project_guid,
        list_url: createForm.list_url,
        sdamgia_url: createForm.sdamgia_url,
        kes_codes: createForm.kes_codes ? createForm.kes_codes.split(',').map((value) => value.trim()).filter(Boolean) : [],
        page_from: Number(createForm.page_from),
        page_to: Number(createForm.page_to)
      }
    }
    await api('/admin/import/jobs', { method: 'POST', body: JSON.stringify(payload) })
    await loadJobs()
  } catch (err) {
    error.value = err.message
  } finally {
    saving.value = false
  }
}

async function cloneYear() {
  error.value = ''
  cloning.value = true
  cloneResult.value = null
  try {
    cloneResult.value = await api('/admin/import/clone-year', {
      method: 'POST',
      body: JSON.stringify({
        source_exam_year_id: cloneForm.source_exam_year_id.trim(),
        target_exam_year_id: cloneForm.target_exam_year_id.trim()
      })
    })
  } catch (err) {
    error.value = err.message
  } finally {
    cloning.value = false
  }
}

async function control(action) {
  if (!selectedJob.value) {
    return
  }
  error.value = ''
  try {
    await api(`/admin/import/jobs/${selectedJob.value.id}/${action}`, { method: 'POST' })
    await loadJobs()
    if (selectedJob.value) {
      await selectJob(selectedJob.value)
    }
  } catch (err) {
    error.value = err.message
  }
}

async function selectJob(job) {
  selectedJob.value = job
  await loadItems()
}

async function restoreJob(jobID) {
  let job = jobs.value.find((item) => item.id === jobID)
  if (!job) {
    try {
      job = await api(`/admin/import/jobs/${jobID}`)
    } catch (err) {
      error.value = err.message
      return
    }
  }
  selectedJob.value = job
  await loadItems()
}

async function removeJob(job) {
  if (!window.confirm('Удалить работу импорта? Элементы очереди будут удалены.')) {
    return
  }
  error.value = ''
  try {
    await api(`/admin/import/jobs/${job.id}`, { method: 'DELETE' })
    if (selectedJob.value?.id === job.id) {
      selectedJob.value = null
      items.value = []
      itemsNextCursor.value = ''
      loadedItemPages.value = 1
    }
    await loadJobs()
  } catch (err) {
    error.value = err.message
  }
}

async function fetchItemsPage(jobID, cursor = '') {
  const params = new URLSearchParams({ limit: '200' })
  if (cursor) params.set('cursor', cursor)
  if (itemFilters.status) params.set('status', itemFilters.status)
  if (itemFilters.source) params.set('source', itemFilters.source)
  if (itemFilters.min_score) params.set('min_score', itemFilters.min_score)
  if (itemFilters.incomplete) params.set('incomplete', 'true')
  const data = await api(`/admin/import/jobs/${jobID}/items?` + params.toString())
  return { items: data.items || [], nextCursor: data.next_cursor || '' }
}

async function loadItems(silent = false) {
  if (!selectedJob.value) {
    return
  }
  const jobID = selectedJob.value.id
  const requestId = ++itemsRequestSeq
  const targetPages = silent ? Math.max(1, loadedItemPages.value) : 1
  if (!silent) {
    itemsLoading.value = true
    error.value = ''
  }
  try {
    const collected = []
    const seen = new Set()
    let cursor = ''
    let pages = 0
    let hasMore = false
    for (let index = 0; index < targetPages; index += 1) {
      const page = await fetchItemsPage(jobID, cursor)
      if (requestId !== itemsRequestSeq || selectedJob.value?.id !== jobID) {
        return
      }
      for (const item of page.items) {
        if (seen.has(item.id)) continue
        seen.add(item.id)
        collected.push(item)
      }
      pages += 1
      hasMore = Boolean(page.nextCursor)
      cursor = page.nextCursor
      if (!cursor) {
        break
      }
    }
    if (requestId !== itemsRequestSeq || selectedJob.value?.id !== jobID) {
      return
    }
    items.value = collected
    itemsNextCursor.value = hasMore ? cursor : ''
    loadedItemPages.value = pages
  } catch (err) {
    if (requestId === itemsRequestSeq) {
      error.value = err.message
    }
  } finally {
    itemsLoading.value = false
  }
}

async function loadMoreItems() {
  if (!selectedJob.value || !itemsNextCursor.value || itemsLoadingMore.value) {
    return
  }
  const jobID = selectedJob.value.id
  const requestId = ++itemsRequestSeq
  itemsLoadingMore.value = true
  error.value = ''
  try {
    const page = await fetchItemsPage(jobID, itemsNextCursor.value)
    if (requestId !== itemsRequestSeq || selectedJob.value?.id !== jobID) {
      return
    }
    const seen = new Set(items.value.map((item) => item.id))
    items.value = [...items.value, ...page.items.filter((item) => !seen.has(item.id))]
    itemsNextCursor.value = page.nextCursor
    loadedItemPages.value += 1
  } catch (err) {
    if (requestId === itemsRequestSeq) {
      error.value = err.message
    }
  } finally {
    itemsLoadingMore.value = false
  }
}

async function loadMappingRefs(item) {
  const examYearID = item.exam_year_id || selectedJob.value?.exam_year_id
  if (!examYearID) return
  const year = examYears.value.find((row) => row.id === examYearID)
  if (!year) return
  const [numbers, topicList] = await Promise.all([
    api(`/admin/kim-numbers?exam_year_id=${encodeURIComponent(examYearID)}&limit=200`),
    loadAllTopics({ exam_id: year.exam_id })
  ])
  kimNumbers.value = numbers.items || []
  topics.value = topicList || []
}

function syncMappingForm(item) {
  mappingForm.answer_type = item.answer_type || 'short'
  mappingForm.kim_number_id = item.kim_number_id || ''
  mappingForm.topic_id = item.topic_id || ''
}

async function openItem(item) {
  error.value = ''
  confirmAnswerValue.value = ''
  try {
    const [loadedCard] = await Promise.all([
      api(`/admin/import/items/${item.id}`),
      loadMappingRefs(item)
    ])
    card.value = loadedCard
    syncMappingForm(card.value.item)
    dialog.value?.showModal()
  } catch (err) {
    error.value = err.message
  }
}

function closeDialog() {
  dialog.value?.close()
}

function onDialogClose() {
  card.value = null
}

async function saveMapping() {
  if (!card.value) return
  error.value = ''
  savingMapping.value = true
  try {
    await api(`/admin/import/items/${card.value.item.id}/mapping`, {
      method: 'PUT',
      body: JSON.stringify({
        answer_type: mappingForm.answer_type,
        kim_number_id: mappingForm.kim_number_id,
        topic_id: mappingForm.topic_id
      })
    })
    await loadItems()
    card.value = await api(`/admin/import/items/${card.value.item.id}`)
    syncMappingForm(card.value.item)
  } catch (err) {
    error.value = err.message
  } finally {
    savingMapping.value = false
  }
}

function openTaskEditor(taskID) {
  closeDialog()
  return router.push({ path: '/tasks', query: { task_id: taskID } })
}

async function confirmAnswer() {
  if (!card.value || confirming.value || creatingDraft.value) return
  error.value = ''
  confirming.value = true
  try {
    const item = await api(`/admin/import/items/${card.value.item.id}/confirm`, {
      method: 'POST',
      body: JSON.stringify({ answer: confirmAnswerValue.value })
    })
    confirmAnswerValue.value = ''
    if (item?.task_id) {
      await openTaskEditor(item.task_id)
      return
    }
    await loadItems()
    card.value = await api(`/admin/import/items/${card.value.item.id}`)
    syncMappingForm(card.value.item)
  } catch (err) {
    error.value = err.message
  } finally {
    confirming.value = false
  }
}

async function createDraft() {
  if (!card.value || !canCreateDraft.value || creatingDraft.value || confirming.value) return
  error.value = ''
  creatingDraft.value = true
  try {
    const item = await api(`/admin/import/items/${card.value.item.id}/draft`, { method: 'POST' })
    if (item?.task_id) {
      await openTaskEditor(item.task_id)
      return
    }
    await loadItems()
    card.value = await api(`/admin/import/items/${card.value.item.id}`)
    syncMappingForm(card.value.item)
  } catch (err) {
    error.value = err.message
  } finally {
    creatingDraft.value = false
  }
}

async function retryItem(item) {  if (item.status === 'imported' && !window.confirm('Повторный импорт удалит текущий черновик задания и создаст его заново. Продолжить?')) {
    return
  }
  error.value = ''
  try {
    await api(`/admin/import/items/${item.id}/retry`, { method: 'POST' })
    await loadJobs(true)
    await loadItems()
    if (card.value) {
      card.value = await api(`/admin/import/items/${card.value.item.id}`)
      syncMappingForm(card.value.item)
    }
  } catch (err) {
    error.value = err.message
  }
}

async function decide(match, status) {
  error.value = ''
  try {
    await api(`/admin/import/matches/${match.id}/decide`, {
      method: 'POST',
      body: JSON.stringify({ status })
    })
    if (card.value) {
      card.value = await api(`/admin/import/items/${card.value.item.id}`)
    }
  } catch (err) {
    error.value = err.message
  }
}

async function refresh() {
  if (refreshing.value) {
    return
  }
  refreshing.value = true
  error.value = ''
  try {
    await loadJobs(true)
    if (selectedJob.value) {
      await loadItems(true)
    }
  } finally {
    refreshing.value = false
  }
}

function startPolling() {
  stopPolling()
  pollTimer = setInterval(() => {
    if (hasActiveJobs.value) {
      refresh()
    }
  }, pollInterval)
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

function queryString(key) {
  const value = route.query[key]
  if (Array.isArray(value)) {
    return value.length > 0 ? String(value[0]) : ''
  }
  return value === undefined || value === null ? '' : String(value)
}

function queryNumber(key, fallback) {
  const raw = queryString(key)
  if (raw === '') {
    return fallback
  }
  const value = Number(raw)
  return Number.isFinite(value) ? value : fallback
}

function queryKey(query) {
  return Object.keys(query)
    .filter((key) => query[key] !== undefined && query[key] !== null && query[key] !== '')
    .sort()
    .map((key) => `${key}=${String(query[key])}`)
    .join('&')
}

function buildRouteQuery() {
  const query = {}
  const set = (key, value) => {
    if (value !== '' && value !== null && value !== undefined) {
      query[key] = String(value)
    }
  }
  if (createForm.kind !== createFormDefaults.kind) set('kind', createForm.kind)
  if (createForm.source_bank !== createFormDefaults.source_bank) set('source_bank', createForm.source_bank)
  if (createForm.exam_year_id) set('year_id', createForm.exam_year_id)
  if (createForm.project_guid) set('project_guid', createForm.project_guid)
  if (createForm.list_url) set('list_url', createForm.list_url)
  if (createForm.sdamgia_url) set('sdamgia_url', createForm.sdamgia_url)
  if (createForm.kes_codes) set('kes_codes', createForm.kes_codes)
  if (createForm.page_from !== createFormDefaults.page_from) set('page_from', createForm.page_from)
  if (createForm.page_to !== createFormDefaults.page_to) set('page_to', createForm.page_to)
  if (createForm.page_size !== createFormDefaults.page_size) set('page_size', createForm.page_size)
  if (createForm.delay_ms !== createFormDefaults.delay_ms) set('delay_ms', createForm.delay_ms)
  if (createForm.max_attempts !== createFormDefaults.max_attempts) set('max_attempts', createForm.max_attempts)
  if (createForm.max_items_per_day !== createFormDefaults.max_items_per_day) {
    set('max_items_per_day', createForm.max_items_per_day)
  }
  if (createForm.concurrency !== createFormDefaults.concurrency) set('concurrency', createForm.concurrency)
  if (createForm.use_external_answer) set('use_external_answer', 'true')

  if (jobFilters.status) set('job_status', jobFilters.status)
  if (jobFilters.kind) set('job_kind', jobFilters.kind)
  if (jobFilters.exam_year_id) set('exam_year_id', jobFilters.exam_year_id)
  // Незавершённые включены по умолчанию, в адресе отмечаем только снятую галочку.
  if (!jobFilters.unfinished) set('unfinished', 'false')

  if (selectedJob.value) set('job_id', selectedJob.value.id)
  if (itemFilters.status) set('item_status', itemFilters.status)
  if (itemFilters.source) set('item_source', itemFilters.source)
  if (itemFilters.min_score !== '') set('min_score', itemFilters.min_score)
  if (itemFilters.incomplete) set('incomplete', 'true')
  return query
}

function applyRouteQuery() {
  const kind = queryString('kind')
  createForm.kind = Object.hasOwn(kindLabels, kind) ? kind : createFormDefaults.kind
  const sourceBank = queryString('source_bank')
  createForm.source_bank = ['ege', 'oge'].includes(sourceBank) ? sourceBank : createFormDefaults.source_bank
  createForm.exam_year_id = queryString('year_id')
  createForm.project_guid = queryString('project_guid')
  createForm.list_url = queryString('list_url')
  createForm.sdamgia_url = queryString('sdamgia_url')
  createForm.kes_codes = queryString('kes_codes')
  createForm.page_from = queryNumber('page_from', createFormDefaults.page_from)
  createForm.page_to = queryNumber('page_to', createFormDefaults.page_to)
  createForm.page_size = queryNumber('page_size', createFormDefaults.page_size)
  createForm.delay_ms = queryNumber('delay_ms', createFormDefaults.delay_ms)
  createForm.max_attempts = queryNumber('max_attempts', createFormDefaults.max_attempts)
  createForm.max_items_per_day = queryNumber('max_items_per_day', createFormDefaults.max_items_per_day)
  createForm.concurrency = queryNumber('concurrency', createFormDefaults.concurrency)
  createForm.use_external_answer = queryString('use_external_answer') === 'true'

  const jobStatus = queryString('job_status')
  jobFilters.status = Object.hasOwn(statusLabels, jobStatus) ? jobStatus : ''
  const jobKind = queryString('job_kind')
  jobFilters.kind = Object.hasOwn(kindLabels, jobKind) ? jobKind : ''
  jobFilters.exam_year_id = queryString('exam_year_id')
  jobFilters.unfinished = queryString('unfinished') !== 'false'

  const itemStatus = queryString('item_status')
  itemFilters.status = Object.hasOwn(itemStatusLabels, itemStatus) ? itemStatus : ''
  itemFilters.source = queryString('item_source')
  itemFilters.min_score = queryString('min_score')
  itemFilters.incomplete = queryString('incomplete') === 'true'
}

function scheduleRouteSync() {
  if (routeSyncTimer) {
    clearTimeout(routeSyncTimer)
  }
  routeSyncTimer = setTimeout(() => {
    routeSyncTimer = null
    const query = buildRouteQuery()
    if (queryKey(query) === queryKey(route.query)) {
      return
    }
    router.replace({ query })
  }, 100)
}

watch(createForm, scheduleRouteSync, { deep: true })
watch(jobFilters, scheduleRouteSync, { deep: true })
watch(itemFilters, scheduleRouteSync, { deep: true })
watch(() => selectedJob.value?.id || '', scheduleRouteSync)

watch(
  () => route.query,
  async () => {
    const previousJobFilters = JSON.stringify(jobFilters)
    const previousItemFilters = JSON.stringify(itemFilters)
    const previousJobID = selectedJob.value?.id || ''
    applyRouteQuery()
    const jobID = queryString('job_id')
    if (JSON.stringify(jobFilters) !== previousJobFilters) {
      await loadJobs()
    }
    if (!jobID) {
      if (selectedJob.value) {
        selectedJob.value = null
        items.value = []
        itemsNextCursor.value = ''
        loadedItemPages.value = 1
      }
      return
    }
    if (jobID !== previousJobID || !selectedJob.value) {
      await restoreJob(jobID)
      return
    }
    if (JSON.stringify(itemFilters) !== previousItemFilters && selectedJob.value) {
      await loadItems()
    }
  },
)

onMounted(async () => {
  applyRouteQuery()
  await loadRole()
  await loadExamYears()
  await loadJobs()
  const jobID = queryString('job_id')
  if (jobID) {
    await restoreJob(jobID)
  }
  startPolling()
})

onUnmounted(() => {
  stopPolling()
  if (routeSyncTimer) {
    clearTimeout(routeSyncTimer)
    routeSyncTimer = null
  }
})
</script>

<template>
  <h2>Импорт</h2>
  <p v-if="error" class="admin-error" role="alert">{{ error }}</p>

  <section v-if="isAdmin" class="admin-panel">
    <h3>Новая работа</h3>
    <form class="admin-form" @submit.prevent="createJob">
      <label>
        Вид
        <select v-model="createForm.kind">
          <option v-for="(text, value) in kindLabels" :key="value" :value="value">{{ text }}</option>
        </select>
      </label>
      <label>
        Банк ФИПИ
        <select v-model="createForm.source_bank">
          <option value="ege">ЕГЭ (ege.fipi.ru)</option>
          <option value="oge">ОГЭ (oge.fipi.ru)</option>
        </select>
      </label>
      <label>
        Учебный год
        <select v-model="createForm.exam_year_id" required @change="loadPreset">
          <option value="" disabled>Выберите учебный год</option>
          <option v-for="year in examYears" :key="year.id" :value="year.id">{{ examYearLabels[year.id] }}</option>
        </select>
      </label>
      <label>
        Проект банка ФИПИ (proj)
        <input v-model="createForm.project_guid" placeholder="Значение параметра proj из адреса банка" />
        <small>Сохраняется для выбранного трека и подставляется в следующие работы.</small>
      </label>
      <label>
        Шаблон ссылки списка
        <input v-model="createForm.list_url" placeholder="https://oge.fipi.ru/bank/questions.php?proj={project}&page={page}" />
        <small>Можно вставить готовую ссылку банка: страница и размер подставятся из полей ниже.</small>
      </label>
      <label>
        Банк решений для определения номера задания
        <input v-model="createForm.sdamgia_url" placeholder="https://oge.sdamgia.ru" />
        <small>Если задан, номер задания варианта определяется поиском во внешнем банке решений и сохраняется для трека. Для ЕГЭ профиля — https://math-ege.sdamgia.ru, для базы — https://mathb-ege.sdamgia.ru.</small>
      </label>
      <label>
        Разделы КЭС для импорта
        <input v-model="createForm.kes_codes" placeholder="1.1, 1.2" />
        <small>Фильтр списка: импортируются только задания из этих разделов кодификатора. Пусто — все задания. Это не разметка задания, а отбор при загрузке.</small>
      </label>
      <label>
        Со страницы
        <input v-model.number="createForm.page_from" type="number" min="1" />
      </label>
      <label>
        По страницу
        <input v-model.number="createForm.page_to" type="number" min="0" placeholder="0 — до конца" />
      </label>
      <label>
        Размер страницы
        <input v-model.number="createForm.page_size" type="number" min="1" max="200" />
      </label>
      <label>
        Задержка, мс
        <input v-model.number="createForm.delay_ms" type="number" min="0" />
      </label>
      <label>
        Попыток
        <input v-model.number="createForm.max_attempts" type="number" min="1" max="10" />
      </label>
      <label>
        Заданий в сутки
        <input v-model.number="createForm.max_items_per_day" type="number" min="0" />
      </label>
      <label>
        Параллельность
        <input v-model.number="createForm.concurrency" type="number" min="1" max="4" />
      </label>
      <label class="admin-field">
        <input v-model="createForm.use_external_answer" type="checkbox" />
        Использовать внешний ответ для подтверждения
      </label>
      <button type="submit" :disabled="saving">{{ saving ? 'Создание...' : 'Создать работу' }}</button>
    </form>
  </section>

  <section class="admin-panel">
    <h3>Работы импорта</h3>
    <p class="review-work__meta">
      Пока есть активная работа, список обновляется автоматически каждые {{ pollInterval / 1000 }} секунд.
      <button type="button" class="secondary" :disabled="refreshing" @click="refresh">Обновить</button>
    </p>
    <form class="admin-form" @submit.prevent="loadJobs">
      <label>
        Статус работы
        <select v-model="jobFilters.status">
          <option value="">Все</option>
          <option v-for="(text, value) in statusLabels" :key="value" :value="value">{{ text }}</option>
        </select>
      </label>
      <label>
        Вид
        <select v-model="jobFilters.kind">
          <option value="">Все</option>
          <option v-for="(text, value) in kindLabels" :key="value" :value="value">{{ text }}</option>
        </select>
      </label>
      <label>
        Учебный год
        <select v-model="jobFilters.exam_year_id">
          <option value="">Все годы</option>
          <option v-for="year in examYears" :key="year.id" :value="year.id">{{ examYearLabels[year.id] }}</option>
        </select>
      </label>
      <label class="admin-field">
        <input v-model="jobFilters.unfinished" type="checkbox" />
        Незавершённые
      </label>
      <button type="submit">Применить</button>
    </form>

    <p v-if="loading" aria-busy="true">Загрузка...</p>
    <p v-else-if="displayedJobs.length === 0">Работ импорта нет. Создайте работу, чтобы начать наполнение банка.</p>
    <table v-else>
      <thead>
        <tr><th>Вид</th><th>Банк</th><th>Состояние</th><th>Прогресс</th><th>Подтверждено</th><th>Проверка</th><th>Ошибки</th><th>Предел</th><th></th></tr>
      </thead>
      <tbody>
        <tr v-for="job in displayedJobs" :key="job.id">
          <td>{{ label(kindLabels, job.kind) }}</td>
          <td>{{ label(bankLabels, job.settings?.source_bank || 'ege') }}</td>
          <td :title="job.last_error || ''">
            <span class="admin-status-inline">
              <span v-if="job.status === 'pending'" class="admin-spinner" aria-hidden="true"></span>
              {{ label(statusLabels, job.status) }}
            </span>
          </td>
          <td>{{ job.processed }} / {{ job.total }}</td>
          <td>{{ job.verified }}</td>
          <td>{{ job.needs_review }}</td>
          <td>{{ job.failed }}</td>
          <td>
            <span v-if="job.limit_reached" class="admin-badge admin-badge--warn">достигнут</span>
            <span v-else>—</span>
          </td>
          <td class="admin-actions">
            <button @click="selectJob(job)">Элементы</button>
            <button v-if="isAdmin && ['pending', 'failed'].includes(job.status)" @click="selectedJob = job; control('start')">Запустить</button>
            <button v-if="isAdmin && job.status === 'running'" @click="selectedJob = job; control('pause')">Пауза</button>
            <button v-if="isAdmin && job.status === 'paused'" @click="selectedJob = job; control('resume')">Продолжить</button>
            <button v-if="canControl && ['pending', 'running', 'paused'].includes(job.status)" class="secondary" @click="selectedJob = job; control('cancel')">Отменить</button>
            <button v-if="isAdmin && job.processed === 0 && job.status !== 'running'" class="secondary" @click="removeJob(job)">Удалить</button>
          </td>
        </tr>
      </tbody>
    </table>
  </section>

  <section v-if="selectedJob" class="admin-panel">
    <h3>Элементы работы</h3>
    <p class="review-work__meta">
      Состояние:
      <span class="admin-status-inline">
        <span v-if="selectedJob.status === 'pending'" class="admin-spinner" aria-hidden="true"></span>
        {{ label(statusLabels, selectedJob.status) }}
      </span>
      · обновлено: {{ formatDate(selectedJob.updated_at) }} ·
      страница: {{ selectedJob.cursor?.page ?? 0 }}
    </p>
    <p v-if="selectedJob.status === 'running'" class="admin-notice" role="status">
      Работа выполняется. Прогресс и ошибки обновляются автоматически каждые {{ pollInterval / 1000 }} секунд.
    </p>
    <p v-if="selectedJob.status === 'completed' && selectedJob.total === 0" class="admin-notice" role="status">
      Новых элементов не найдено: задания выбранных страниц уже есть в очереди импорта или страницы пусты.
      Увеличьте «По страницу» или измените «Со страницы», чтобы продолжить обход.
    </p>
    <p v-if="selectedJob.last_error" class="admin-error" role="alert">{{ selectedJob.last_error }}</p>
    <p v-if="isAdmin && selectedJob.status === 'failed'" class="admin-actions">
      <button @click="control('start')">Запустить снова</button>
    </p>
    <p v-if="selectedJob.limit_reached" class="admin-notice" role="status">
      Работа остановлена по суточному пределу. Осталось элементов: {{ remaining }}.
    </p>
    <p class="review-work__meta">
      Обработано: {{ selectedJob.processed }} · подтверждено: {{ selectedJob.verified }} ·
      на проверке: {{ selectedJob.needs_review }} · ошибок: {{ selectedJob.failed }}
    </p>
    <form class="admin-form" @submit.prevent="loadItems">
      <label>
        Статус элемента
        <select v-model="itemFilters.status">
          <option value="">Все</option>
          <option v-for="(text, value) in itemStatusLabels" :key="value" :value="value">{{ text }}</option>
        </select>
      </label>
      <label>
        Источник
        <input v-model="itemFilters.source" placeholder="fipi" />
      </label>
      <label>
        Минимальное сходство
        <input v-model="itemFilters.min_score" type="number" min="0" max="1" step="0.05" />
      </label>
      <label class="admin-field">
        <input v-model="itemFilters.incomplete" type="checkbox" />
        Только неполные
      </label>
      <button type="submit">Применить</button>
    </form>

    <p v-if="itemsLoading" aria-busy="true">Загрузка...</p>
    <p v-else-if="items.length === 0">Элементов с такими условиями нет.</p>
    <template v-else>
      <p class="review-work__meta">Показано: {{ items.length }} из {{ selectedJob.total }}</p>
      <p class="admin-hint">Синим подсвечены неполные элементы, красным — элементы с ошибкой обработки.</p>
      <table>
        <thead><tr><th>№</th><th>Источник</th><th>Статус</th><th>Тип</th><th>Причина</th><th></th></tr></thead>
        <tbody>
          <tr v-for="(item, index) in items" :key="item.id" :class="{ 'admin-row--staged': item.incomplete, 'admin-row--error': item.status === 'failed' }">
            <td>{{ index + 1 }}</td>
            <td>
              {{ item.source }} ·
              <a v-if="item.source_url" :href="item.source_url" target="_blank" rel="noopener noreferrer">{{ item.external_id || item.source_url }}</a>
              <span v-else>{{ item.external_id }}</span>
            </td>
            <td>
              <span class="admin-status-inline">
                <span v-if="item.status === 'pending'" class="admin-spinner" aria-hidden="true"></span>
                {{ label(itemStatusLabels, item.status) }}
              </span>
              <span v-if="item.incomplete && item.task_id" class="admin-badge admin-badge--warn" title="У созданного задания не заданы правила проверки ответа или не хватает эталона и опубликованной рубрики">Неполное задание</span>
              <span v-else-if="item.incomplete" class="admin-badge admin-badge--staged" title="Элемент импорта ещё не стал заданием">Ещё не задание</span>
            </td>
            <td>{{ item.answer_type || '—' }}</td>
            <td>{{ itemReason(item) || '—' }}</td>
            <td class="admin-actions">
              <button @click="openItem(item)">Открыть</button>
              <router-link
                v-if="item.task_id"
                class="admin-task-edit-link"
                :to="{ path: '/tasks', query: { task_id: item.task_id } }"
                target="_blank"
                rel="noopener noreferrer"
              >Редактировать задание</router-link>
              <button v-if="canRetryItem(item)" class="secondary" @click="retryItem(item)">Повторить</button>
            </td>
          </tr>
        </tbody>
      </table>
      <p v-if="itemsNextCursor" class="admin-actions">
        <button type="button" class="secondary" :disabled="itemsLoadingMore" @click="loadMoreItems">
          {{ itemsLoadingMore ? 'Загрузка...' : 'Показать ещё' }}
        </button>
      </p>
    </template>
  </section>

  <section v-if="isAdmin" class="admin-panel">
    <h3>Перенос года <HelpButton section="admin-year-transition" inline /></h3>
    <p class="review-work__meta">
      Копирует задания, рубрики и шкалу перевода из прошлого года в новый. Задания создаются черновиками.
    </p>
    <form class="admin-form" @submit.prevent="cloneYear">
      <label>
        Исходный год
        <select v-model="cloneForm.source_exam_year_id" required>
          <option value="" disabled>Выберите прошлый учебный год</option>
          <option v-for="year in examYears" :key="year.id" :value="year.id">{{ examYearLabels[year.id] }}</option>
        </select>
      </label>
      <label>
        Новый год
        <select v-model="cloneForm.target_exam_year_id" required>
          <option value="" disabled>Выберите новый учебный год</option>
          <option v-for="year in examYears" :key="year.id" :value="year.id">{{ examYearLabels[year.id] }}</option>
        </select>
      </label>
      <button type="submit" :disabled="cloning">{{ cloning ? 'Перенос...' : 'Перенести' }}</button>
    </form>
    <div v-if="cloneResult" class="admin-notice" role="status">
      <p>
        Скопировано заданий: {{ cloneResult.tasks_copied }} · пропущено: {{ cloneResult.tasks_skipped }} ·
        рубрик: {{ cloneResult.rubrics_copied }} · строк шкалы: {{ cloneResult.score_scales_copied }} ·
        изображений: {{ cloneResult.attachments_copied }}
      </p>
      <p v-if="cloneResult.missing_numbers?.length">
        Номера КИМ без пары в новом году: {{ cloneResult.missing_numbers.join(', ') }}
      </p>
      <ul v-if="cloneResult.warnings?.length">
        <li v-for="(warning, index) in cloneResult.warnings" :key="index">{{ warning }}</li>
      </ul>
    </div>
  </section>

  <dialog ref="dialog" class="review-dialog" @close="onDialogClose">
    <article v-if="card">
      <header class="review-work__head">
        <div>
          <h3>Элемент {{ card.item.external_id }}</h3>
          <p class="review-work__meta">
            Статус: {{ label(itemStatusLabels, card.item.status) }} · Тип: {{ card.item.answer_type || '—' }}
            <span v-if="card.item.incomplete && card.item.task_id" class="admin-badge admin-badge--warn">Неполное задание</span>
            <span v-else-if="card.item.incomplete" class="admin-badge admin-badge--staged">Ещё не задание</span>
          </p>
        </div>
        <button type="button" class="review-dialog__close" aria-label="Закрыть" @click="closeDialog">×</button>
      </header>

      <div class="review-dialog__intro">
        <p v-if="error" class="admin-error" role="alert">{{ error }}</p>
        <p v-if="card.item.review_reason && !card.item.task_id" class="admin-notice">
          Причина: {{ card.item.review_reason }}
        </p>
        <p v-if="card.item.incomplete && card.item.task_id" class="admin-notice">
          У созданного задания не заданы правила проверки ответа или не хватает эталонного решения либо опубликованной рубрики. Доработайте задание в разделе «Задания».
        </p>
        <p v-else-if="card.item.incomplete" class="admin-notice">
          Элемент импорта ещё не стал заданием. Исправьте причину и нажмите «Повторить обработку».
        </p>
        <form v-if="canEditMapping(card.item)" class="admin-form" @submit.prevent="saveMapping">
          <h4>Сопоставление</h4>
          <p class="admin-hint">
            Исправьте тип ответа, номер КИМ или тему, если источник или справочник дали неверное сопоставление.
            Тип ответа должен соответствовать типу ответа номера КИМ.
          </p>
          <label>
            Тип ответа
            <select v-model="mappingForm.answer_type" required>
              <option value="short">Краткий ответ (short)</option>
              <option value="choice">Выбор варианта (choice)</option>
              <option value="extended">Развёрнутый ответ (extended)</option>
            </select>
          </label>
          <label>
            Номер КИМ
            <select v-model="mappingForm.kim_number_id" required>
              <option value="" disabled>Выберите номер КИМ</option>
              <option v-for="number in kimNumbers" :key="number.id" :value="number.id">
                {{ kimNumberLabel(number) }} — {{ number.answer_type === 'extended' ? 'развёрнутый' : 'краткий' }}
              </option>
            </select>
          </label>
          <label>
            Тема
            <select v-model="mappingForm.topic_id" required>
              <option value="" disabled>Выберите тему</option>
              <option v-for="topic in topics" :key="topic.id" :value="topic.id">{{ topicOptionLabel(topic) }}</option>
            </select>
          </label>
          <button type="submit" :disabled="savingMapping">{{ savingMapping ? 'Сохранение...' : 'Сохранить сопоставление' }}</button>
        </form>
        <form
          v-if="!card.item.task_id && ['needs_review', 'mapped', 'awaiting_answer', 'verified'].includes(card.item.status)"
          class="admin-form"
          @submit.prevent="confirmAnswer"
        >
          <p class="admin-hint">
            Если ответ подтвердить автоматически нельзя, введите его вручную — элемент станет заданием.
            Для задания с выбором укажите метку верного варианта (например, 2).
            Для развёрнутого ответа поле можно оставить пустым.
          </p>
          <label>
            Верный ответ
            <input v-model="confirmAnswerValue" :required="card.item.answer_type !== 'extended'" placeholder="например, 2,5 или 2" />
          </label>
          <p v-if="draftUnavailableReason" class="admin-hint admin-hint--warn">{{ draftUnavailableReason }}</p>
          <div class="admin-actions">
            <button type="submit" :disabled="confirming || creatingDraft">{{ confirming ? 'Создание...' : 'Подтвердить ответ и создать задание' }}</button>
            <button
              type="button"
              class="secondary"
              :disabled="!canCreateDraft || creatingDraft || confirming"
              :title="draftUnavailableReason || 'Создать неполный черновик задания без подтверждённого ответа'"
              :aria-busy="creatingDraft"
              @click="createDraft"
            >
              {{ creatingDraft ? 'Создание...' : 'Создать черновик без ответа' }}
            </button>
          </div>
        </form>
        <p v-if="card.item.source_url || card.item.task_id" class="review-work__meta review-work__links">
          <a v-if="card.item.source_url" :href="card.item.source_url" target="_blank" rel="noopener noreferrer">Открыть на источнике</a>
          <router-link
            v-if="card.item.task_id"
            :to="{ path: '/tasks', query: { task_id: card.item.task_id } }"
            target="_blank"
            rel="noopener noreferrer"
          >Редактировать задание</router-link>
        </p>
        <p v-if="canRetryItem(card.item)" class="admin-actions">
          <button @click="retryItem(card.item)">Повторить обработку</button>
        </p>
      </div>

      <div class="review-grid">
        <div class="review-panel">
          <h4>Условие</h4>
          <MarkdownView :source="card.item.statement_md || ''" />
          <template v-if="card.item.options?.length">
            <h4>Варианты ответа</h4>
            <ul class="review-options">
              <li v-for="option in card.item.options" :key="option.label">
                <strong>{{ option.label }})</strong>
                <MarkdownView :source="option.content_md || ''" />
              </li>
            </ul>
          </template>
          <h4>Ответ</h4>
          <p>{{ card.item.answer_display || card.item.answer_candidate || 'не подтверждён' }}</p>
          <p class="review-work__meta">
            КИМ: {{ itemKimLabel(card.item) }} · Тема: {{ itemTopicLabel(card.item) }} ·
            Сложность: {{ card.item.difficulty || '—' }} · Балл: {{ card.item.max_primary_score }}
          </p>
          <p class="review-work__meta">
            Попыток AI: {{ card.item.ai_attempts }} · проверок у источника: {{ card.item.solve_attempts }}
          </p>
        </div>

        <div class="review-panel">
          <h4>Внешние решения</h4>
          <p v-if="proposedMatches.length === 0">Предложенных привязок нет.</p>
          <div v-for="match in card.matches" :key="match.id" class="review-draft">
            <p>
              <strong>{{ label({ accepted: 'Принята', rejected: 'Отклонена', proposed: 'Предложена' }, match.status) }}</strong>
              · сходство {{ match.score }} · {{ match.method }}
            </p>
            <template v-if="match.external">
              <MarkdownView :source="match.external.statement_md || ''" />
              <p><strong>Ответ:</strong> {{ match.external.answer_text || '—' }}</p>
              <MarkdownView v-if="match.external.solution_md" :source="match.external.solution_md" />
            </template>
            <div v-if="canDecide && match.status === 'proposed'" class="admin-actions">
              <button @click="decide(match, 'accepted')">Принять</button>
              <button class="secondary" @click="decide(match, 'rejected')">Отклонить</button>
            </div>
          </div>
        </div>
      </div>
    </article>
  </dialog>
</template>
