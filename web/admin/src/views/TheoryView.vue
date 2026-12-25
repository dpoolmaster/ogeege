<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import { illustrationKindLabel } from '../labels'
import { markerSignature, parseDrawingImages, parseIllustrations, rewriteIllustrationBrief } from '../illustrations'
import { orderTopicsForTree, topicOptionLabel } from '../topics'
import Editor from '../components/Editor.vue'
import ErrorToast from '../components/ErrorToast.vue'
import TopicSelect from '../components/TopicSelect.vue'

const route = useRoute()
const router = useRouter()

const items = ref([])
const error = ref('')
const actionError = ref('')
const actionDetails = ref([])
const topicId = ref('')
const content = ref('')
const selectedId = ref('')
const exams = ref([])
const topics = ref([])
const topicBar = ref(null)
const topicBarHeight = ref(0)
let topicBarObserver = null

const generating = ref(false)
const generatingKey = ref('')
const generatingAction = ref('')
const generationProgress = ref('')
const generationError = ref({ key: '', message: '', action: 'generate' })
const previews = ref({})
const drawingMeta = ref({})
const drawingRequests = new Set()
let drawingMetaEpoch = 0

const selected = computed(() => items.value.find((item) => item.id === selectedId.value) || null)

// Поздний черновик определяется только по сохранённым версиям темы, а не по
// выбранной строке или несохранённому тексту редактора.
const hasLateDraft = computed(() => {
  let currentPublished = null
  for (const item of items.value) {
    if (item.status !== 'published') {
      continue
    }
    if (!currentPublished || item.version > currentPublished.version) {
      currentPublished = item
    }
  }
  if (!currentPublished || !String(currentPublished.content_md || '').trim()) {
    return false
  }
  return items.value.some((item) => item.status === 'draft' && item.version > currentPublished.version)
})

const illustrations = computed(() => {
  const item = selected.value
  if (!item || item.status !== 'draft') {
    return []
  }
  const markers = parseIllustrations(content.value)
  const counts = new Map()
  return markers.map((marker) => {
    const signature = markerSignature(marker)
    const occurrence = counts.get(signature) || 0
    counts.set(signature, occurrence + 1)
    return {
      ...marker,
      signature,
      occurrence,
      key: `${signature}#${occurrence}`
    }
  })
})

const contentDrawings = computed(() => {
  if (!selected.value || selected.value.status !== 'draft') {
    return []
  }
  const seen = new Set()
  const drawings = []
  for (const image of parseDrawingImages(content.value)) {
    if (seen.has(image.url)) {
      continue
    }
    seen.add(image.url)
    drawings.push(image)
  }
  return drawings
})

const drawingIllustrations = computed(() => {
  return contentDrawings.value
    .filter((image) => drawingMeta.value[image.drawingId]?.source !== 'manual')
    .map((image) => {
      const meta = drawingMeta.value[image.drawingId]
      return {
        type: 'drawing',
        key: `drawing:${image.url}`,
        drawingId: image.drawingId,
        url: image.url,
        kind: meta?.kind || '',
        caption: meta?.caption || image.caption || '',
        brief: meta?.brief || '',
        loading: meta ? Boolean(meta.loading) : true,
        error: meta?.error || ''
      }
    })
})

const panelIllustrations = computed(() => [
  ...illustrations.value.map((item) => ({ ...item, type: 'marker' })),
  ...drawingIllustrations.value
])

const groups = computed(() => {
  const byExam = new Map()
  for (const topic of topics.value) {
    if (!byExam.has(topic.exam_id)) {
      byExam.set(topic.exam_id, [])
    }
    byExam.get(topic.exam_id).push(topic)
  }

  return exams.value
    .map((exam) => ({
      id: exam.id,
      title: exam.title,
      options: toOptions(orderTopicsForTree(byExam.get(exam.id) || []))
    }))
    .filter((group) => group.options.length > 0)
})

// toOptions добавляет к подписи отступ по уровню дерева: раздел — без
// отступа, крупная тема и подтема — со сдвигом. Крупные темы выделяются
// полужирным, как в разделе «Темы».
function toOptions(sorted) {
  return sorted.map((topic) => ({
    id: topic.id,
    label: topicOptionLabel(topic),
    bold: topic.node_type === 'topic'
  }))
}

