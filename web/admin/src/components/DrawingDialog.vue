<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api, jsonBody } from '../api'

const sizes = [
  { width: 654, height: 458 },
  { width: 640, height: 400 },
  { width: 480, height: 320 },
  { width: 320, height: 200 }
]
const DEFAULT_SIZE = { width: 320, height: 200 }
const MIN_POINT_DISTANCE = 0.8
const MAX_HISTORY_STEPS = 50
const ERASER_WIDTH_FACTOR = 3
const DEFAULT_CAPTION = 'Рисунок к задаче'

const colors = [
  { value: '#111111', label: 'Чёрный' },
  { value: '#c62828', label: 'Красный' },
  { value: '#1565c0', label: 'Синий' },
  { value: '#2e7d32', label: 'Зелёный' }
]

const widths = [
  { value: 1, label: 'Ультратонкая' },
  { value: 2, label: 'Тонкая' },
  { value: 4, label: 'Средняя' },
  { value: 8, label: 'Толстая' }
]
const DEFAULT_WIDTH = widths[1].value

const props = defineProps({
  open: { type: Boolean, default: false }
})
const emit = defineEmits(['update:open', 'insert'])

const dialog = ref(null)
const canvas = ref(null)
const strokes = ref([])
const activeStroke = ref(null)
const activePointerId = ref(null)
const canvasSize = ref({ ...DEFAULT_SIZE })
const tool = ref('pen')
const color = ref(colors[0].value)
const width = ref(DEFAULT_WIDTH)
const caption = ref(DEFAULT_CAPTION)
const penSeen = ref(false)
const error = ref('')
const saving = ref(false)

const history = ref([[]])
const historyIndex = ref(0)

const canUndo = computed(() => historyIndex.value > 0)
const canRedo = computed(() => historyIndex.value < history.value.length - 1)
const hasStrokes = computed(() => strokes.value.length > 0)
const hasPenStrokes = computed(() => strokes.value.some((stroke) => stroke.tool === 'pen'))
const canInsert = computed(() => hasPenStrokes.value && !saving.value)

let resizeObserver = null

function resetState() {
  strokes.value = []
  activeStroke.value = null
  activePointerId.value = null
  history.value = [[]]
  historyIndex.value = 0
  tool.value = 'pen'
  color.value = colors[0].value
  width.value = DEFAULT_WIDTH
  caption.value = DEFAULT_CAPTION
  penSeen.value = false
  error.value = ''
  saving.value = false
  canvasSize.value = { ...DEFAULT_SIZE }
}

function openDialog() {
  resetState()
  nextTick(() => {
    if (dialog.value && !dialog.value.open) {
      dialog.value.showModal()
    }
    resizeCanvas()
  })
}

function closeDialog() {
  if (dialog.value?.open) {
    dialog.value.close()
  }
}

function onDialogClose() {
  activePointerId.value = null
  activeStroke.value = null
  emit('update:open', false)
}

function onBackdropClick(event) {
  if (event.target === dialog.value) {
    closeDialog()
  }
}

watch(
  () => props.open,
  (open) => {
    if (open) {
      openDialog()
      return
    }
    closeDialog()
  }
)

function commit(nextStrokes) {
  strokes.value = nextStrokes
  const next = history.value.slice(0, historyIndex.value + 1)
  next.push(nextStrokes)
  while (next.length > MAX_HISTORY_STEPS + 1) {
    next.shift()
  }
  history.value = next
  historyIndex.value = next.length - 1
  redraw()
}

function undo() {
  if (!canUndo.value) {
    return
  }
  historyIndex.value -= 1
  strokes.value = history.value[historyIndex.value]
  redraw()
}

function redo() {
  if (!canRedo.value) {
    return
  }
  historyIndex.value += 1
  strokes.value = history.value[historyIndex.value]
  redraw()
}

function onKeyDown(event) {
  if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) {
    return
  }
  const key = event.key.toLowerCase()
  // code не зависит от раскладки; key нужен для окружений, где code пустой.
  if (event.code !== 'KeyZ' && key !== 'z' && key !== 'я') {
    return
  }
  const target = event.target
  if (target instanceof Element && target.closest('input, textarea, select, [contenteditable="true"]')) {
    return
  }
  if (saving.value || activeStroke.value || !canUndo.value) {
    return
  }

  event.preventDefault()
  undo()
}

