<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api, jsonBody } from '../api'
import ToolIcon from './ToolIcon.vue'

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
const PARALLELOGRAM_SKEW_FACTOR = 0.25
const TRAPEZOID_TOP_FACTOR = 0.5
const ARC_SAGITTA_FACTOR = 0.25
const SHIFT_ARC_SAGITTA_FACTOR = 0.5
const ACUTE_TRIANGLE_BASE_FACTOR = 1.5
const OBTUSE_TRIANGLE_HEIGHT_FACTOR = 0.35
const OBTUSE_TRIANGLE_APEX_FACTOR = 0.35
const OBTUSE_BASE_OFFSET_FACTOR = 0.35
const RIGHT_ANGLE_MARKER_SIZE = 9
const TRAPEZOID_RIGHT_SHAPES = ['trapezoid-right-left', 'trapezoid-right-right']
const RIGHT_ANGLE_MARKER_SHAPES = ['triangle-right', 'triangle-right-right', ...TRAPEZOID_RIGHT_SHAPES]
const TRAPEZOID_FREE = 'trapezoid-free'
const RIGHT_ANGLE = 'right-angle'
const POLYGON_SHAPES = [
  'parallelogram',
  'rhombus',
  'triangle-acute',
  'triangle-right',
  'triangle-right-right',
  'triangle-obtuse',
  'triangle-obtuse-base',
  'triangle-obtuse-base-right',
  'trapezoid-isosceles',
  'trapezoid-right-left',
  'trapezoid-right-right',
  TRAPEZOID_FREE
]
const SHAPE_TOOLS = [
  'line',
  'rect',
  'parallelogram',
  'rhombus',
  'triangle-acute',
  'triangle-right',
  'triangle-right-right',
  'triangle-obtuse',
  'triangle-obtuse-base',
  'triangle-obtuse-base-right',
  'ellipse',
  'arc',
  'cuboid',
  'trapezoid-isosceles',
  'trapezoid-right-left',
  'trapezoid-right-right',
  RIGHT_ANGLE
]
const figureTools = [
  { value: 'line', label: 'Линия' },
  { value: 'rect', label: 'Прямоугольник' },
  { value: 'parallelogram', label: 'Параллелограмм' },
  { value: 'rhombus', label: 'Ромб' },
  { value: 'triangle-acute', label: 'Остроугольный треугольник' },
  { value: 'triangle-right', label: 'Прямоугольный треугольник' },
  { value: 'triangle-right-right', label: 'Прямоугольный треугольник с прямым углом справа' },
  { value: 'triangle-obtuse', label: 'Тупоугольный треугольник' },
  { value: 'triangle-obtuse-base', label: 'Тупоугольный с углом при основании' },
  { value: 'triangle-obtuse-base-right', label: 'Тупоугольный с углом при основании справа' },
  { value: 'ellipse', label: 'Круг/Эллипс' },
  { value: 'arc', label: 'Дуга' },
  { value: 'cuboid', label: 'Параллелепипед' }
]
const trapezoidTools = [
  { value: 'trapezoid-isosceles', label: 'Равнобедренная' },
  { value: 'trapezoid-right-left', label: 'Прямоугольная слева' },
  { value: 'trapezoid-right-right', label: 'Прямоугольная справа' },
  { value: TRAPEZOID_FREE, label: 'Произвольная' }
]
const toolLabels = {
  pen: 'Перо',
  eraser: 'Ластик',
  line: 'Линия',
  rect: 'Прямоугольник',
  parallelogram: 'Параллелограмм',
  rhombus: 'Ромб',
  'triangle-acute': 'Остроугольный треугольник',
  'triangle-right': 'Прямоугольный треугольник',
  'triangle-right-right': 'Прямоугольный треугольник с прямым углом справа',
  'triangle-obtuse': 'Тупоугольный треугольник',
  'triangle-obtuse-base': 'Тупоугольный треугольник с углом при основании',
  'triangle-obtuse-base-right': 'Тупоугольный треугольник с углом при основании справа',
  ellipse: 'Круг/Эллипс',
  arc: 'Дуга',
  cuboid: 'Параллелепипед',
  'trapezoid-isosceles': 'Равнобедренная трапеция',
  'trapezoid-right-left': 'Прямоугольная трапеция слева',
  'trapezoid-right-right': 'Прямоугольная трапеция справа',
  [TRAPEZOID_FREE]: 'Произвольная трапеция',
  [RIGHT_ANGLE]: 'Прямой угол'
}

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
const DEFAULT_WIDTH = widths[0].value