function clearActionError() {
  actionError.value = ''
  actionDetails.value = []
}

function setActionError(err, fallback = 'Ошибка запроса') {
  const fields = err?.fields || {}
  actionError.value = fields.content_md || err?.message || fallback
  actionDetails.value = Array.isArray(err?.details) ? err.details : []
}

function resetGenerationState() {
  clearActionError()
  generationError.value = { key: '', message: '', action: 'generate' }
  generationProgress.value = ''
}

function deleteDrawingBestEffort(drawingId) {
  if (!drawingId) {
    return
  }
  api(`/admin/tools/drawings/${drawingId}`, { method: 'DELETE' }).catch(() => {})
}

function clearPreviews() {
  const current = previews.value
  previews.value = {}
  for (const preview of Object.values(current)) {
    deleteDrawingBestEffort(preview.drawingId)
  }
}

function clearDrawingMeta() {
  drawingMetaEpoch += 1
  drawingRequests.clear()
  drawingMeta.value = {}
}

function removePreview(key, deleteDrawing = true) {
  const preview = previews.value[key]
  if (!preview) {
    return
  }
  const next = { ...previews.value }
  delete next[key]
  previews.value = next
  if (deleteDrawing) {
    deleteDrawingBestEffort(preview.drawingId)
  }
}

function reconcilePreviews() {
  const allowed = new Set(panelIllustrations.value.map((item) => item.key))
  const next = {}
  const orphanIds = []
  for (const [key, preview] of Object.entries(previews.value)) {
    if (allowed.has(key)) {
      next[key] = preview
    } else {
      orphanIds.push(preview.drawingId)
    }
  }
  previews.value = next
  for (const drawingId of orphanIds) {
    deleteDrawingBestEffort(drawingId)
  }
}

watch(
  () => panelIllustrations.value.map((item) => item.key).join('|'),
  () => reconcilePreviews()
)

function rememberDrawing(drawing) {
  if (!drawing?.drawingId) {
    return
  }
  drawingMeta.value = {
    ...drawingMeta.value,
    [drawing.drawingId]: {
      drawingId: drawing.drawingId,
      url: drawing.url,
      kind: drawing.kind || '',
      caption: drawing.caption || '',
      brief: drawing.brief || '',
      source: drawing.source || 'theory',
      loading: false,
      error: ''
    }
  }
}

async function loadDrawingMeta(drawingId, url, fallbackCaption) {
  if (drawingMeta.value[drawingId] || drawingRequests.has(drawingId)) {
    return
  }
  const epoch = drawingMetaEpoch
  drawingRequests.add(drawingId)
  drawingMeta.value = {
    ...drawingMeta.value,
    [drawingId]: {
      drawingId,
      url,
      kind: '',
      caption: fallbackCaption || '',
      brief: '',
      loading: true,
      error: ''
    }
  }
  try {
    const data = await api(`/admin/tools/drawings/${drawingId}`)
    if (epoch !== drawingMetaEpoch) {
      return
    }
    rememberDrawing({
      drawingId,
      url: data.url || url,
      kind: data.kind,
      caption: data.caption || fallbackCaption,
      brief: data.task_text,
      source: data.source
    })
  } catch (err) {
    if (epoch !== drawingMetaEpoch) {
      return
    }
    drawingMeta.value = {
      ...drawingMeta.value,
      [drawingId]: {
        ...(drawingMeta.value[drawingId] || { drawingId, url, caption: fallbackCaption || '' }),
        loading: false,
        error: err.message || 'Не удалось загрузить данные рисунка'
      }
    }
  } finally {
    if (epoch === drawingMetaEpoch) {
      drawingRequests.delete(drawingId)
    }
  }
}

watch(
  contentDrawings,
  (drawings) => {
    for (const image of drawings) {
      loadDrawingMeta(image.drawingId, image.url, image.caption)
    }
  },
  { immediate: true }
)

function updateIllustrationBrief(marker, value) {
  if (generating.value) {
    return
  }
  const nextContent = rewriteIllustrationBrief(content.value, marker.index, value)
  if (nextContent === content.value) {
    return
  }
  removePreview(marker.key)
  content.value = nextContent
  if (generationError.value.key === marker.key) {
    resetGenerationState()
  }
}