function clear() {
  if (!hasStrokes.value) {
    return
  }
  commit([])
}

function selectTool(value) {
  tool.value = value
}

function selectColor(value) {
  color.value = value
  tool.value = 'pen'
}

function selectWidth(value) {
  width.value = value
}

function selectSize(size) {
  const current = canvasSize.value
  if (current.width === size.width && current.height === size.height) {
    return
  }
  const scaleX = size.width / current.width
  const scaleY = size.height / current.height
  const scale = (scaleX + scaleY) / 2
  const remap = (stroke) => ({
    ...stroke,
    width: stroke.width * scale,
    points: stroke.points.map((point) => ({ x: point.x * scaleX, y: point.y * scaleY }))
  })
  canvasSize.value = { width: size.width, height: size.height }
  strokes.value = strokes.value.map(remap)
  history.value = history.value.map((snapshot) => snapshot.map(remap))
  activeStroke.value = activeStroke.value ? remap(activeStroke.value) : null
  nextTick(resizeCanvas)
}

function resizeCanvas() {
  const element = canvas.value
  if (!element) {
    return
  }
  const rect = element.getBoundingClientRect()
  const dpr = window.devicePixelRatio || 1
  const pixelWidth = Math.max(1, Math.round(rect.width * dpr))
  const pixelHeight = Math.max(1, Math.round(rect.height * dpr))
  if (element.width !== pixelWidth || element.height !== pixelHeight) {
    element.width = pixelWidth
    element.height = pixelHeight
  }
  redraw()
}

function redraw() {
  const element = canvas.value
  if (!element) {
    return
  }
  const context = element.getContext('2d')
  if (!context) {
    return
  }
  const logicalWidth = canvasSize.value.width
  const logicalHeight = canvasSize.value.height
  context.setTransform(element.width / logicalWidth, 0, 0, element.height / logicalHeight, 0, 0)
  context.fillStyle = '#ffffff'
  context.fillRect(0, 0, logicalWidth, logicalHeight)
  for (const stroke of strokes.value) {
    drawStroke(context, stroke)
  }
  if (activeStroke.value) {
    drawStroke(context, activeStroke.value)
  }
}

function drawStroke(context, stroke) {
  const points = stroke.points || []
  if (points.length === 0) {
    return
  }
  const strokeColor = stroke.tool === 'eraser' ? '#ffffff' : stroke.color
  const lineWidth = stroke.tool === 'eraser' ? stroke.width * ERASER_WIDTH_FACTOR : stroke.width
  context.strokeStyle = strokeColor
  context.fillStyle = strokeColor
  context.lineWidth = lineWidth
  context.lineCap = 'round'
  context.lineJoin = 'round'

  if (points.length === 1) {
    context.beginPath()
    context.arc(points[0].x, points[0].y, Math.max(lineWidth / 2, 0.5), 0, Math.PI * 2)
    context.fill()
    return
  }

  context.beginPath()
  context.moveTo(points[0].x, points[0].y)
  for (let index = 1; index < points.length - 1; index += 1) {
    const current = points[index]
    const next = points[index + 1]
    context.quadraticCurveTo(current.x, current.y, (current.x + next.x) / 2, (current.y + next.y) / 2)
  }
  const last = points[points.length - 1]
  context.lineTo(last.x, last.y)
  context.stroke()
}

function pointFromEvent(event) {
  const rect = canvas.value.getBoundingClientRect()
  return {
    x: ((event.clientX - rect.left) / rect.width) * canvasSize.value.width,
    y: ((event.clientY - rect.top) / rect.height) * canvasSize.value.height
  }
}

function distance(a, b) {
  return Math.hypot(a.x - b.x, a.y - b.y)
}

function addPoint(event) {
  const stroke = activeStroke.value
  if (!stroke) {
    return
  }
  const point = pointFromEvent(event)
  const last = stroke.points[stroke.points.length - 1]
  if (last && distance(last, point) < MIN_POINT_DISTANCE) {
    return
  }
  stroke.points.push(point)
}

