<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { api } from '../api'
import { illustrationKindLabel } from '../labels'
import { markerSignature, parseDrawingImages, parseIllustrations, rewriteIllustrationBrief } from '../illustrations'

const props = defineProps({
  modelValue: { type: String, default: '' },
  disabled: { type: Boolean, default: false }
})
const emit = defineEmits(['update:modelValue', 'busy'])

const content = computed({
  get: () => props.modelValue ?? '',
  set: (value) => emit('update:modelValue', value)
})

const generating = ref(false)
const generatingKey = ref('')
const generatingAction = ref('')
const generationProgress = ref('')
const generationError = ref({ key: '', message: '', action: 'generate' })
const previews = ref({})
const drawingMeta = ref({})
const drawingRequests = new Set()
let drawingMetaEpoch = 0

const illustrations = computed(() => {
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
  const drawings = []
  for (const image of contentDrawings.value) {
    const meta = drawingMeta.value[image.drawingId]
    // Ручной рисунок не должен появляться в панели даже на время загрузки
    // метаданных: показываем только уже подтверждённые не-manual рисунки.
    if (!meta || meta.loading || meta.source === 'manual') {
      continue
    }
    drawings.push({
      type: 'drawing',
      key: `drawing:${image.url}`,
      drawingId: image.drawingId,
      url: image.url,
      kind: meta.kind || '',
      caption: meta.caption || image.caption || '',
      brief: meta.brief || '',
      loading: false,
      error: meta.error || ''
    })
  }
  return drawings
})

const panelIllustrations = computed(() => [
  ...illustrations.value.map((item) => ({ ...item, type: 'marker' })),
  ...drawingIllustrations.value
])

const hasMissingPreviews = computed(() =>
  illustrations.value.some((marker) => !previews.value[marker.key]),
)

watch(
  generating,
  (value) => emit('busy', value),
  { immediate: true },
)