function updateDrawingBrief(item, value) {
  if (generating.value) {
    return
  }
  const current = drawingMeta.value[item.drawingId]
  if (!current || current.brief === value) {
    return
  }
  removePreview(item.key)
  drawingMeta.value = {
    ...drawingMeta.value,
    [item.drawingId]: { ...current, brief: value }
  }
  if (generationError.value.key === item.key) {
    resetGenerationState()
  }
}

function updateBrief(item, value) {
  if (item.type === 'drawing') {
    updateDrawingBrief(item, value)
  } else {
    updateIllustrationBrief(item, value)
  }
}

async function loadCatalog() {
  error.value = ''
  try {
    const examData = await api('/admin/exams?limit=200')
    exams.value = examData.items || []

    const all = []
    let cursor = ''
    for (;;) {
      const params = new URLSearchParams({ limit: '200' })
      if (cursor) {
        params.set('cursor', cursor)
      }
      const data = await api('/admin/topics?' + params.toString())
      all.push(...(data.items || []))
      if (!data.next_cursor) {
        break
      }
      cursor = data.next_cursor
    }
    topics.value = all
  } catch (err) {
    error.value = err.message
  }
}

async function loadVersions() {
  const data = await api(`/admin/theory?topic_id=${topicId.value}`)
  items.value = data.items || []
}

async function loadActive() {
  try {
    const active = await api(`/admin/theory/active?topic_id=${topicId.value}`)
    content.value = active.content_md || ''
    selectedId.value = active.id || ''
  } catch (err) {
    if (err.status !== 404) {
      throw err
    }
    content.value = ''
    selectedId.value = ''
  }
}

async function load() {
  if (!topicId.value) {
    return
  }
  error.value = ''
  clearPreviews()
  clearDrawingMeta()
  resetGenerationState()
  try {
    await loadVersions()
    await loadActive()
  } catch (err) {
    error.value = err.message
  }
}

async function loadDraft(draft) {
  if (!topicId.value) {
    return
  }
  error.value = ''
  clearPreviews()
  clearDrawingMeta()
  resetGenerationState()
  try {
    await loadVersions()
    content.value = draft
    selectedId.value = ''
  } catch (err) {
    error.value = err.message
  }
}

function changeTopic() {
  if (!topicId.value) {
    return
  }
  router.replace({ query: { ...route.query, topic_id: topicId.value } })
  load()
}

function selectVersion(item) {
  if (generating.value) {
    return
  }
  clearPreviews()
  clearDrawingMeta()
  content.value = item.content_md || ''
  selectedId.value = item.id
  resetGenerationState()
}

async function create() {
  clearActionError()
  try {
    const created = await api('/admin/theory', {
      method: 'POST',
      body: JSON.stringify({ topic_id: topicId.value, content_md: content.value })
    })
    selectedId.value = created.id
    await loadVersions()
    if (created.content_md !== content.value) {
      content.value = created.content_md || ''
    }
  } catch (err) {
    setActionError(err)
  }
}

async function saveDraftEdits() {
  if (!selected.value || selected.value.status !== 'draft') {
    return false
  }
  if (content.value === (selected.value.content_md || '')) {
    return true
  }
  try {
    const updated = await api(`/admin/theory/${selected.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ content_md: content.value })
    })
    await loadVersions()
    if (updated.content_md !== content.value) {
      content.value = updated.content_md || ''
    }
    return true
  } catch (err) {
    setActionError(err)
    return false
  }
}

async function updateVersion() {
  if (!selected.value || generating.value) {
    return
  }
  clearActionError()
  try {
    const updated = await api(`/admin/theory/${selected.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ content_md: content.value })
    })
    await loadVersions()
    if (updated.content_md !== content.value) {
      content.value = updated.content_md || ''
    }
  } catch (err) {
    setActionError(err)
  }
}

function previewFromResponse(response) {
  return {
    drawingId: response.drawing_id,
    url: response.url,
    kind: response.kind,
    caption: response.caption
  }
}