function onPointerDown(event) {
  if (saving.value) {
    return
  }
  if (event.pointerType === 'touch' && penSeen.value) {
    return
  }
  if (event.pointerType === 'pen') {
    penSeen.value = true
  }
  if (event.pointerType === 'mouse' && event.button !== 0) {
    return
  }
  if (!event.isPrimary) {
    return
  }

  event.preventDefault()
  canvas.value?.setPointerCapture?.(event.pointerId)
  activePointerId.value = event.pointerId
  activeStroke.value = {
    tool: tool.value,
    color: color.value,
    width: width.value,
    points: [pointFromEvent(event)]
  }
  redraw()
}

function onPointerMove(event) {
  if (event.pointerId !== activePointerId.value || !activeStroke.value) {
    return
  }
  event.preventDefault()
  const coalesced = typeof event.getCoalescedEvents === 'function' ? event.getCoalescedEvents() : []
  if (coalesced.length > 0) {
    for (const sample of coalesced) {
      addPoint(sample)
    }
  } else {
    addPoint(event)
  }
  redraw()
}

function finishStroke(event) {
  if (event.pointerId !== activePointerId.value) {
    return
  }
  const stroke = activeStroke.value
  activePointerId.value = null
  activeStroke.value = null
  if (canvas.value?.hasPointerCapture?.(event.pointerId)) {
    canvas.value.releasePointerCapture(event.pointerId)
  }
  if (stroke && stroke.points.length > 0) {
    commit([...strokes.value, stroke])
    return
  }
  redraw()
}

function onPointerCancel(event) {
  finishStroke(event)
}

function formatNumber(value) {
  const rounded = Math.round(value * 10) / 10
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1)
}

function simplifyPoints(points) {
  if (points.length <= 2) {
    return points
  }
  const result = [points[0]]
  for (let index = 1; index < points.length; index += 1) {
    if (distance(result[result.length - 1], points[index]) >= MIN_POINT_DISTANCE) {
      result.push(points[index])
    }
  }
  return result
}

function pathData(points) {
  const simplified = simplifyPoints(points)
  if (simplified.length === 1) {
    const point = simplified[0]
    return `M ${formatNumber(point.x)} ${formatNumber(point.y)} L ${formatNumber(point.x + 0.1)} ${formatNumber(point.y)}`
  }

  let data = `M ${formatNumber(simplified[0].x)} ${formatNumber(simplified[0].y)}`
  for (let index = 1; index < simplified.length - 1; index += 1) {
    const current = simplified[index]
    const next = simplified[index + 1]
    data += ` Q ${formatNumber(current.x)} ${formatNumber(current.y)} ${formatNumber((current.x + next.x) / 2)} ${formatNumber((current.y + next.y) / 2)}`
  }
  const last = simplified[simplified.length - 1]
  data += ` L ${formatNumber(last.x)} ${formatNumber(last.y)}`

  return data
}

function buildSVG() {
  const logicalWidth = canvasSize.value.width
  const logicalHeight = canvasSize.value.height
  const paths = strokes.value.map((stroke) => {
    const strokeColor = stroke.tool === 'eraser' ? '#ffffff' : stroke.color
    const lineWidth = stroke.tool === 'eraser' ? stroke.width * ERASER_WIDTH_FACTOR : stroke.width
    return `<path d="${pathData(stroke.points)}" fill="none" stroke="${strokeColor}" stroke-width="${formatNumber(lineWidth)}" stroke-linecap="round" stroke-linejoin="round"/>`
  })

  return [
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${logicalWidth} ${logicalHeight}" width="${logicalWidth}" height="${logicalHeight}">`,
    `<rect width="${logicalWidth}" height="${logicalHeight}" fill="#ffffff"/>`,
    ...paths,
    '</svg>'
  ].join('')
}

async function save() {
  if (!canInsert.value) {
    return
  }
  error.value = ''
  saving.value = true
  try {
    const result = await api('/admin/tools/drawings/manual', {
      method: 'POST',
      body: jsonBody({ svg: buildSVG(), caption: caption.value })
    })
    emit('insert', { url: result.url, caption: result.caption || caption.value })
    closeDialog()
  } catch (err) {
    error.value = err.fields?.svg || err.fields?.caption || err.message || 'Не удалось сохранить рисунок'
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  resizeObserver = new ResizeObserver(resizeCanvas)
  if (canvas.value) {
    resizeObserver.observe(canvas.value)
  }
  if (props.open) {
    openDialog()
  }
})

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
})
</script>