const props = defineProps({
  open: { type: Boolean, default: false }
})
const emit = defineEmits(['update:open', 'insert'])

const dialog = ref(null)
const canvas = ref(null)
const elements = ref([])
const activeElement = ref(null)
const pendingBase = ref(null)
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
  pendingBase.value = null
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

function resetPendingTrapezoid() {
  pendingBase.value = null
}

function closeDialog() {
  if (dialog.value?.open) {
    dialog.value.close()
  }
}

function onDialogClose() {
  resetPendingTrapezoid()
  activePointerId.value = null
  activeElement.value = null
  emit('update:open', false)
}

function onDialogCancel(event) {
  if (!pendingBase.value) {
    return
  }
  event.preventDefault()
  resetPendingTrapezoid()
  redraw()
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
  resetPendingTrapezoid()
  historyIndex.value -= 1
  elements.value = history.value[historyIndex.value]
  redraw()
}

function redo() {
  if (!canRedo.value) {
    return
  }
  resetPendingTrapezoid()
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
  resetPendingTrapezoid()
  if (!hasElements.value) {
    redraw()
    return
  }
  commit([])
}

function selectTool(value) {
  resetPendingTrapezoid()
  tool.value = value
}

function selectColor(value) {
  resetPendingTrapezoid()
  color.value = value
}

function selectWidth(value) {
  resetPendingTrapezoid()
  width.value = value
}