async function generateIllustration(index) {
  if (generating.value || !selected.value || selected.value.status !== 'draft') {
    return
  }
  error.value = ''
  resetGenerationState()
  const initialMarker = illustrations.value[index]
  generating.value = true
  generatingKey.value = initialMarker?.key || ''
  generatingAction.value = 'generate'
  generationProgress.value = 'Сохранение черновика...'
  try {
    if (!(await saveDraftEdits())) {
      generationError.value = {
        key: initialMarker?.key || '',
        message: actionError.value || error.value || 'Не удалось сохранить черновик',
        action: 'generate'
      }
      return
    }
    reconcilePreviews()
    const marker = illustrations.value[index]
    if (!marker) {
      generationError.value = {
        key: '',
        message: 'Маркер иллюстрации не найден: обновите черновик',
        action: 'generate'
      }
      return
    }
    generatingKey.value = marker.key
    const existing = previews.value[marker.key] || null
    generationProgress.value = `Иллюстрация ${index + 1} из ${illustrations.value.length}`
    const body = { index }
    if (existing) {
      body.replace_drawing_id = existing.drawingId
    }
    const response = await api(`/admin/theory/${selected.value.id}/illustrations`, {
      method: 'POST',
      body: JSON.stringify(body)
    })
    const current = illustrations.value[index] || marker
    previews.value = {
      ...previews.value,
      [current.key]: previewFromResponse(response)
    }
  } catch (err) {
    generationError.value = {
      key: initialMarker?.key || generatingKey.value,
      message: err.message || 'Не удалось сгенерировать иллюстрацию',
      action: 'generate'
    }
  } finally {
    generating.value = false
    generatingKey.value = ''
    generatingAction.value = ''
    generationProgress.value = ''
  }
}

async function generateDrawingIllustration(item) {
  if (generating.value || !selected.value || selected.value.status !== 'draft' || item.loading || item.error) {
    return
  }
  error.value = ''
  resetGenerationState()
  const meta = drawingMeta.value[item.drawingId]
  const kind = meta?.kind || item.kind
  const caption = meta?.caption || item.caption
  const brief = meta?.brief ?? item.brief
  generating.value = true
  generatingKey.value = item.key
  generatingAction.value = 'generate'
  generationProgress.value = 'Сохранение черновика...'
  try {
    if (!(await saveDraftEdits())) {
      generationError.value = {
        key: item.key,
        message: actionError.value || error.value || 'Не удалось сохранить черновик',
        action: 'generate'
      }
      return
    }
    reconcilePreviews()
    const existing = previews.value[item.key] || null
    generationProgress.value = `Генерация иллюстрации «${caption || illustrationKindLabel(kind)}»`
    const body = {
      source_drawing_id: item.drawingId,
      kind,
      caption,
      brief
    }
    if (existing) {
      body.replace_drawing_id = existing.drawingId
    }
    const response = await api(`/admin/theory/${selected.value.id}/illustrations`, {
      method: 'POST',
      body: JSON.stringify(body)
    })
    previews.value = {
      ...previews.value,
      [item.key]: previewFromResponse(response)
    }
  } catch (err) {
    generationError.value = {
      key: item.key,
      message: err.message || 'Не удалось сгенерировать иллюстрацию',
      action: 'generate'
    }
  } finally {
    generating.value = false
    generatingKey.value = ''
    generatingAction.value = ''
    generationProgress.value = ''
  }
}

