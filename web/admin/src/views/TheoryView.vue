<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import { illustrationKindLabel } from '../labels'
import { markerSignature, parseIllustrations, rewriteIllustrationBrief } from '../illustrations'
import { orderTopicsForTree, topicOptionLabel } from '../topics'
import Editor from '../components/Editor.vue'
import TopicSelect from '../components/TopicSelect.vue'

const route = useRoute()
const router = useRouter()

const items = ref([])
const error = ref('')
const topicId = ref('')
const content = ref('')
const selectedId = ref('')
const exams = ref([])
const topics = ref([])
const topicBar = ref(null)
const topicBarHeight = ref(0)
let topicBarObserver = null

const generating = ref(false)
const generatingIndex = ref(-1)
const generatingAction = ref('')
const generationProgress = ref('')
const generationError = ref({ index: null, message: '', action: 'generate' })
const previews = ref({})

const selected = computed(() => items.value.find((item) => item.id === selectedId.value) || null)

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

function resetGenerationState() {
  generationError.value = { index: null, message: '', action: 'generate' }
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

function reconcilePreviews(markers) {
  const markerGroups = new Map()
  for (const marker of markers) {
    if (!markerGroups.has(marker.signature)) {
      markerGroups.set(marker.signature, [])
    }
    markerGroups.get(marker.signature).push(marker)
  }

  const previewGroups = new Map()
  for (const [key, preview] of Object.entries(previews.value)) {
    const signature = preview.signature || key.slice(0, key.lastIndexOf('#'))
    if (!previewGroups.has(signature)) {
      previewGroups.set(signature, [])
    }
    previewGroups.get(signature).push({ key, preview })
  }

  const next = {}
  const orphanIds = []
  for (const [signature, group] of previewGroups) {
    group.sort((a, b) => (a.preview.occurrence || 0) - (b.preview.occurrence || 0))
    const markerGroup = markerGroups.get(signature) || []
    markerGroup.forEach((marker, index) => {
      const entry = group[index]
      if (entry) {
        next[marker.key] = {
          ...entry.preview,
          signature,
          occurrence: marker.occurrence
        }
      }
    })
    for (let index = markerGroup.length; index < group.length; index += 1) {
      orphanIds.push(group[index].preview.drawingId)
    }
  }

  previews.value = next
  for (const drawingId of orphanIds) {
    deleteDrawingBestEffort(drawingId)
  }
}

watch(illustrations, (markers) => {
  reconcilePreviews(markers)
})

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
  if (generationError.value.index === marker.index) {
    resetGenerationState()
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
  content.value = item.content_md || ''
  selectedId.value = item.id
  resetGenerationState()
}

async function create() {
  error.value = ''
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
    error.value = err.message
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
    error.value = err.message
    return false
  }
}

async function updateVersion() {
  if (!selected.value || generating.value) {
    return
  }
  error.value = ''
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
    error.value = err.message
  }
}

function previewFromResponse(response, marker) {
  return {
    drawingId: response.drawing_id,
    url: response.url,
    kind: response.kind,
    caption: response.caption,
    signature: marker.signature,
    occurrence: marker.occurrence
  }
}