function selectSize(size) {
  const current = canvasSize.value
  if (current.width === size.width && current.height === size.height) {
    return
  }
  resetPendingTrapezoid()
  const scaleX = size.width / current.width
  const scaleY = size.height / current.height
  const scale = (scaleX + scaleY) / 2
  const remap = (element) => {
    const nextWidth = element.width * scale
    if (element.kind === 'trapezoid-base') {
      return {
        ...element,
        width: nextWidth,
        start: { x: element.start.x * scaleX, y: element.start.y * scaleY },
        end: { x: element.end.x * scaleX, y: element.end.y * scaleY }
      }
    }
    if (element.kind === 'shape') {
      if (element.shape === TRAPEZOID_FREE) {
        return {
          ...element,
          width: nextWidth,
          points: element.points.map((point) => ({ x: point.x * scaleX, y: point.y * scaleY }))
        }
      }
      const start = { x: element.start.x * scaleX, y: element.start.y * scaleY }
      if (element.shape === RIGHT_ANGLE) {
        return {
          ...element,
          width: nextWidth,
          start,
          end: {
            x: start.x + (element.end.x - element.start.x) * scale,
            y: start.y + (element.end.y - element.start.y) * scale
          }
        }
      }
      const next = {
        ...element,
        width: nextWidth,
        start,
        end: { x: element.end.x * scaleX, y: element.end.y * scaleY }
      }
      if (element.shape === 'arc') {
        next.sagittaRatio = element.sagittaRatio ?? ARC_SAGITTA_FACTOR
      }
      if (element.angleSize) {
        next.angleSize = element.angleSize * scale
      }
      return next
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
  if (pendingBase.value) {
    drawPendingBase(context)
  }
  if (activeElement.value) {
    drawElement(context, activeElement.value)
  }
}

function drawPendingBase(context) {
  const base = pendingBase.value
  context.strokeStyle = color.value
  context.lineWidth = width.value
  context.lineCap = 'round'
  context.lineJoin = 'round'
  context.beginPath()
  context.moveTo(base.x1, base.y)
  context.lineTo(base.x2, base.y)
  context.stroke()
}

function drawElement(context, element) {
  if (element.kind === 'shape') {
    drawShape(context, element)
    return
  }
  if (element.kind === 'trapezoid-base') {
    context.strokeStyle = element.color
    context.lineWidth = element.width
    context.lineCap = 'round'
    context.beginPath()
    context.moveTo(element.start.x, element.start.y)
    context.lineTo(element.end.x, element.start.y)
    context.stroke()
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
    return
  }

  if (POLYGON_SHAPES.includes(shape.shape)) {
    const points = shapePolygonPoints(shape)
    if (!points || points.length < 3) {
      return
    }
    context.beginPath()
    context.moveTo(points[0].x, points[0].y)
    for (let index = 1; index < points.length; index += 1) {
      context.lineTo(points[index].x, points[index].y)
    }
    context.closePath()
    context.stroke()
    if (RIGHT_ANGLE_MARKER_SHAPES.includes(shape.shape)) {
      const marker = shapeRightAnglePoints(shape)
      context.beginPath()
      context.moveTo(marker[0].x, marker[0].y)
      context.lineTo(marker[1].x, marker[1].y)
      context.lineTo(marker[2].x, marker[2].y)
      context.stroke()
    }
    return
  }

  if (shape.shape === 'arc') {
    const arc = arcGeometry(shape.start, shape.end, shape.sagittaRatio ?? ARC_SAGITTA_FACTOR)
    if (!arc) {
      return
    }
    context.beginPath()
    context.arc(arc.center.x, arc.center.y, arc.radius, arc.startAngle, arc.endAngle, arc.anticlockwise)
    context.stroke()
    return
  }

  if (shape.shape === RIGHT_ANGLE) {
    const points = rightAngleGeometry(shape.start, shape.end)
    if (!points) {
      return
    }
    context.beginPath()
    context.moveTo(points[0].x, points[0].y)
    context.lineTo(points[1].x, points[1].y)
    context.lineTo(points[2].x, points[2].y)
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

function parallelogramPoints(box) {
  const skew = PARALLELOGRAM_SKEW_FACTOR * Math.min(box.width, box.height)
  return [
    { x: box.x + skew, y: box.y },
    { x: box.x + box.width, y: box.y },
    { x: box.x + box.width - skew, y: box.y + box.height },
    { x: box.x, y: box.y + box.height }
  ]
}

function rhombusPoints(box) {
  const cx = box.x + box.width / 2
  const cy = box.y + box.height / 2
  return [
    { x: cx, y: box.y },
    { x: box.x + box.width, y: cy },
    { x: cx, y: box.y + box.height },
    { x: box.x, y: cy }
  ]
}

function trapezoidIsoscelesPoints(box) {
  const topWidth = box.width * TRAPEZOID_TOP_FACTOR
  const topX = box.x + (box.width - topWidth) / 2
  return [
    { x: topX, y: box.y },
    { x: topX + topWidth, y: box.y },
    { x: box.x + box.width, y: box.y + box.height },
    { x: box.x, y: box.y + box.height }
  ]
}

function trapezoidRightLeftPoints(box) {
  const topWidth = box.width * TRAPEZOID_TOP_FACTOR
  return [
    { x: box.x, y: box.y },
    { x: box.x + topWidth, y: box.y },
    { x: box.x + box.width, y: box.y + box.height },
    { x: box.x, y: box.y + box.height }
  ]
}

function trapezoidRightRightPoints(box) {
  const topWidth = box.width * TRAPEZOID_TOP_FACTOR
  const topX = box.x + box.width - topWidth
  return [
    { x: topX, y: box.y },
    { x: box.x + box.width, y: box.y },
    { x: box.x + box.width, y: box.y + box.height },
    { x: box.x, y: box.y + box.height }
  ]
}

function triangleAcutePoints(box) {
  // Равнобедренный треугольник остроугольный, пока основание меньше удвоенной высоты.
  const baseWidth = Math.min(box.width, box.height * ACUTE_TRIANGLE_BASE_FACTOR)
  const baseX = box.x + (box.width - baseWidth) / 2
  return [
    { x: box.x + box.width / 2, y: box.y },
    { x: baseX + baseWidth, y: box.y + box.height },
    { x: baseX, y: box.y + box.height }
  ]
}

function triangleRightPoints(box, mirror = false) {
  if (mirror) {
    return [
      { x: box.x + box.width, y: box.y },
      { x: box.x + box.width, y: box.y + box.height },
      { x: box.x, y: box.y + box.height }
    ]
  }
  return [
    { x: box.x, y: box.y },
    { x: box.x + box.width, y: box.y + box.height },
    { x: box.x, y: box.y + box.height }
  ]
}

function cornerRightAnglePoints(box, corner, size = RIGHT_ANGLE_MARKER_SIZE) {
  if (corner === 'bottom-right') {
    const vertexX = box.x + box.width
    const vertexY = box.y + box.height
    return [
      { x: vertexX, y: vertexY - size },
      { x: vertexX - size, y: vertexY - size },
      { x: vertexX - size, y: vertexY }
    ]
  }
  const vertexX = box.x
  const vertexY = box.y + box.height
  return [
    { x: vertexX, y: vertexY - size },
    { x: vertexX + size, y: vertexY - size },
    { x: vertexX + size, y: vertexY }
  ]
}

function shapeRightAnglePoints(shape) {
  const box = normalizedBox(shape.start, shape.end)
  const size = shape.angleSize ?? RIGHT_ANGLE_MARKER_SIZE
  const corner = shape.shape === 'triangle-right-right' || shape.shape === 'trapezoid-right-right'
    ? 'bottom-right'
    : 'bottom-left'
  return cornerRightAnglePoints(box, corner, size)
}

function triangleObtusePoints(box) {
  // Высота меньше половины основания, поэтому угол при вершине тупой;
  // вершина смещена от середины, чтобы треугольник был разносторонним.
  const height = Math.min(box.height, box.width * OBTUSE_TRIANGLE_HEIGHT_FACTOR)
  const apexX = box.x + box.width * OBTUSE_TRIANGLE_APEX_FACTOR
  const apexY = box.y + box.height - height
  return [
    { x: apexX, y: apexY },
    { x: box.x + box.width, y: box.y + box.height },
    { x: box.x, y: box.y + box.height }
  ]
}

function triangleObtuseBasePoints(box, mirror = false) {
  if (mirror) {
    return [
      { x: box.x + box.width, y: box.y },
      { x: box.x, y: box.y + box.height },
      { x: box.x + box.width * (1 - OBTUSE_BASE_OFFSET_FACTOR), y: box.y + box.height }
    ]
  }
  // Вершина левее левого конца основания: угол при основании тупой.
  return [
    { x: box.x, y: box.y },
    { x: box.x + box.width, y: box.y + box.height },
    { x: box.x + box.width * OBTUSE_BASE_OFFSET_FACTOR, y: box.y + box.height }
  ]
}

function shapePolygonPoints(element) {
  if (element.shape === TRAPEZOID_FREE) {
    return element.points
  }
  const box = normalizedBox(element.start, element.end)
  if (element.shape === 'parallelogram') {
    return parallelogramPoints(box)
  }
  if (element.shape === 'rhombus') {
    return rhombusPoints(box)
  }
  if (element.shape === 'triangle-acute') {
    return triangleAcutePoints(box)
  }
  if (element.shape === 'triangle-right') {
    return triangleRightPoints(box)
  }
  if (element.shape === 'triangle-right-right') {
    return triangleRightPoints(box, true)
  }
  if (element.shape === 'triangle-obtuse') {
    return triangleObtusePoints(box)
  }
  if (element.shape === 'triangle-obtuse-base') {
    return triangleObtuseBasePoints(box)
  }
  if (element.shape === 'triangle-obtuse-base-right') {
    return triangleObtuseBasePoints(box, true)
  }
  if (element.shape === 'trapezoid-isosceles') {
    return trapezoidIsoscelesPoints(box)
  }
  if (element.shape === 'trapezoid-right-left') {
    return trapezoidRightLeftPoints(box)
  }
  return trapezoidRightRightPoints(box)
}

function arcGeometry(start, end, sagittaRatio) {
  const dx = end.x - start.x
  const dy = end.y - start.y
  const chord = Math.hypot(dx, dy)
  if (chord === 0) {
    return null
  }
  const sagitta = chord * sagittaRatio
  const radius = (sagitta * sagitta + (chord * chord) / 4) / (2 * sagitta)
  // Нормаль к хорде; обратное направление перетаскивания меняет сторону изгиба.
  const nx = -dy / chord
  const ny = dx / chord
  const mx = (start.x + end.x) / 2
  const my = (start.y + end.y) / 2
  const center = { x: mx - nx * (radius - sagitta), y: my - ny * (radius - sagitta) }
  const startAngle = Math.atan2(start.y - center.y, start.x - center.x)
  const endAngle = Math.atan2(end.y - center.y, end.x - center.x)
  const bulge = { x: mx + nx * sagitta, y: my + ny * sagitta }
  const bulgeAngle = Math.atan2(bulge.y - center.y, bulge.x - center.x)
  const normalize = (angle) => {
    const full = Math.PI * 2
    return ((angle % full) + full) % full
  }
  const delta = normalize(endAngle - startAngle)
  const bulgeDelta = normalize(bulgeAngle - startAngle)
  const anticlockwise = bulgeDelta > delta
  return {
    radius,
    center,
    startAngle,
    endAngle,
    anticlockwise,
    largeArc: sagitta > chord / 2 + 1e-6 ? 1 : 0,
    // В SVG sweep-flag=1 соответствует положительному направлению угла (y вниз).
    sweep: anticlockwise ? 0 : 1
  }
}

function rightAngleGeometry(start, end) {
  const dx = end.x - start.x
  const dy = end.y - start.y
  const length = Math.hypot(dx, dy)
  if (length === 0) {
    return null
  }
  const ux = dx / length
  const uy = dy / length
  const side = length / Math.SQRT2
  const cos = Math.SQRT1_2
  const sin = Math.SQRT1_2
  const a = {
    x: start.x + side * (ux * cos - uy * sin),
    y: start.y + side * (ux * sin + uy * cos)
  }
  const b = {
    x: start.x + side * (ux * cos + uy * sin),
    y: start.y + side * (-ux * sin + uy * cos)
  }
  return [a, { ...end }, b]
}

function freeTrapezoidPoints(baseA, baseB) {
  const top = baseA.y <= baseB.y ? baseA : baseB
  const bottom = baseA.y <= baseB.y ? baseB : baseA
  return [
    { x: top.x1, y: top.y },
    { x: top.x2, y: top.y },
    { x: bottom.x2, y: bottom.y },
    { x: bottom.x1, y: bottom.y }
  ]
}

function normalizeBase(start, end) {
  return {
    y: start.y,
    x1: Math.min(start.x, end.x),
    x2: Math.max(start.x, end.x)
  }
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
  if (shape === RIGHT_ANGLE) {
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
  if (element.shape === 'arc') {
    element.sagittaRatio = event.shiftKey ? SHIFT_ARC_SAGITTA_FACTOR : ARC_SAGITTA_FACTOR
  }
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
  if (tool.value === TRAPEZOID_FREE) {
    if (pendingBase.value) {
      activeElement.value = {
        kind: 'shape',
        shape: TRAPEZOID_FREE,
        color: color.value,
        width: width.value,
        start: { ...point },
        end: { ...point },
        points: freeTrapezoidPoints(pendingBase.value, { y: point.y, x1: point.x, x2: point.x })
      }
    } else {
      activeElement.value = {
        kind: 'trapezoid-base',
        color: color.value,
        width: width.value,
        start: { ...point },
        end: { ...point }
      }
    }
  } else if (SHAPE_TOOLS.includes(tool.value)) {
    activeElement.value = {
      kind: 'shape',
      shape: tool.value,
      color: color.value,
      width: width.value,
      start: { ...point },
      end: { ...point }
    }
    if (tool.value === 'arc') {
      activeElement.value.sagittaRatio = event.shiftKey ? SHIFT_ARC_SAGITTA_FACTOR : ARC_SAGITTA_FACTOR
    }
    if (RIGHT_ANGLE_MARKER_SHAPES.includes(tool.value)) {
      activeElement.value.angleSize = RIGHT_ANGLE_MARKER_SIZE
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
  if (activeElement.value.kind === 'trapezoid-base') {
    activeElement.value.end = pointFromEvent(event)
    redraw()
    return
  }
  if (activeElement.value.kind === 'shape') {
    updateShapeEnd(event)
    if (activeElement.value.shape === TRAPEZOID_FREE && pendingBase.value) {
      const second = normalizeBase(activeElement.value.start, activeElement.value.end)
      activeElement.value.points = freeTrapezoidPoints(pendingBase.value, second)
    }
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
  if (element && element.kind === 'trapezoid-base') {
    if (event.type === 'pointerup') {
      const base = normalizeBase(element.start, element.end)
      if (base.x2 - base.x1 >= MIN_SHAPE_SIZE) {
        pendingBase.value = base
      }
    }
    redraw()
    return
  }
  if (element && element.kind === 'shape' && element.shape === TRAPEZOID_FREE && pendingBase.value) {
    if (event.type === 'pointerup') {
      const second = normalizeBase(element.start, element.end)
      if (
        second.x2 - second.x1 >= MIN_SHAPE_SIZE &&
        Math.abs(second.y - pendingBase.value.y) >= MIN_SHAPE_SIZE
      ) {
        element.points = freeTrapezoidPoints(pendingBase.value, second)
        pendingBase.value = null
        commit([...elements.value, element])
        return
      }
    }
    redraw()
    return
  }
  if (element && element.kind === 'shape') {
    if (distance(element.start, element.end) >= MIN_SHAPE_SIZE) {
      commit([...elements.value, element])
      return
    }
    redraw()
    return
  }
  if (element && element.kind === 'stroke' && element.points.length > 0) {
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

  if (POLYGON_SHAPES.includes(element.shape)) {
    const points = shapePolygonPoints(element)
    const list = points.map((point) => `${formatNumber(point.x)},${formatNumber(point.y)}`).join(' ')
    if (RIGHT_ANGLE_MARKER_SHAPES.includes(element.shape)) {
      const marker = shapeRightAnglePoints(element)
      const markerList = marker.map((point) => `${formatNumber(point.x)},${formatNumber(point.y)}`).join(' ')
      return `<polygon points="${list}" ${stroke} stroke-linejoin="round"/><polyline points="${markerList}" ${stroke} stroke-linecap="round" stroke-linejoin="round"/>`
    }
    return `<polygon points="${list}" ${stroke} stroke-linejoin="round"/>`
  }

  if (element.shape === 'arc') {
    const arc = arcGeometry(element.start, element.end, element.sagittaRatio ?? ARC_SAGITTA_FACTOR)
    if (!arc) {
      return ''
    }
    const largeArcFlag = arc.largeArc
    const d = `M ${formatNumber(element.start.x)} ${formatNumber(element.start.y)} A ${formatNumber(arc.radius)} ${formatNumber(arc.radius)} 0 ${largeArcFlag} ${arc.sweep} ${formatNumber(element.end.x)} ${formatNumber(element.end.y)}`
    return `<path d="${d}" ${stroke} stroke-linecap="round"/>`
  }

  if (element.shape === RIGHT_ANGLE) {
    const points = rightAngleGeometry(element.start, element.end)
    if (!points) {
      return ''
    }
    const list = points.map((point) => `${formatNumber(point.x)},${formatNumber(point.y)}`).join(' ')
    return `<polyline points="${list}" ${stroke} stroke-linecap="round" stroke-linejoin="round"/>`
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
    const payload = { url: result.url, caption: result.caption || caption.value }
    closeDialog()
    emit('insert', payload)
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
      @cancel="onDialogCancel"
      @click="onBackdropClick"
      @keydown="onKeyDown"
    >
      <article>
        <header>
          <strong id="drawing-dialog-title">Рисунок от руки</strong>
          <div class="drawing-dialog__header-actions">
            <button
              type="button"
              class="admin-help-close drawing-dialog__help-toggle"
              popovertarget="drawing-dialog-help"
              aria-label="Справка по рисованию"
              title="Справка по рисованию"
            >
              ?
            </button>
            <button type="button" class="admin-help-close" aria-label="Закрыть" @click="closeDialog">×</button>
          </div>
        </header>

        <div id="drawing-dialog-help" popover class="drawing-dialog__help">
          <p>
            Нарисуйте схему пером или мышью. Фигуры и обозначения рисуются перетаскиванием: при удержании Shift
            линия ограничивается углом 45°, прямоугольник становится квадратом, эллипс — кругом, дуга —
            полуокружностью, а прямой угол выравнивается по шагу 45°. Произвольная трапеция строится двумя
            перетаскиваниями оснований; Esc отменяет её незавершённое первое основание. Ластик стирает белым
            цветом, история хранит до 50 шагов, Ctrl+Z (Ctrl+я в русской раскладке) отменяет последний шаг.
          </p>
        </div>

        <div class="drawing-dialog__tools">
          <div class="drawing-dialog__group" role="group" aria-label="Инструмент и история">
            <button
              type="button"
              class="secondary drawing-dialog__tool drawing-dialog__icon"
              aria-label="Перо"
              title="Перо"
              :aria-pressed="tool === 'pen'"
              :disabled="saving"
              @click="selectTool('pen')"
            >
              <ToolIcon name="pen" />
            </button>
            <button
              type="button"
              class="secondary drawing-dialog__tool drawing-dialog__icon"
              aria-label="Ластик"
              title="Ластик"
              :aria-pressed="tool === 'eraser'"
              :disabled="saving"
              @click="selectTool('eraser')"
            >
              <ToolIcon name="eraser" />
            </button>
            <button
              type="button"
              class="secondary drawing-dialog__icon"
              aria-label="Отмена"
              title="Отмена"
              :disabled="!canUndo || saving"
              @click="undo"
            >
              <ToolIcon name="undo" />
            </button>
            <button
              type="button"
              class="secondary drawing-dialog__icon"
              aria-label="Повтор"
              title="Повтор"
              :disabled="!canRedo || saving"
              @click="redo"
            >
              <ToolIcon name="redo" />
            </button>
            <button
              type="button"
              class="secondary drawing-dialog__icon"
              aria-label="Очистить"
              title="Очистить"
              :disabled="!hasElements || saving"
              @click="clear"
            >
              <ToolIcon name="clear" />
            </button>
          </div>

          <div class="drawing-dialog__group" role="group" aria-label="Фигуры и обозначения">
            <button
              v-for="item in figureTools"
              :key="item.value"
              type="button"
              class="secondary drawing-dialog__tool drawing-dialog__icon"
              :aria-label="item.label"
              :title="item.label"
              :aria-pressed="tool === item.value"
              :disabled="saving"
              @click="selectTool(item.value)"
            >
              <ToolIcon :name="item.value" />
            </button>
            <button
              v-for="item in trapezoidTools"
              :key="item.value"
              type="button"
              class="secondary drawing-dialog__tool drawing-dialog__icon"
              :aria-label="toolLabels[item.value]"
              :title="toolLabels[item.value]"
              :aria-pressed="tool === item.value"
              :disabled="saving"
              @click="selectTool(item.value)"
            >
              <ToolIcon :name="item.value" />
            </button>
            <button
              type="button"
              class="secondary drawing-dialog__tool drawing-dialog__icon"
              :aria-label="toolLabels[RIGHT_ANGLE]"
              :title="toolLabels[RIGHT_ANGLE]"
              :aria-pressed="tool === RIGHT_ANGLE"
              :disabled="saving"
              @click="selectTool(RIGHT_ANGLE)"
            >
              <ToolIcon :name="RIGHT_ANGLE" />
            </button>
          </div>

          <div class="drawing-dialog__group" role="group" aria-label="Толщина и цвет">
            <button
              v-for="item in widths"
              :key="item.value"
              type="button"
              class="secondary drawing-dialog__width drawing-dialog__icon"
              :aria-label="item.label"
              :title="item.label"
              :aria-pressed="width === item.value"
              :disabled="saving"
              @click="selectWidth(item.value)"
            >
              <ToolIcon :name="`width-${item.value}`" />
            </button>
            <button
              v-for="item in colors"
              :key="item.value"
              type="button"
              class="drawing-dialog__color"
              :class="{ 'is-selected': color === item.value }"
              :aria-label="item.label"
              :title="item.label"
              :aria-pressed="color === item.value"
              :disabled="saving"
              @click="selectColor(item.value)"
            >
              <span class="drawing-dialog__color-dot" :style="{ '--drawing-color': item.value }"></span>
            </button>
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
