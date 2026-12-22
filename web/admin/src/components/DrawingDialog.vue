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
const DEFAULT_CAPTION = ''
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
// Размер метки — доля высоты холста, поэтому относительный размер одинаков на всех размерах.
const TEXT_FONT_SIZE_FACTOR = 0.06
// Гарнитура задаётся явно и на холсте, и в SVG: иначе сохранённый рисунок отрисуется шрифтом зрителя.
const TEXT_FONT_FAMILY = 'sans-serif'
// Кегль индекса и его смещение от базовой линии считаются долями базового кегля метки.
const LABEL_INDEX_SCALE = 0.7
const LABEL_SUB_SHIFT = 0.28
const LABEL_SUP_SHIFT = 0.4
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
  { value: 'cuboid', label: 'Параллелепипед' }
]
const trapezoidTools = [
  { value: 'trapezoid-isosceles', label: 'Равнобедренная' },
  { value: 'trapezoid-right-left', label: 'Прямоугольная слева' },
  { value: 'trapezoid-right-right', label: 'Прямоугольная справа' },
  { value: TRAPEZOID_FREE, label: 'Произвольная' }
]
// Дуга, прямой угол и текст выносятся во вторую строку панели — под строку фигур.
const secondRowTools = ['arc', RIGHT_ANGLE, 'text']
const toolLabels = {
  pen: 'Перо',
  eraser: 'Ластик',
  text: 'Текст',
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
// Открытое поле ввода метки: якорь, цвет и размер фиксируются в момент клика.
const textField = ref(null)
const textFieldElement = ref(null)

const history = ref([[]])
const historyIndex = ref(0)

const canUndo = computed(() => historyIndex.value > 0)
const canRedo = computed(() => historyIndex.value < history.value.length - 1)
const hasElements = computed(() => elements.value.length > 0)
const hasDrawable = computed(() =>
  elements.value.some(
    (element) => element.kind === 'shape' || element.kind === 'text' || element.tool === 'pen'
  )
)
const canInsert = computed(() => hasDrawable.value && !saving.value)

// Поле ввода позиционируется в процентах от холста: при смене размера, повороте
// экрана и виртуальной клавиатуре оно остаётся у точки привязки.
const textFieldStyle = computed(() => {
  const field = textField.value
  if (!field) {
    return {}
  }
  const size = canvasSize.value
  const left = (field.start.x / size.width) * 100
  const top = (field.start.y / size.height) * 100
  return {
    // У правого края поле сдвигается внутрь, чтобы не появлялась горизонтальная прокрутка.
    left: `min(${left}%, calc(100% - var(--drawing-text-width)))`,
    top: `${top}%`
  }
})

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
  textField.value = null
  canvasSize.value = { ...DEFAULT_SIZE }
}

function openDialog() {
  resetState()
  // Горячие клавиши слушаем на документе: после закрытия поля метки фокус уходит
  // на body, и события клавиатуры до диалога уже не всплывают.
  document.addEventListener('keydown', onKeyDown)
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
  textField.value = null
  activePointerId.value = null
  activeElement.value = null
  document.removeEventListener('keydown', onKeyDown)
  emit('update:open', false)
}