async function confirmIllustration(index) {
  if (generating.value || !selected.value || selected.value.status !== 'draft') {
    return
  }
  error.value = ''
  resetGenerationState()
  const initialMarker = illustrations.value[index]
  generating.value = true
  generatingKey.value = initialMarker?.key || ''
  generatingAction.value = 'confirm'
  generationProgress.value = 'Сохранение черновика...'
  try {
    if (!(await saveDraftEdits())) {
      generationError.value = {
        key: initialMarker?.key || '',
        message: actionError.value || error.value || 'Не удалось сохранить черновик',
        action: 'confirm'
      }
      return
    }
    reconcilePreviews()
    const marker = illustrations.value[index]
    if (!marker) {
      generationError.value = {
        key: '',
        message: 'Маркер иллюстрации не найден: обновите черновик',
        action: 'confirm'
      }
      return
    }
    generatingKey.value = marker.key
    const preview = previews.value[marker.key]
    if (!preview) {
      generationError.value = {
        key: marker.key,
        message: 'Превью иллюстрации не найдено: сгенерируйте рисунок заново',
        action: 'generate'
      }
      return
    }
    generationProgress.value = `Подтверждение иллюстрации ${index + 1} из ${illustrations.value.length}`
    const response = await api(`/admin/theory/${selected.value.id}/illustrations/confirm`, {
      method: 'POST',
      body: JSON.stringify({ index, drawing_id: preview.drawingId })
    })
    rememberDrawing({
      drawingId: preview.drawingId,
      url: preview.url,
      kind: marker.kind,
      caption: marker.caption,
      brief: marker.brief
    })
    removePreview(marker.key, false)
    content.value = response.content_md || ''
    await loadVersions()
  } catch (err) {
    generationError.value = {
      key: initialMarker?.key || generatingKey.value,
      message: err.message || 'Не удалось подтвердить иллюстрацию',
      action: 'confirm'
    }
  } finally {
    generating.value = false
    generatingKey.value = ''
    generatingAction.value = ''
    generationProgress.value = ''
  }
}

async function confirmDrawingIllustration(item) {
  if (generating.value || !selected.value || selected.value.status !== 'draft') {
    return
  }
  error.value = ''
  resetGenerationState()
  const meta = drawingMeta.value[item.drawingId]
  const kind = meta?.kind || item.kind
  const caption = meta?.caption || item.caption
  const brief = meta?.brief ?? item.brief
  generating.value = true
  generatingKey.value = item.key
  generatingAction.value = 'confirm'
  generationProgress.value = 'Сохранение черновика...'
  try {
    if (!(await saveDraftEdits())) {
      generationError.value = {
        key: item.key,
        message: actionError.value || error.value || 'Не удалось сохранить черновик',
        action: 'confirm'
      }
      return
    }
    reconcilePreviews()
    const preview = previews.value[item.key]
    if (!preview) {
      generationError.value = {
        key: item.key,
        message: 'Превью иллюстрации не найдено: сгенерируйте рисунок заново',
        action: 'generate'
      }
      return
    }
    generationProgress.value = `Подтверждение иллюстрации «${caption || illustrationKindLabel(kind)}»`
    const response = await api(`/admin/theory/${selected.value.id}/illustrations/confirm`, {
      method: 'POST',
      body: JSON.stringify({ source_drawing_id: item.drawingId, drawing_id: preview.drawingId })
    })
    rememberDrawing({
      drawingId: preview.drawingId,
      url: preview.url,
      kind,
      caption,
      brief
    })
    removePreview(item.key, false)
    content.value = response.content_md || ''
    await loadVersions()
  } catch (err) {
    generationError.value = {
      key: item.key,
      message: err.message || 'Не удалось подтвердить иллюстрацию',
      action: 'confirm'
    }
  } finally {
    generating.value = false
    generatingKey.value = ''
    generatingAction.value = ''
    generationProgress.value = ''
  }
}

async function generateAllIllustrations() {
  if (generating.value || !selected.value || selected.value.status !== 'draft') {
    return
  }
  error.value = ''
  resetGenerationState()
  generating.value = true
  generatingAction.value = 'all'
  generationProgress.value = 'Сохранение черновика...'
  try {
    if (!(await saveDraftEdits())) {
      generationError.value = {
        key: '',
        message: actionError.value || error.value || 'Не удалось сохранить черновик',
        action: 'generate'
      }
      return
    }
    reconcilePreviews()
    const total = illustrations.value.length
    if (total === 0) {
      return
    }
    for (let index = 0; index < total; index += 1) {
      const marker = illustrations.value[index]
      if (!marker || previews.value[marker.key]) {
        continue
      }
      generatingKey.value = marker.key
      generationProgress.value = `Иллюстрация ${index + 1} из ${total}`
      try {
        const response = await api(`/admin/theory/${selected.value.id}/illustrations`, {
          method: 'POST',
          body: JSON.stringify({ index })
        })
        const current = illustrations.value[index] || marker
        previews.value = {
          ...previews.value,
          [current.key]: previewFromResponse(response)
        }
      } catch (err) {
        generationError.value = {
          key: marker.key,
          message: err.message || 'Не удалось сгенерировать иллюстрацию',
          action: 'generate'
        }
        break
      }
    }
  } finally {
    generating.value = false
    generatingKey.value = ''
    generatingAction.value = ''
    generationProgress.value = ''
  }
}