function resetGenerationState() {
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
  () => reconcilePreviews(),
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
      source: drawing.source || 'task',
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
      source: 'task',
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
        ...(drawingMeta.value[drawingId] || { drawingId, url, caption: fallbackCaption || '', source: 'task' }),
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

function updateMarkerBrief(marker, value) {
  if (props.disabled || generating.value) {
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
  if (props.disabled || generating.value) {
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
    updateMarkerBrief(item, value)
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

function requestBody(item, existing) {
  const meta = item.type === 'drawing' ? drawingMeta.value[item.drawingId] : null
  const kind = item.type === 'drawing' ? (meta?.kind || item.kind) : item.kind
  const caption = item.type === 'drawing' ? (meta?.caption || item.caption) : item.caption
  const brief = item.type === 'drawing' ? (meta?.brief ?? item.brief) : item.brief
  const body = { kind, caption, brief }
  if (existing) {
    body.replace_drawing_id = existing.drawingId
  }
  return body
}

function errorMessage(err, fallback) {
  return err?.fields?.illustration || err?.message || fallback
}

async function generateItem(item) {
  if (props.disabled || generating.value || item.loading || item.error) {
    return
  }
  resetGenerationState()
  generating.value = true
  generatingKey.value = item.key
  generatingAction.value = 'generate'
  generationProgress.value = `Генерация иллюстрации «${item.caption || illustrationKindLabel(item.kind)}»`
  try {
    const existing = previews.value[item.key] || null
    const response = await api('/admin/tasks/solution/illustrations', {
      method: 'POST',
      body: JSON.stringify(requestBody(item, existing))
    })
    previews.value = {
      ...previews.value,
      [item.key]: previewFromResponse(response)
    }
  } catch (err) {
    generationError.value = {
      key: item.key,
      message: errorMessage(err, 'Не удалось сгенерировать иллюстрацию'),
      action: 'generate'
    }
  } finally {
    generating.value = false
    generatingKey.value = ''
    generatingAction.value = ''
    generationProgress.value = ''
  }
}

async function confirmItem(item) {
  if (props.disabled || generating.value) {
    return
  }
  resetGenerationState()
  const preview = previews.value[item.key]
  if (!preview) {
    generationError.value = {
      key: item.key,
      message: 'Превью иллюстрации не найдено: сгенерируйте рисунок заново',
      action: 'generate'
    }
    return
  }
  generating.value = true
  generatingKey.value = item.key
  generatingAction.value = 'confirm'
  generationProgress.value = `Подтверждение иллюстрации «${item.caption || illustrationKindLabel(item.kind)}»`
  try {
    const meta = item.type === 'drawing' ? drawingMeta.value[item.drawingId] : null
    const kind = item.type === 'drawing' ? (meta?.kind || item.kind) : item.kind
    const caption = item.type === 'drawing' ? (meta?.caption || item.caption) : item.caption
    const brief = item.type === 'drawing' ? (meta?.brief ?? item.brief) : item.brief
    const payload = item.type === 'drawing'
      ? { content_md: content.value, source_drawing_id: item.drawingId, drawing_id: preview.drawingId }
      : { content_md: content.value, index: item.index, drawing_id: preview.drawingId }
    const response = await api('/admin/tasks/solution/illustrations/confirm', {
      method: 'POST',
      body: JSON.stringify(payload)
    })
    rememberDrawing({
      drawingId: preview.drawingId,
      url: preview.url,
      kind,
      caption,
      brief,
      source: 'task'
    })
    removePreview(item.key, false)
    content.value = response.content_md || ''
  } catch (err) {
    generationError.value = {
      key: item.key,
      message: errorMessage(err, 'Не удалось подтвердить иллюстрацию'),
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
  if (props.disabled || generating.value || !illustrations.value.length) {
    return
  }
  resetGenerationState()
  generating.value = true
  generatingAction.value = 'all'
  try {
    for (let index = 0; index < illustrations.value.length; index += 1) {
      const marker = illustrations.value[index]
      if (!marker || previews.value[marker.key]) {
        continue
      }
      generatingKey.value = marker.key
      generationProgress.value = `Иллюстрация ${index + 1} из ${illustrations.value.length}`
      try {
        const response = await api('/admin/tasks/solution/illustrations', {
          method: 'POST',
          body: JSON.stringify(requestBody({ ...marker, type: 'marker' }, null))
        })
        const current = illustrations.value[index] || marker
        previews.value = {
          ...previews.value,
          [current.key]: previewFromResponse(response)
        }
      } catch (err) {
        generationError.value = {
          key: marker.key,
          message: errorMessage(err, 'Не удалось сгенерировать иллюстрацию'),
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
  if (action === 'confirm') {
    confirmItem(item)
  } else {
    generateItem(item)
  }
}

function generateActionLabel(item) {
  if (generating.value && generatingAction.value === 'generate' && generatingKey.value === item.key) {
    return 'Генерация...'
  }
  if (item.type === 'drawing') {
    return previews.value[item.key] ? 'Сгенерировать заново' : 'Перегенерировать'
  }
  return previews.value[item.key] ? 'Сгенерировать заново' : 'Сгенерировать'
}

function confirmActionLabel(item) {
  if (generating.value && generatingAction.value === 'confirm' && generatingKey.value === item.key) {
    return 'Подтверждение...'
  }
  return 'Подтвердить'
}

onBeforeUnmount(() => {
  clearPreviews()
  emit('busy', false)
})

defineExpose({ clearPreviews, clearDrawingMeta })
</script>

<template>
  <section
    v-if="panelIllustrations.length > 0"
    class="theory-illustrations solution-illustrations"
    aria-label="Иллюстрации"
  >
    <div class="theory-illustrations__head">
      <h3>Иллюстрации ({{ panelIllustrations.length }})</h3>
      <button
        v-if="illustrations.length > 0"
        type="button"
        class="backup-action"
        :disabled="disabled || generating || !hasMissingPreviews"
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
            :disabled="disabled || generating || item.loading || Boolean(item.error)"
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
          <button type="button" class="secondary" :disabled="disabled || generating" @click="retryFailedIllustration">
            Повторить
          </button>
        </p>
        <div class="theory-illustrations__actions">
          <button
            type="button"
            :disabled="disabled || generating || item.loading || Boolean(item.error)"
            @click="generateItem(item)"
          >
            {{ generateActionLabel(item) }}
          </button>
          <button
            v-if="previews[item.key]"
            type="button"
            class="secondary"
            :disabled="disabled || generating"
            @click="confirmItem(item)"
          >
            {{ confirmActionLabel(item) }}
          </button>
        </div>
      </li>
    </ul>
  </section>
</template>