function onDialogCancel(event) {
  if (!pendingBase.value && !textField.value) {
    return
  }
  // Открытое поле ввода перехватывает Esc: рисунок и диалог остаются на месте.
  event.preventDefault()
  cancelTextField()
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
    if (element.kind === 'text') {
      return {
        ...element,
        start: { x: element.start.x * scaleX, y: element.start.y * scaleY },
        fontSize: element.fontSize * scale
      }
    }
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
  if (element.kind === 'text') {
    drawText(context, element)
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

// Метка разбирается на фрагменты: `_` даёт нижний индекс, `^` — верхний.
// Индексом становится группа в фигурных скобках или один следующий символ; пустая
// группа и маркер без символа остаются обычным текстом, чтобы не терять набранное.
function labelRuns(text) {
  const runs = []
  let base = ''
  const flushBase = () => {
    if (base !== '') {
      runs.push({ text: base, shift: '' })
      base = ''
    }
  }

  let index = 0
  while (index < text.length) {
    const char = text[index]
    const next = text[index + 1]
    const shift = char === '_' ? 'sub' : char === '^' ? 'sup' : ''
    if (shift === '' || next === undefined) {
      base += char
      index += 1
      continue
    }

    let value = next
    let length = 2
    if (next === '{') {
      const end = text.indexOf('}', index + 2)
      value = end < 0 ? '' : text.slice(index + 2, end)
      length = end < 0 ? 2 : end - index + 1
    }
    if (value === '') {
      base += char
      index += 1
      continue
    }

    flushBase()
    runs.push({ text: value, shift })
    index += length
  }
  flushBase()

  return runs.length > 0 ? runs : [{ text, shift: '' }]
}

function labelRunFontSize(run, fontSize) {
  return run.shift === '' ? fontSize : fontSize * LABEL_INDEX_SCALE
}

function labelRunOffsetY(run, fontSize) {
  if (run.shift === 'sub') {
    return fontSize * LABEL_SUB_SHIFT
  }
  if (run.shift === 'sup') {
    return -fontSize * LABEL_SUP_SHIFT
  }
  return 0
}

// Ширина фрагмента меряется тем же контекстом, что рисует предпросмотр, поэтому
// позиции фрагментов в SVG совпадают с холстом.
function measureLabelRun(text, fontSize) {
  const context = canvas.value?.getContext('2d')
  if (!context) {
    return text.length * fontSize * 0.55
  }
  context.font = `${fontSize}px ${TEXT_FONT_FAMILY}`
  return context.measureText(text).width
}

function drawText(context, element) {
  context.fillStyle = element.color
  // Якорь метки — левый край базовой линии в точке клика; те же координаты уходят в SVG.
  context.textAlign = 'left'
  context.textBaseline = 'alphabetic'
  let x = element.start.x
  for (const run of labelRuns(element.text)) {
    const fontSize = labelRunFontSize(run, element.fontSize)
    context.font = `${fontSize}px ${TEXT_FONT_FAMILY}`
    context.fillText(run.text, x, element.start.y + labelRunOffsetY(run, element.fontSize))
    x += context.measureText(run.text).width
  }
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

function currentTextFontSize() {
  return canvasSize.value.height * TEXT_FONT_SIZE_FACTOR
}

// Поле открывается в точке клика. Набранное в предыдущем поле фиксируется,
// поэтому метки можно ставить подряд, не переключая инструмент.
function startTextField(event) {
  event.preventDefault()
  commitTextField()
  const point = pointFromEvent(event)
  textField.value = {
    start: { x: point.x, y: point.y },
    color: color.value,
    fontSize: currentTextFontSize(),
    value: '',
    // Blur до автофокуса относится к смене фокуса при клике и не должен закрывать поле.
    focused: false
  }
  nextTick(() => {
    textFieldElement.value?.focus()
  })
  redraw()
}

function commitTextField() {
  const field = textField.value
  if (!field) {
    return
  }
  textField.value = null
  const text = field.value.trim()
  if (text === '') {
    redraw()
    return
  }
  commit([
    ...elements.value,
    {
      kind: 'text',
      text,
      color: field.color,
      fontSize: field.fontSize,
      start: { ...field.start }
    }
  ])
}

function cancelTextField() {
  if (!textField.value) {
    return
  }
  textField.value = null
  redraw()
  // Фокус возвращается на холст, чтобы горячие клавиши продолжали работать.
  canvas.value?.focus()
}

// Подтверждение по Enter: в отличие от потери фокуса, набранное ставится с возвратом
// фокуса на холст, иначе после закрытия поля клавиатура перестаёт управлять рисунком.
function submitTextField() {
  commitTextField()
  canvas.value?.focus()
}

function onTextFieldFocus(field) {
  if (textField.value === field) {
    field.focused = true
  }
}

function onTextFieldBlur(field) {
  // Blur от смены фокуса при клике по холсту уже обработан обработчиком указателя:
  // либо поле заменено новым, либо новое поле ещё не получило фокус.
  if (textField.value !== field || !field.focused) {
    return
  }
  commitTextField()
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

  if (tool.value === 'text') {
    startTextField(event)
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

// SVG разбирается сервером в строгом режиме, поэтому недопустимые в XML символы
// экранируются уже при сборке рисунка.
function escapeText(value) {
  return value.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

function textSVG(element) {
  // Индекс выгружается отдельным <text>: tspan, dy и baseline-shift серверный
  // allowlist не разрешает, а явные x, y и font-size сохраняются.
  let x = element.start.x
  let markup = ''
  for (const run of labelRuns(element.text)) {
    const fontSize = labelRunFontSize(run, element.fontSize)
    const y = element.start.y + labelRunOffsetY(run, element.fontSize)
    markup += `<text x="${formatNumber(x)}" y="${formatNumber(y)}" font-family="${TEXT_FONT_FAMILY}" font-size="${formatNumber(fontSize)}" fill="${element.color}">${escapeText(run.text)}</text>`
    x += measureLabelRun(run.text, fontSize)
  }

  return markup
}

function elementSVG(element) {
  if (element.kind === 'shape') {
    return shapeSVG(element)
  }
  if (element.kind === 'text') {
    return textSVG(element)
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
  document.removeEventListener('keydown', onKeyDown)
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

        <div id="drawing-dialog-help" popover class="drawing-dialog__help" aria-label="Справка по рисованию">
          <section class="drawing-dialog__help-section">
            <h3>Перо и ластик</h3>
            <ul>
              <li><strong>Перо</strong> — свободные штрихи мышью, пальцем или пером.</li>
              <li><strong>Ластик</strong> — стирает белым цветом с утроенной толщиной.</li>
              <li>На планшете после первого касания пером касания ладонью игнорируются.</li>
            </ul>
          </section>

          <section class="drawing-dialog__help-section">
            <h3>Фигуры и трапеции</h3>
            <p>Тяните указатель от начальной точки до конечной; короткое нажатие фигуру не создаёт.</p>
            <ul>
              <li><strong>Линия</strong> — от начала до конца перетаскивания.</li>
              <li><strong>Прямоугольник</strong> и <strong>Круг/Эллипс</strong> — по ограничивающей рамке.</li>
              <li><strong>Параллелограмм</strong> — верхнее основание сдвинуто вправо; <strong>Ромб</strong> вписан в рамку.</li>
              <li><strong>Треугольники</strong> — остроугольный, прямоугольный (с маркером прямого угла слева или справа), тупоугольный (сверху или при основании).</li>
              <li><strong>Параллелепипед</strong> — по передней грани с наклоном задней.</li>
              <li><strong>Трапеции</strong> — равнобедренная и прямоугольная слева или справа (с маркером прямого угла).</li>
              <li><strong>Произвольная трапеция</strong> — два перетаскивания оснований; первое ждёт второго.</li>
            </ul>
          </section>

          <section class="drawing-dialog__help-section">
            <h3>Дуга, прямой угол и текст</h3>
            <ul>
              <li><strong>Дуга</strong> — по хорде со стрелкой изгиба; сторона изгиба зависит от направления.</li>
              <li><strong>Прямой угол</strong> — от вершины внутрь угла; маркер — квадратная скобка.</li>
              <li><strong>Текст</strong> — клик открывает поле ввода, <kbd>Enter</kbd> или клик мимо поля ставит метку, <kbd>Esc</kbd> отменяет ввод, пустая строка метку не добавляет.</li>
              <li>Индексы: <code>A_1</code> — нижний, <code>x^2</code> — верхний, <code>B_{12}</code> — группой; <code>A_{}</code> индексом не становится.</li>
            </ul>
          </section>

          <section class="drawing-dialog__help-section">
            <h3>Клавиши и общие правила</h3>
            <ul>
              <li><kbd>Shift</kbd> — линия и прямой угол по шагу 45°, прямоугольник — квадрат, эллипс — круг, дуга — полуокружность.</li>
              <li><kbd>Esc</kbd> — отменяет незавершённое основание трапеции или поле ввода метки, диалог не закрывает.</li>
              <li><kbd>Ctrl</kbd>+<kbd>Z</kbd> (<kbd>Ctrl</kbd>+<kbd>я</kbd>) — отмена; повтор и очистка тоже отменяются, история — до 50 шагов.</li>
              <li>Холст 654×458, 640×400, 480×320 или 320×200; при смене размера всё пересчитывается.</li>
              <li>Цвет и толщина инструмент не переключают; ручек редактирования нет — исправление отменой шага.</li>
            </ul>
          </section>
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

          <div class="drawing-dialog__group" role="group" aria-label="Фигуры и трапеции">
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
          </div>

          <div class="drawing-dialog__group" role="group" aria-label="Дуга, прямой угол и текст">
            <button
              v-for="name in secondRowTools"
              :key="name"
              type="button"
              class="secondary drawing-dialog__tool drawing-dialog__icon"
              :aria-label="toolLabels[name]"
              :title="toolLabels[name]"
              :aria-pressed="tool === name"
              :disabled="saving"
              @click="selectTool(name)"
            >
              <ToolIcon :name="name" />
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

        <div
          class="drawing-dialog__canvas-wrap"
          :style="{
            '--drawing-aspect': `${canvasSize.width} / ${canvasSize.height}`,
            '--drawing-max-width': `calc(58vh * ${canvasSize.width} / ${canvasSize.height})`
          }"
        >
          <canvas
            ref="canvas"
            class="drawing-dialog__canvas"
            tabindex="0"
            aria-label="Холст для рисования"
            :aria-busy="saving"
            @pointerdown="onPointerDown"
            @pointermove="onPointerMove"
            @pointerup="finishElement"
            @pointercancel="onPointerCancel"
            @lostpointercapture="finishElement"
          ></canvas>
          <form
            v-if="textField"
            class="drawing-dialog__text"
            :style="textFieldStyle"
            @submit.prevent="submitTextField"
          >
            <input
              ref="textFieldElement"
              v-model="textField.value"
              type="text"
              class="drawing-dialog__text-field"
              aria-label="Текст метки"
              autocomplete="off"
              :disabled="saving"
              @focus="onTextFieldFocus(textField)"
              @blur="onTextFieldBlur(textField)"
              @keydown.esc.prevent.stop="cancelTextField"
            />
          </form>
        </div>

        <label class="drawing-dialog__caption">
          Подпись
          <input v-model="caption" type="text" :disabled="saving" />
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