function retryFailedIllustration() {
  const { key, action } = generationError.value
  if (!key) {
    return
  }
  const item = panelIllustrations.value.find((entry) => entry.key === key)
  if (!item) {
    return
  }
  if (item.type === 'drawing') {
    if (action === 'confirm') {
      confirmDrawingIllustration(item)
    } else {
      generateDrawingIllustration(item)
    }
    return
  }
  if (action === 'confirm') {
    confirmIllustration(item.index)
  } else {
    generateIllustration(item.index)
  }
}

async function publish(item) {
  if (generating.value) {
    return
  }
  clearActionError()
  try {
    await api(`/admin/theory/${item.id}/publish`, { method: 'POST' })
    await loadVersions()
  } catch (err) {
    setActionError(err)
  }
}

async function removeVersion(item) {
  if (generating.value) {
    return
  }
  if (!window.confirm(`Удалить версию ${item.version}? Это действие необратимо.`)) {
    return
  }
  clearActionError()
  const wasSelected = selectedId.value === item.id
  try {
    await api(`/admin/theory/${item.id}`, { method: 'DELETE' })
    await loadVersions()
    if (wasSelected) {
      clearPreviews()
      clearDrawingMeta()
      resetGenerationState()
      selectedId.value = ''
      await loadActive()
    }
  } catch (err) {
    setActionError(err)
  }
}

function updateTopicBarHeight() {
  topicBarHeight.value = topicBar.value?.offsetHeight || 0
}

// consumeTheoryDraft забирает предзаполненный текст из состояния перехода и
// сразу очищает его: history.state переживает перезагрузку, поэтому без
// очистки на странице снова открывался бы старый несохранённый черновик
// вместо действующей версии теории.
function consumeTheoryDraft() {
  const state = window.history.state
  if (!state || typeof state !== 'object') {
    return ''
  }
  const draft = state.theoryDraft
  if ('theoryDraft' in state) {
    const rest = { ...state }
    delete rest.theoryDraft
    window.history.replaceState(rest, '')
  }

  return typeof draft === 'string' && draft ? draft : ''
}

onMounted(async () => {
  updateTopicBarHeight()
  topicBarObserver = new ResizeObserver(updateTopicBarHeight)
  if (topicBar.value) {
    topicBarObserver.observe(topicBar.value)
  }
  await loadCatalog()
  const initial = route.query.topic_id
  if (typeof initial === 'string' && initial) {
    topicId.value = initial
    const draft = consumeTheoryDraft()
    if (draft) {
      await loadDraft(draft)
    } else {
      await load()
    }
  }
})

onBeforeUnmount(() => {
  topicBarObserver?.disconnect()
  clearPreviews()
})
</script>