<template>
  <Teleport to="body">
    <dialog
      ref="dialog"
      class="drawing-dialog"
      aria-labelledby="drawing-dialog-title"
      @close="onDialogClose"
      @click="onBackdropClick"
      @keydown="onKeyDown"
    >
      <article>
        <header>
          <strong id="drawing-dialog-title">Рисунок от руки</strong>
          <button type="button" class="admin-help-close" aria-label="Закрыть" @click="closeDialog">×</button>
        </header>

        <p class="admin-hint drawing-dialog__hint">
          Нарисуйте схему пером или мышью. Ластик стирает белым цветом, история хранит до 50 шагов, Ctrl+Z (Ctrl+я в русской раскладке) отменяет последний шаг.
        </p>

        <div class="drawing-dialog__tools">
          <div class="drawing-dialog__group" role="group" aria-label="Инструмент">
            <button
              type="button"
              class="secondary drawing-dialog__tool"
              :aria-pressed="tool === 'pen'"
              :disabled="saving"
              @click="selectTool('pen')"
            >
              Перо
            </button>
            <button
              type="button"
              class="secondary drawing-dialog__tool"
              :aria-pressed="tool === 'eraser'"
              :disabled="saving"
              @click="selectTool('eraser')"
            >
              Ластик
            </button>
          </div>

          <div class="drawing-dialog__group" role="group" aria-label="История">
            <button type="button" class="secondary" :disabled="!canUndo || saving" @click="undo">Отмена</button>
            <button type="button" class="secondary" :disabled="!canRedo || saving" @click="redo">Повтор</button>
            <button type="button" class="secondary" :disabled="!hasStrokes || saving" @click="clear">Очистить</button>
          </div>
        </div>

        <div class="drawing-dialog__group" role="group" aria-label="Размер холста">
          <button
            v-for="item in sizes"
            :key="`${item.width}x${item.height}`"
            type="button"
            class="secondary drawing-dialog__size"
            :aria-pressed="canvasSize.width === item.width && canvasSize.height === item.height"
            :disabled="saving"
            @click="selectSize(item)"
          >
            {{ item.width }}×{{ item.height }}
          </button>
        </div>

        <div class="drawing-dialog__group" role="group" aria-label="Толщина штриха">
          <button
            v-for="item in widths"
            :key="item.value"
            type="button"
            class="secondary drawing-dialog__width"
            :aria-pressed="width === item.value"
            :disabled="saving"
            @click="selectWidth(item.value)"
          >
            {{ item.label }}
          </button>
        </div>

        <div class="drawing-dialog__group" role="group" aria-label="Цвет штриха">
          <button
            v-for="item in colors"
            :key="item.value"
            type="button"
            class="drawing-dialog__color"
            :class="{ 'is-selected': color === item.value }"
            :style="{ '--drawing-color': item.value }"
            :aria-label="item.label"
            :aria-pressed="color === item.value"
            :disabled="saving"
            @click="selectColor(item.value)"
          ></button>
        </div>

        <canvas
          ref="canvas"
          class="drawing-dialog__canvas"
          :style="{
            '--drawing-aspect': `${canvasSize.width} / ${canvasSize.height}`,
            '--drawing-max-width': `calc(58vh * ${canvasSize.width} / ${canvasSize.height})`
          }"
          aria-label="Холст для рисования"
          :aria-busy="saving"
          @pointerdown="onPointerDown"
          @pointermove="onPointerMove"
          @pointerup="finishStroke"
          @pointercancel="onPointerCancel"
          @lostpointercapture="finishStroke"
        ></canvas>

        <label class="drawing-dialog__caption">
          Подпись
          <input v-model="caption" type="text" :disabled="saving" placeholder="Рисунок к задаче" />
        </label>

        <p v-if="error" class="admin-error" role="alert">
          {{ error }}
          <button type="button" class="secondary" :disabled="saving" @click="save">Повторить</button>
        </p>
        <p v-if="saving" class="admin-hint" role="status" aria-live="polite">Сохранение рисунка…</p>

        <footer class="drawing-dialog__footer">
          <button type="button" class="secondary" :disabled="saving" @click="closeDialog">Отмена</button>
          <button type="button" :disabled="!canInsert" @click="save">
            {{ saving ? 'Сохранение…' : 'Вставить' }}
          </button>
        </footer>
      </article>
    </dialog>
  </Teleport>
</template>
