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
const MIN_SHAPE_SIZE = 2
const MAX_HISTORY_STEPS = 50
const ERASER_WIDTH_FACTOR = 3
const DEFAULT_CAPTION = 'Рисунок к задаче'
const CUBOID_DEPTH_FACTOR = 0.25
const SHAPE_TOOLS = ['line', 'rect', 'ellipse', 'cuboid']
const shapeTools = [
  { value: 'line', label: 'Линия' },
  { value: 'rect', label: 'Прямоугольник' },
  { value: 'ellipse', label: 'Круг/Эллипс' },
  { value: 'cuboid', label: 'Параллелепипед' }
]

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
const elements = ref([])
const activeElement = ref(null)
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
const hasElements = computed(() => elements.value.length > 0)
const hasDrawable = computed(() =>
  elements.value.some((element) => element.kind === 'shape' || element.tool === 'pen')
)
const canInsert = computed(() => hasDrawable.value && !saving.value)

let resizeObserver = null

function resetState() {
  elements.value = []
  activeElement.value = null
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
  activeElement.value = null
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

function commit(nextElements) {
  elements.value = nextElements
  const next = history.value.slice(0, historyIndex.value + 1)
  next.push(nextElements)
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
  elements.value = history.value[historyIndex.value]
  redraw()
}

function redo() {
  if (!canRedo.value) {
    return
  }
  historyIndex.value += 1
  elements.value = history.value[historyIndex.value]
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
  if (saving.value || activeElement.value || !canUndo.value) {
    return
  }

  event.preventDefault()
  undo()
}

function clear() {
  if (!hasElements.value) {
    return
  }
  commit([])
}

function selectTool(value) {
  tool.value = value
}

function selectColor(value) {
  color.value = value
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
  const remap = (element) => {
    const nextWidth = element.width * scale
    if (element.kind === 'shape') {
      return {
        ...element,
        width: nextWidth,
        start: { x: element.start.x * scaleX, y: element.start.y * scaleY },
        end: { x: element.end.x * scaleX, y: element.end.y * scaleY }
      }
    }
    return {
      ...element,
      width: nextWidth,
      points: element.points.map((point) => ({ x: point.x * scaleX, y: point.y * scaleY }))
    }
  }
  canvasSize.value = { width: size.width, height: size.height }
  elements.value = elements.value.map(remap)
  history.value = history.value.map((snapshot) => snapshot.map(remap))
  activeElement.value = activeElement.value ? remap(activeElement.value) : null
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
  for (const element of elements.value) {
    drawElement(context, element)
  }
  if (activeElement.value) {
    drawElement(context, activeElement.value)
  }
}

function drawElement(context, element) {
  if (element.kind === 'shape') {
    drawShape(context, element)
    return
  }
  drawStroke(context, element)
}

function drawShape(context, shape) {
  context.strokeStyle = shape.color
  context.fillStyle = shape.color
  context.lineWidth = shape.width
  context.lineCap = 'round'
  context.lineJoin = 'round'

  if (shape.shape === 'line') {
    context.beginPath()
    context.moveTo(shape.start.x, shape.start.y)
    context.lineTo(shape.end.x, shape.end.y)
    context.stroke()
    return
  }

  if (shape.shape === 'rect') {
    const box = normalizedBox(shape.start, shape.end)
    context.beginPath()
    context.rect(box.x, box.y, box.width, box.height)
    context.stroke()
    return
  }

  if (shape.shape === 'ellipse') {
    const box = normalizedBox(shape.start, shape.end)
    context.beginPath()
    context.ellipse(
      box.x + box.width / 2,
      box.y + box.height / 2,
      box.width / 2,
      box.height / 2,
      0,
      0,
      Math.PI * 2
    )
    context.stroke()
    return
  }

  if (shape.shape === 'cuboid') {
    const box = normalizedBox(shape.start, shape.end)
    const depth = cuboidDepth(box)
    const front = [
      { x: box.x, y: box.y },
      { x: box.x + box.width, y: box.y },
      { x: box.x + box.width, y: box.y + box.height },
      { x: box.x, y: box.y + box.height }
    ]
    context.beginPath()
    context.rect(box.x, box.y, box.width, box.height)
    // Видны только верхнее и правое ребра задней грани; скрытые не рисуем.
    context.moveTo(front[0].x + depth, front[0].y - depth)
    context.lineTo(front[1].x + depth, front[1].y - depth)
    context.lineTo(front[2].x + depth, front[2].y - depth)
    context.moveTo(front[0].x, front[0].y)
    context.lineTo(front[0].x + depth, front[0].y - depth)
    context.moveTo(front[1].x, front[1].y)
    context.lineTo(front[1].x + depth, front[1].y - depth)
    context.moveTo(front[2].x, front[2].y)
    context.lineTo(front[2].x + depth, front[2].y - depth)
    context.stroke()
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

function normalizedBox(start, end) {
  return {
    x: Math.min(start.x, end.x),
    y: Math.min(start.y, end.y),
    width: Math.abs(end.x - start.x),
    height: Math.abs(end.y - start.y)
  }
}

function cuboidDepth(box) {
  return CUBOID_DEPTH_FACTOR * Math.min(box.width, box.height)
}

function constrainShapeEnd(shape, start, end, shiftKey) {
  if (!shiftKey) {
    return end
  }
  const dx = end.x - start.x
  const dy = end.y - start.y
  if (shape === 'line') {
    const length = Math.hypot(dx, dy)
    if (length === 0) {
      return end
    }
    const step = Math.PI / 4
    const angle = Math.round(Math.atan2(dy, dx) / step) * step
    return {
      x: start.x + length * Math.cos(angle),
      y: start.y + length * Math.sin(angle)
    }
  }
  if (shape === 'rect' || shape === 'ellipse') {
    const size = Math.max(Math.abs(dx), Math.abs(dy))
    return {
      x: start.x + (dx < 0 ? -1 : 1) * size,
      y: start.y + (dy < 0 ? -1 : 1) * size
    }
  }
  return end
}

function addPoint(event) {
  const element = activeElement.value
  if (!element) {
    return
  }
  const point = pointFromEvent(event)
  const last = element.points[element.points.length - 1]
  if (last && distance(last, point) < MIN_POINT_DISTANCE) {
    return
  }
  element.points.push(point)
}

function updateShapeEnd(event) {
  const element = activeElement.value
  if (!element || element.kind !== 'shape') {
    return
  }
  element.end = constrainShapeEnd(element.shape, element.start, pointFromEvent(event), event.shiftKey)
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
  const point = pointFromEvent(event)
  if (SHAPE_TOOLS.includes(tool.value)) {
    activeElement.value = {
      kind: 'shape',
      shape: tool.value,
      color: color.value,
      width: width.value,
      start: { ...point },
      end: { ...point }
    }
  } else {
    activeElement.value = {
      kind: 'stroke',
      tool: tool.value,
      color: color.value,
      width: width.value,
      points: [point]
    }
  }
  redraw()
}

function onPointerMove(event) {
  if (event.pointerId !== activePointerId.value || !activeElement.value) {
    return
  }
  event.preventDefault()
  if (activeElement.value.kind === 'shape') {
    updateShapeEnd(event)
    redraw()
    return
  }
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

function finishElement(event) {
  if (event.pointerId !== activePointerId.value) {
    return
  }
  if (event.type === 'pointerup') {
    updateShapeEnd(event)
  }
  const element = activeElement.value
  activePointerId.value = null
  activeElement.value = null
  if (canvas.value?.hasPointerCapture?.(event.pointerId)) {
    canvas.value.releasePointerCapture(event.pointerId)
  }
  if (element && element.kind === 'shape') {
    if (distance(element.start, element.end) >= MIN_SHAPE_SIZE) {
      commit([...elements.value, element])
      return
    }
    redraw()
    return
  }
  if (element && element.points.length > 0) {
    commit([...elements.value, element])
    return
  }
  redraw()
}

function onPointerCancel(event) {
  finishElement(event)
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

function shapeSVG(element) {
  const stroke = `fill="none" stroke="${element.color}" stroke-width="${formatNumber(element.width)}"`

  if (element.shape === 'line') {
    return `<line x1="${formatNumber(element.start.x)}" y1="${formatNumber(element.start.y)}" x2="${formatNumber(element.end.x)}" y2="${formatNumber(element.end.y)}" ${stroke} stroke-linecap="round"/>`
  }

  const box = normalizedBox(element.start, element.end)
  if (element.shape === 'rect') {
    return `<rect x="${formatNumber(box.x)}" y="${formatNumber(box.y)}" width="${formatNumber(box.width)}" height="${formatNumber(box.height)}" ${stroke} stroke-linejoin="round"/>`
  }

  if (element.shape === 'ellipse') {
    return `<ellipse cx="${formatNumber(box.x + box.width / 2)}" cy="${formatNumber(box.y + box.height / 2)}" rx="${formatNumber(box.width / 2)}" ry="${formatNumber(box.height / 2)}" ${stroke}/>`
  }

  const depth = cuboidDepth(box)
  const backX = box.x + depth
  const backY = box.y - depth
  const edges = [
    [backX, backY, backX + box.width, backY],
    [backX + box.width, backY, backX + box.width, backY + box.height],
    [box.x, box.y, backX, backY],
    [box.x + box.width, box.y, backX + box.width, backY],
    [box.x + box.width, box.y + box.height, backX + box.width, backY + box.height]
  ]
  return [
    `<g ${stroke} stroke-linecap="round" stroke-linejoin="round">`,
    `<rect x="${formatNumber(box.x)}" y="${formatNumber(box.y)}" width="${formatNumber(box.width)}" height="${formatNumber(box.height)}"/>`,
    ...edges.map(
      ([x1, y1, x2, y2]) => `<line x1="${formatNumber(x1)}" y1="${formatNumber(y1)}" x2="${formatNumber(x2)}" y2="${formatNumber(y2)}"/>`
    ),
    '</g>'
  ].join('')
}

function elementSVG(element) {
  if (element.kind === 'shape') {
    return shapeSVG(element)
  }
  const strokeColor = element.tool === 'eraser' ? '#ffffff' : element.color
  const lineWidth = element.tool === 'eraser' ? element.width * ERASER_WIDTH_FACTOR : element.width
  return `<path d="${pathData(element.points)}" fill="none" stroke="${strokeColor}" stroke-width="${formatNumber(lineWidth)}" stroke-linecap="round" stroke-linejoin="round"/>`
}

function buildSVG() {
  const logicalWidth = canvasSize.value.width
  const logicalHeight = canvasSize.value.height
  const content = elements.value.map(elementSVG)

  return [
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${logicalWidth} ${logicalHeight}" width="${logicalWidth}" height="${logicalHeight}">`,
    `<rect width="${logicalWidth}" height="${logicalHeight}" fill="#ffffff"/>`,
    ...content,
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
          Нарисуйте схему пером или мышью. Фигуры рисуются перетаскиванием, при удержании Shift линия ограничивается углом 45°, прямоугольник становится квадратом, а эллипс — кругом. Ластик стирает белым цветом, история хранит до 50 шагов, Ctrl+Z (Ctrl+я в русской раскладке) отменяет последний шаг.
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

          <div class="drawing-dialog__group" role="group" aria-label="Фигуры">
            <button
              v-for="item in shapeTools"
              :key="item.value"
              type="button"
              class="secondary drawing-dialog__tool"
              :aria-pressed="tool === item.value"
              :disabled="saving"
              @click="selectTool(item.value)"
            >
              {{ item.label }}
            </button>
          </div>

          <div class="drawing-dialog__group" role="group" aria-label="История">
            <button type="button" class="secondary" :disabled="!canUndo || saving" @click="undo">Отмена</button>
            <button type="button" class="secondary" :disabled="!canRedo || saving" @click="redo">Повтор</button>
            <button type="button" class="secondary" :disabled="!hasElements || saving" @click="clear">Очистить</button>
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
          @pointerup="finishElement"
          @pointercancel="onPointerCancel"
          @lostpointercapture="finishElement"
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