<template>
  <div class="theory-page" :style="{ '--theory-topic-bar-height': `${topicBarHeight}px` }">
    <h2>Теория</h2>
    <ErrorToast :message="actionError" :details="actionDetails" @close="clearActionError" />
    <p v-if="error" class="admin-error" role="alert">{{ error }}</p>
    <div ref="topicBar" class="theory-topic-bar">
      <p v-if="hasLateDraft" class="theory-late-draft" role="status">Есть поздний черновик!</p>
      <form class="admin-form" @submit.prevent="changeTopic">
        <div class="admin-field">
          <span id="theory-topic-label">Тема</span>
          <TopicSelect v-model="topicId" :groups="groups" aria-labelledby="theory-topic-label" @change="changeTopic" />
        </div>
        <button type="submit" :disabled="generating">Загрузить версии</button>
      </form>
    </div>
    <Editor v-model="content" :disabled="generating" />

    <section
      v-if="selected && selected.status === 'draft' && panelIllustrations.length > 0"
      class="theory-illustrations"
      aria-label="Иллюстрации"
    >
      <div class="theory-illustrations__head">
        <h3>Иллюстрации ({{ panelIllustrations.length }})</h3>
        <button
          v-if="illustrations.length > 0"
          type="button"
          class="backup-action"
          :disabled="generating"
          @click="generateAllIllustrations"
        >
          {{ generating && generatingAction === 'all' ? 'Выполняется...' : 'Сгенерировать все' }}
        </button>
      </div>
      <p v-if="generating" class="admin-hint" role="status" aria-live="polite">{{ generationProgress }}</p>
      <p v-if="!generationError.key && generationError.message" class="admin-error" role="alert">
        {{ generationError.message }}
      </p>
      <ul class="theory-illustrations__list">
        <li v-for="item in panelIllustrations" :key="item.key" class="theory-illustrations__item">
          <div class="theory-illustrations__meta">
            <strong>{{ illustrationKindLabel(item.kind) }}</strong>
            <span>{{ item.caption || 'Подпись не заполнена' }}</span>
            <span v-if="item.type === 'drawing'" class="admin-hint">рисунок уже в тексте</span>
          </div>
          <label class="theory-illustrations__brief">
            <span>Описание</span>
            <textarea
              :value="item.brief"
              rows="3"
              :disabled="generating || item.loading || Boolean(item.error)"
              @input="updateBrief(item, $event.target.value)"
            ></textarea>
          </label>
          <p v-if="item.type === 'drawing' && item.loading" class="admin-hint" role="status">
            Загрузка данных рисунка...
          </p>
          <p v-if="item.type === 'drawing' && item.error" class="admin-error" role="alert">
            {{ item.error }}
          </p>
          <div v-if="previews[item.key] || item.type === 'drawing'" class="theory-illustrations__preview">
            <img
              :src="previews[item.key]?.url || item.url"
              :alt="item.caption || 'Превью иллюстрации'"
            />
          </div>
          <p v-if="generationError.key === item.key && generationError.message" class="admin-error" role="alert">
            {{ generationError.message }}
            <button type="button" class="secondary" :disabled="generating" @click="retryFailedIllustration">
              Повторить
            </button>
          </p>
          <div class="theory-illustrations__actions">
            <button
              type="button"
              :disabled="generating || item.loading || Boolean(item.error)"
              @click="item.type === 'drawing' ? generateDrawingIllustration(item) : generateIllustration(item.index)"
            >
              {{
                generating && generatingAction === 'generate' && generatingKey === item.key
                  ? 'Генерация...'
                  : item.type === 'drawing'
                    ? (previews[item.key] ? 'Сгенерировать заново' : 'Перегенерировать')
                    : 'Сгенерировать'
              }}
            </button>
            <button
              v-if="previews[item.key]"
              type="button"
              class="secondary"
              :disabled="generating"
              @click="item.type === 'drawing' ? confirmDrawingIllustration(item) : confirmIllustration(item.index)"
            >
              {{
                generating && generatingAction === 'confirm' && generatingKey === item.key
                  ? 'Подтверждение...'
                  : 'Подтвердить'
              }}
            </button>
          </div>
        </li>
      </ul>
    </section>

    <div class="admin-actions admin-actions-bar">
      <button :disabled="!topicId || generating" @click="create">Создать версию</button>
      <button v-if="selected && selected.status === 'draft'" :disabled="generating" @click="updateVersion">
        Сохранить изменения
      </button>
    </div>
    <table>
      <thead><tr><th>Версия</th><th>Статус</th><th></th></tr></thead>
      <tbody>
        <tr
          v-for="item in items"
          :key="item.id"
          class="theory-row"
          :class="{ selected: item.id === selectedId }"
          @click="selectVersion(item)"
        >
          <td>{{ item.version }}</td>
          <td>{{ item.status }}</td>
          <td>
            <button v-if="item.status !== 'published'" :disabled="generating" @click.stop="publish(item)">
              Опубликовать
            </button>
            <button
              v-if="item.status === 'draft' || item.status === 'archived'"
              type="button"
              class="secondary"
              :disabled="generating"
              @click.stop="removeVersion(item)"
            >
              Удалить
            </button>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