async function generateIllustration(index) {
  if (generating.value || !selected.value || selected.value.status !== 'draft') {
    return
  }
  error.value = ''
  resetGenerationState()
  generating.value = true
  generatingIndex.value = index
  generatingAction.value = 'generate'
  generationProgress.value = 'Сохранение черновика...'
  try {
    if (!(await saveDraftEdits())) {
      generationError.value = {
        index,
        message: error.value || 'Не удалось сохранить черновик',
        action: 'generate'
      }
      return
    }
    reconcilePreviews(illustrations.value)
    const marker = illustrations.value[index]
    if (!marker) {
      generationError.value = { index: null, message: 'Маркер иллюстрации не найден: обновите черновик', action: 'generate' }
      return
    }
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
      [current.key]: previewFromResponse(response, current)
    }
  } catch (err) {
    generationError.value = {
      index,
      message: err.message || 'Не удалось сгенерировать иллюстрацию',
      action: 'generate'
    }
  } finally {
    generating.value = false
    generatingIndex.value = -1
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
  generating.value = true
  generatingIndex.value = index
  generatingAction.value = 'confirm'
  generationProgress.value = 'Сохранение черновика...'
  try {
    if (!(await saveDraftEdits())) {
      generationError.value = {
        index,
        message: error.value || 'Не удалось сохранить черновик',
        action: 'confirm'
      }
      return
    }
    reconcilePreviews(illustrations.value)
    const marker = illustrations.value[index]
    if (!marker) {
      generationError.value = { index: null, message: 'Маркер иллюстрации не найден: обновите черновик', action: 'confirm' }
      return
    }
    const preview = previews.value[marker.key]
    if (!preview) {
      generationError.value = {
        index,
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
    removePreview(marker.key, false)
    content.value = response.content_md || ''
    await loadVersions()
  } catch (err) {
    generationError.value = {
      index,
      message: err.message || 'Не удалось подтвердить иллюстрацию',
      action: 'confirm'
    }
  } finally {
    generating.value = false
    generatingIndex.value = -1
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
        index: null,
        message: error.value || 'Не удалось сохранить черновик',
        action: 'generate'
      }
      return
    }
    reconcilePreviews(illustrations.value)
    const total = illustrations.value.length
    if (total === 0) {
      return
    }
    for (let index = 0; index < total; index += 1) {
      const marker = illustrations.value[index]
      if (!marker || previews.value[marker.key]) {
        continue
      }
      generatingIndex.value = index
      generationProgress.value = `Иллюстрация ${index + 1} из ${total}`
      try {
        const response = await api(`/admin/theory/${selected.value.id}/illustrations`, {
          method: 'POST',
          body: JSON.stringify({ index })
        })
        const current = illustrations.value[index] || marker
        previews.value = {
          ...previews.value,
          [current.key]: previewFromResponse(response, current)
        }
      } catch (err) {
        generationError.value = {
          index,
          message: err.message || 'Не удалось сгенерировать иллюстрацию',
          action: 'generate'
        }
        break
      }
    }
  } finally {
    generating.value = false
    generatingIndex.value = -1
    generatingAction.value = ''
    generationProgress.value = ''
  }
}

function retryFailedIllustration() {
  const { index, action } = generationError.value
  if (index === null || index < 0) {
    return
  }
  if (action === 'confirm') {
    confirmIllustration(index)
  } else {
    generateIllustration(index)
  }
}

async function publish(item) {
  if (generating.value) {
    return
  }
  error.value = ''
  try {
    await api(`/admin/theory/${item.id}/publish`, { method: 'POST' })
    await loadVersions()
  } catch (err) {
    error.value = err.message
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
    <p v-if="error" class="admin-error" role="alert">{{ error }}</p>
    <div ref="topicBar" class="theory-topic-bar">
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
      v-if="selected && selected.status === 'draft' && illustrations.length > 0"
      class="theory-illustrations"
      aria-label="Иллюстрации"
    >
      <div class="theory-illustrations__head">
        <h3>Иллюстрации ({{ illustrations.length }})</h3>
        <button
          type="button"
          class="backup-action"
          :disabled="generating"
          @click="generateAllIllustrations"
        >
          {{ generating && generatingAction === 'all' ? 'Выполняется...' : 'Сгенерировать все' }}
        </button>
      </div>
      <p v-if="generating" class="admin-hint" role="status" aria-live="polite">{{ generationProgress }}</p>
      <p v-if="generationError.index === null && generationError.message" class="admin-error" role="alert">
        {{ generationError.message }}
      </p>
      <ul class="theory-illustrations__list">
        <li v-for="item in illustrations" :key="item.key" class="theory-illustrations__item">
          <div class="theory-illustrations__meta">
            <strong>{{ illustrationKindLabel(item.kind) }}</strong>
            <span>{{ item.caption || 'Подпись не заполнена' }}</span>
          </div>
          <label class="theory-illustrations__brief">
            <span>Описание</span>
            <textarea
              :value="item.brief"
              rows="3"
              :disabled="generating"
              @input="updateIllustrationBrief(item, $event.target.value)"
            ></textarea>
          </label>
          <div v-if="previews[item.key]" class="theory-illustrations__preview">
            <img :src="previews[item.key].url" :alt="item.caption || 'Превью иллюстрации'" />
          </div>
          <p
            v-if="generationError.index === item.index && generationError.message"
            class="admin-error"
            role="alert"
          >
            {{ generationError.message }}
            <button type="button" class="secondary" :disabled="generating" @click="retryFailedIllustration">
              Повторить
            </button>
          </p>
          <div class="theory-illustrations__actions">
            <button
              type="button"
              :disabled="generating"
              @click="generateIllustration(item.index)"
            >
              {{
                generating && generatingAction === 'generate' && generatingIndex === item.index
                  ? 'Генерация...'
                  : 'Сгенерировать'
              }}
            </button>
            <button
              v-if="previews[item.key]"
              type="button"
              class="secondary"
              :disabled="generating"
              @click="confirmIllustration(item.index)"
            >
              {{
                generating && generatingAction === 'confirm' && generatingIndex === item.index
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
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
