<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { api, jsonBody } from '../api'
import ToolIcon from './ToolIcon.vue'
import {
  DEFAULT_CANVAS,
  IDENTITY_TRANSFORM,
  cloneItem,
  newId,
  normalizeScene,
  serializeScene
} from '../drawingScene'

import { importSvgToScene } from '../drawingImport'

const sizes = [
  { width: 654, height: 458 },
  { width: 640, height: 400 },
  { width: 480, height: 320 },
  { width: 320, height: 200 }
]
const MIN_POINT_DISTANCE = 0.8
const MIN_SHAPE_SIZE = 2
const MAX_HISTORY_STEPS = 50
const ERASER_WIDTH_FACTOR = 3
const DEFAULT_CAPTION = ''
const DEFAULT_KIND = 'geometry'
const SELECT_TOOL = 'select'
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
const PI_SHAPE = 'pi'
// Размер знака π — доли высоты холста, чтобы на всех размерах он выглядел одинаково.
const PI_HEIGHT_FACTOR = 0.12
const PI_WIDTH_FACTOR = 0.1
// Шаг смещения повторных копий π — доля размера знака.
const PI_OFFSET_FACTOR = 0.25
// Толщина штрихов π задаётся выбранной толщиной линии: базовая доля высоты
// плюс вклад толщины, с ограничением, чтобы ножки не сливались.
const PI_WEIGHT_BASE = 0.04
const PI_WEIGHT_STEP = 0.02
const PI_WEIGHT_MAX_HEIGHT = 0.24
const PI_WEIGHT_MAX_WIDTH = 0.2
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
  select: 'Выделить объект',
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
  [RIGHT_ANGLE]: 'Прямой угол',
  [PI_SHAPE]: 'Знак π'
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
  open: { type: Boolean, default: false },
  drawing: { type: Object, default: null }
})
const emit = defineEmits(['update:open', 'insert', 'update'])

const dialogTitleId = useId()
const helpId = useId()
const dialog = ref(null)
const canvas = ref(null)
const elements = ref([])
const selectedId = ref(null)
const selectionBox = ref(null)
const activeElement = ref(null)
const pendingBase = ref(null)
const activePointerId = ref(null)
const canvasSize = ref({ ...DEFAULT_CANVAS })
const tool = ref('pen')
const color = ref(colors[0].value)
const width = ref(DEFAULT_WIDTH)
const caption = ref(DEFAULT_CAPTION)
const originalKind = ref(DEFAULT_KIND)
const penSeen = ref(false)
const error = ref('')
const saving = ref(false)
const loading = ref(false)
const loadError = ref('')
const initialKey = ref('')
const textField = ref(null)
const textFieldElement = ref(null)

const history = ref([[]])
const historyIndex = ref(0)
const piInsertIndex = ref(0)
const clipboardItem = ref(null)
const pasteCount = ref(0)

let gesture = null

const isEditing = computed(() => Boolean(props.drawing?.id || props.drawing?.url))
const canUndo = computed(() => historyIndex.value > 0)
const canRedo = computed(() => historyIndex.value < history.value.length - 1)
const hasElements = computed(() => elements.value.length > 0)
const selectedItem = computed(() => elements.value.find((item) => item.id === selectedId.value) || null)
const hasDrawable = computed(() =>
  elements.value.some(
    (item) =>
      item.type === 'shape' ||
      item.type === 'text' ||
      item.type === 'vector' ||
      (item.type === 'stroke' && item.tool === 'pen')
  )
)
const currentSignature = computed(() => JSON.stringify({
  canvas: canvasSize.value,
  items: elements.value,
  caption: caption.value
}))
const isDirty = computed(() => currentSignature.value !== initialKey.value)
const canSave = computed(() => {
  if (saving.value || loading.value || loadError.value) {
    return false
  }
  return isEditing.value ? isDirty.value : hasDrawable.value
})
const handleRadius = computed(() => Math.max(2.5, Math.max(canvasSize.value.width, canvasSize.value.height) * 0.007))
const selectionHandles = computed(() => {
  const box = selectionBox.value
  if (!box) {
    return []
  }
  return [
    { name: 'nw', x: box.x, y: box.y },
    { name: 'ne', x: box.x + box.width, y: box.y },
    { name: 'sw', x: box.x, y: box.y + box.height },
    { name: 'se', x: box.x + box.width, y: box.y + box.height }
  ]
})
const dialogTitle = computed(() => (isEditing.value ? 'Редактирование рисунка' : 'Рисунок от руки'))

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

function resetState() {
  elements.value = []
  selectedId.value = null
  selectionBox.value = null
  activeElement.value = null
  pendingBase.value = null
  activePointerId.value = null
  gesture = null
  history.value = [[]]
  historyIndex.value = 0
  piInsertIndex.value = 0
  clipboardItem.value = null
  pasteCount.value = 0
  tool.value = SELECT_TOOL
  color.value = colors[0].value
  width.value = DEFAULT_WIDTH
  caption.value = DEFAULT_CAPTION
  originalKind.value = DEFAULT_KIND
  penSeen.value = false
  error.value = ''
  saving.value = false
  loading.value = false
  loadError.value = ''
  initialKey.value = ''
  textField.value = null
  canvasSize.value = { ...DEFAULT_CANVAS }
}

function openDialog() {
  resetState()
  if (!isEditing.value) {
    tool.value = 'pen'
  }
  // Горячие клавиши слушаем на документе: после закрытия поля метки фокус уходит
  // на body, и события клавиатуры до диалога уже не всплывают.
  document.addEventListener('keydown', onKeyDown)
  if (isEditing.value) {
    loading.value = true
  }
  nextTick(() => {
    if (dialog.value && !dialog.value.open) {
      dialog.value.showModal()
    }
    if (isEditing.value) {
      loadEditingDrawing()
      return
    }
    initialKey.value = currentSignature.value
    refreshSelectionBox()
  })
}

async function loadSvgScene(url) {
  let response
  try {
    response = await fetch(url, { credentials: 'same-origin' })
  } catch {
    throw new Error('Не удалось загрузить SVG рисунка')
  }
  if (!response.ok) {
    throw new Error('Не удалось загрузить SVG рисунка')
  }
  const source = await response.text()
  return normalizeScene(importSvgToScene(source))
}

async function loadEditingDrawing(options = {}) {
  const drawing = props.drawing
  if (!drawing) {
    return
  }
  loading.value = true
  loadError.value = ''
  error.value = ''
  selectedId.value = null
  selectionBox.value = null
  try {
    let url = drawing.url
    if (!options.forceImport) {
      const detail = await api(`/admin/tools/drawings/${drawing.id}`)
      originalKind.value = detail.kind || drawing.kind || DEFAULT_KIND
      caption.value = detail.caption ?? drawing.caption ?? ''
      url = detail.url || url
      if (detail.scene) {
        const scene = normalizeScene(detail.scene)
        applyLoadedScene(scene)
        return
      }
    } else {
      if (!originalKind.value) {
        const detail = await api(`/admin/tools/drawings/${drawing.id}`)
        originalKind.value = detail.kind || DEFAULT_KIND
        caption.value = detail.caption ?? drawing.caption ?? ''
        url = detail.url || url
      }
    }
    const scene = await loadSvgScene(url)
    applyLoadedScene(scene)
  } catch (err) {
    loadError.value = err.message || 'Не удалось открыть рисунок для редактирования'
  } finally {
    loading.value = false
  }
}

function applyLoadedScene(scene) {
  canvasSize.value = { width: scene.canvas.width, height: scene.canvas.height }
  elements.value = scene.items
  history.value = [scene.items]
  historyIndex.value = 0
  selectedId.value = null
  selectionBox.value = null
  initialKey.value = currentSignature.value
  nextTick(() => refreshSelectionBox())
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
  gesture = null
  selectedId.value = null
  selectionBox.value = null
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

function refreshSelectionBox() {
  const item = selectedItem.value
  const svg = canvas.value
  if (!item || !svg) {
    selectionBox.value = null
    return
  }
  const node = Array.from(svg.querySelectorAll('[data-item-id]')).find(
    (element) => element.getAttribute('data-item-id') === item.id
  )
  if (!node || typeof node.getBBox !== 'function') {
    selectionBox.value = null
    return
  }
  let box
  try {
    box = node.getBBox()
  } catch {
    selectionBox.value = null
    return
  }
  let minX = box.x
  let minY = box.y
  let maxX = box.x + box.width
  let maxY = box.y + box.height
  if (item.type === 'vector') {
    const transform = item.transform || IDENTITY_TRANSFORM
    const corners = [
      { x: box.x, y: box.y },
      { x: box.x + box.width, y: box.y },
      { x: box.x + box.width, y: box.y + box.height },
      { x: box.x, y: box.y + box.height }
    ].map((point) => applyMatrix(transform, point))
    minX = Math.min(...corners.map((point) => point.x))
    maxX = Math.max(...corners.map((point) => point.x))
    minY = Math.min(...corners.map((point) => point.y))
    maxY = Math.max(...corners.map((point) => point.y))
  }
  let boxWidth = maxX - minX
  let boxHeight = maxY - minY
  if (boxWidth < 2) {
    minX -= (2 - boxWidth) / 2
    boxWidth = 2
  }
  if (boxHeight < 2) {
    minY -= (2 - boxHeight) / 2
    boxHeight = 2
  }
  selectionBox.value = { x: minX, y: minY, width: boxWidth, height: boxHeight }
}

function updateSelectionBoxSoon() {
  nextTick(() => refreshSelectionBox())
}

function commit(nextElements) {
  elements.value = nextElements
  if (selectedId.value && !nextElements.some((item) => item.id === selectedId.value)) {
    selectedId.value = null
  }
  const next = history.value.slice(0, historyIndex.value + 1)
  next.push(nextElements)
  while (next.length > MAX_HISTORY_STEPS + 1) {
    next.shift()
  }
  history.value = next
  historyIndex.value = next.length - 1
  updateSelectionBoxSoon()
}

function setTransientElements(nextElements) {
  elements.value = nextElements
  updateSelectionBoxSoon()
}

function undo() {
  if (!canUndo.value) {
    return
  }
  resetPendingTrapezoid()
  textField.value = null
  historyIndex.value -= 1
  elements.value = history.value[historyIndex.value]
  if (selectedId.value && !elements.value.some((item) => item.id === selectedId.value)) {
    selectedId.value = null
  }
  updateSelectionBoxSoon()
}

function redo() {
  if (!canRedo.value) {
    return
  }
  resetPendingTrapezoid()
  textField.value = null
  historyIndex.value += 1
  elements.value = history.value[historyIndex.value]
  if (selectedId.value && !elements.value.some((item) => item.id === selectedId.value)) {
    selectedId.value = null
  }
  updateSelectionBoxSoon()
}

function onKeyDown(event) {
  if (!(event.ctrlKey || event.metaKey) || event.altKey) {
    return
  }
  const key = event.key.toLowerCase()
  // code не зависит от раскладки; key нужен для окружений, где code пустой.
  const undoKey = event.code === 'KeyZ' || key === 'z' || key === 'я'
  const redoKey = event.code === 'KeyY' || key === 'y' || key === 'н'
  const copyKey = event.code === 'KeyC' || key === 'c' || key === 'с'
  const pasteKey = event.code === 'KeyV' || key === 'v' || key === 'м'
  if (!undoKey && !redoKey && !copyKey && !pasteKey) {
    return
  }
  const target = event.target
  if (target instanceof Element && target.closest('input, textarea, select, [contenteditable="true"]')) {
    return
  }
  if (saving.value || loading.value || activeElement.value) {
    return
  }
  if (copyKey && !event.shiftKey) {
    if (!selectedItem.value) {
      return
    }
    event.preventDefault()
    copySelected()
    return
  }
  if (pasteKey && !event.shiftKey) {
    if (!clipboardItem.value) {
      return
    }
    event.preventDefault()
    pasteClipboard()
    return
  }
  if (!undoKey && !redoKey) {
    return
  }
  if (undoKey && !event.shiftKey) {
    if (!canUndo.value) {
      return
    }
    event.preventDefault()
    undo()
    return
  }
  if (!canRedo.value) {
    return
  }
  event.preventDefault()
  redo()
}

function copySelected() {
  const item = selectedItem.value
  if (!item || saving.value || loading.value) {
    return
  }
  clipboardItem.value = cloneItem(item)
  pasteCount.value = 0
}

// Вставка создаёт новый объект внутри диалога: копия получает новый
// идентификатор, сдвигается по диагонали и сразу становится выделенной.
function pasteClipboard() {
  if (!clipboardItem.value || saving.value || loading.value) {
    return
  }
  resetPendingTrapezoid()
  if (textField.value) {
    commitTextField()
  }
  const size = canvasSize.value
  const step = Math.max(2, Math.min(size.width, size.height) * 0.03)
  pasteCount.value += 1
  const offset = step * pasteCount.value
  const copy = {
    ...shiftItem(cloneItem(clipboardItem.value), offset, offset),
    id: newId()
  }
  selectedId.value = copy.id
  commit([...elements.value, copy])
}

function clear() {
  resetPendingTrapezoid()
  textField.value = null
  if (!hasElements.value) {
    return
  }
  selectedId.value = null
  commit([])
}

function selectTool(value) {
  resetPendingTrapezoid()
  tool.value = value
}

// Кнопка π — действие, а не инструмент: вставляет нативный объект в центр
// холста и сразу выделяет его. Повторные нажатия сдвигают копию по диагонали.
function insertPi() {
  if (saving.value || loading.value) {
    return
  }
  resetPendingTrapezoid()
  if (textField.value) {
    commitTextField()
  }
  const size = canvasSize.value
  const signHeight = Math.max(MIN_SHAPE_SIZE, size.height * PI_HEIGHT_FACTOR)
  const signWidth = Math.max(MIN_SHAPE_SIZE, size.height * PI_WIDTH_FACTOR)
  const offset = piInsertIndex.value * Math.min(signWidth, signHeight) * PI_OFFSET_FACTOR
  piInsertIndex.value += 1
  const baseLeft = (size.width - signWidth) / 2
  const baseTop = (size.height - signHeight) / 2
  const left = Math.min(Math.max(baseLeft + offset, 0), Math.max(0, size.width - signWidth))
  const top = Math.min(Math.max(baseTop + offset, 0), Math.max(0, size.height - signHeight))
  const item = {
    id: newId(),
    type: 'shape',
    shape: PI_SHAPE,
    start: { x: left, y: top },
    end: { x: left + signWidth, y: top + signHeight },
    color: color.value,
    width: width.value
  }
  selectedId.value = item.id
  commit([...elements.value, item])
}

function canChangeColor(item) {
  return item && (item.type === 'shape' || item.type === 'stroke' || item.type === 'text')
}

function canChangeWidth(item) {
  return item && (item.type === 'shape' || item.type === 'stroke')
}

function selectColor(value) {
  resetPendingTrapezoid()
  color.value = value
  const item = selectedItem.value
  if (saving.value || !canChangeColor(item)) {
    return
  }
  commit(elements.value.map((current) => {
    if (current.id !== item.id) {
      return current
    }
    return { ...cloneItem(current), color: value }
  }))
}

function selectWidth(value) {
  resetPendingTrapezoid()
  width.value = value
  const item = selectedItem.value
  if (saving.value || !canChangeWidth(item)) {
    return
  }
  commit(elements.value.map((current) => {
    if (current.id !== item.id) {
      return current
    }
    return { ...cloneItem(current), width: value }
  }))
}

function scaleSelectedPoint(point, anchor, sx, sy) {
  return {
    x: anchor.x + (point.x - anchor.x) * sx,
    y: anchor.y + (point.y - anchor.y) * sy
  }
}

function scaleVectorTransform(transform, anchor, sx, sy) {
  const [a, b, c, d, e, f] = transform
  const tx = anchor.x * (1 - sx)
  const ty = anchor.y * (1 - sy)
  return [
    sx * a,
    sy * b,
    sx * c,
    sy * d,
    sx * e + tx,
    sy * f + ty
  ]
}

function scaleItem(item, anchor, sx, sy, options = {}) {
  const average = (Math.abs(sx) + Math.abs(sy)) / 2
  if (item.type === 'vector') {
    return {
      ...cloneItem(item),
      transform: scaleVectorTransform(item.transform, anchor, sx, sy)
    }
  }
  if (item.type === 'shape') {
    const next = {
      ...cloneItem(item),
      start: scaleSelectedPoint(item.start, anchor, sx, sy),
      end: scaleSelectedPoint(item.end, anchor, sx, sy)
    }
    if (item.points) {
      next.points = item.points.map((point) => scaleSelectedPoint(point, anchor, sx, sy))
    }
    if (options.scaleStroke) {
      next.width = item.width * average
    }
    if (item.angleSize !== undefined) {
      next.angleSize = item.angleSize * average
    }
    return next
  }
  if (item.type === 'stroke') {
    return {
      ...cloneItem(item),
      points: item.points.map((point) => scaleSelectedPoint(point, anchor, sx, sy)),
      width: options.scaleStroke ? item.width * average : item.width
    }
  }
  return {
    ...cloneItem(item),
    start: scaleSelectedPoint(item.start, anchor, sx, sy),
    fontSize: item.fontSize * average
  }
}

function shiftItem(item, dx, dy) {
  if (item.type === 'vector') {
    const transform = [...item.transform]
    transform[4] += dx
    transform[5] += dy
    return { ...cloneItem(item), transform }
  }
  const shiftPoint = (point) => ({ x: point.x + dx, y: point.y + dy })
  if (item.type === 'shape') {
    const next = {
      ...cloneItem(item),
      start: shiftPoint(item.start),
      end: shiftPoint(item.end)
    }
    if (item.points) {
      next.points = item.points.map(shiftPoint)
    }
    return next
  }
  if (item.type === 'stroke') {
    return { ...cloneItem(item), points: item.points.map(shiftPoint) }
  }
  return { ...cloneItem(item), start: shiftPoint(item.start) }
}

function selectSize(size) {
  const current = canvasSize.value
  if (current.width === size.width && current.height === size.height) {
    return
  }
  resetPendingTrapezoid()
  const scaleX = size.width / current.width
  const scaleY = size.height / current.height
  const anchor = { x: 0, y: 0 }
  const remap = (item) => scaleItem(item, anchor, scaleX, scaleY, { scaleStroke: true })
  canvasSize.value = { width: size.width, height: size.height }
  elements.value = elements.value.map(remap)
  history.value = history.value.map((snapshot) => snapshot.map(remap))
  updateSelectionBoxSoon()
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

let labelMeasureContext = null

function measureLabelRun(text, fontSize) {
  if (!labelMeasureContext && typeof document !== 'undefined') {
    labelMeasureContext = document.createElement('canvas').getContext('2d')
  }
  if (!labelMeasureContext) {
    return text.length * fontSize * 0.55
  }
  labelMeasureContext.font = `${fontSize}px ${TEXT_FONT_FAMILY}`
  return labelMeasureContext.measureText(text).width
}

function textRunsLayout(element) {
  const runs = []
  let x = element.start.x
  for (const run of labelRuns(element.text)) {
    const fontSize = labelRunFontSize(run, element.fontSize)
    runs.push({
      text: run.text,
      x,
      y: element.start.y + labelRunOffsetY(run, element.fontSize),
      fontSize
    })
    x += measureLabelRun(run.text, fontSize)
  }
  return runs
}

function formatNumber(value) {
  const rounded = Math.round(value * 10) / 10
  return Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1)
}

function formatPrecise(value) {
  if (!Number.isFinite(value)) {
    return '0'
  }
  const rounded = Math.round(value * 10000) / 10000
  return Object.is(rounded, -0) ? '0' : String(rounded)
}

function matrixString(transform) {
  return `matrix(${transform.map(formatPrecise).join(' ')})`
}

function applyMatrix(matrix, point) {
  return {
    x: matrix[0] * point.x + matrix[2] * point.y + matrix[4],
    y: matrix[1] * point.x + matrix[3] * point.y + matrix[5]
  }
}

function normalizedBox(start, end) {
  return {
    x: Math.min(start.x, end.x),
    y: Math.min(start.y, end.y),
    width: Math.abs(end.x - start.x),
    height: Math.abs(end.y - start.y)
  }
}

// Контур π строится по рамке и толщине выбранной линии: перекладина и две
// ножки с закруглёнными наружу окончаниями заливаются без обводки, поэтому
// начертание не зависит от шрифтов, а вес знака меняется кнопками толщины.
function piPathData(box, lineWidth) {
  const width = box.width
  const height = box.height
  if (width <= 0 || height <= 0) {
    return ''
  }
  const weight = Math.min(
    Math.max(height * (PI_WEIGHT_BASE + lineWidth * PI_WEIGHT_STEP), Math.min(width, height) * 0.02),
    height * PI_WEIGHT_MAX_HEIGHT,
    width * PI_WEIGHT_MAX_WIDTH
  )
  const x = box.x
  const y = box.y
  const bottom = y + height
  const f = formatPrecise

  const leftStemLeft = x + width * 0.28 - weight / 2
  const leftStemRight = leftStemLeft + weight
  const rightStemRight = x + width * 0.72 + weight / 2
  const rightStemLeft = rightStemRight - weight
  const leftFoot = Math.min(weight * 0.8, Math.max(0, leftStemLeft - x))
  const rightFoot = Math.min(weight * 0.8, Math.max(0, x + width - rightStemRight))

  const topBar = [
    `M ${f(x)} ${f(y)}`,
    `L ${f(x + width)} ${f(y)}`,
    `L ${f(x + width)} ${f(y + weight)}`,
    `L ${f(x)} ${f(y + weight)}`,
    'Z'
  ].join(' ')

  const leftLeg = [
    `M ${f(leftStemLeft)} ${f(y)}`,
    `L ${f(leftStemRight)} ${f(y)}`,
    `L ${f(leftStemRight)} ${f(bottom - weight)}`,
    `C ${f(leftStemRight)} ${f(bottom - weight * 0.3)}, ${f(leftStemRight - weight * 0.35)} ${f(bottom)}, ${f(leftStemRight - weight * 0.9)} ${f(bottom)}`,
    `L ${f(leftStemLeft - leftFoot)} ${f(bottom)}`,
    `C ${f(leftStemLeft - leftFoot + weight * 0.15)} ${f(bottom)}, ${f(leftStemLeft)} ${f(bottom - weight * 0.3)}, ${f(leftStemLeft)} ${f(bottom - weight * 1.2)}`,
    'Z'
  ].join(' ')

  const rightLeg = [
    `M ${f(rightStemLeft)} ${f(y)}`,
    `L ${f(rightStemRight)} ${f(y)}`,
    `L ${f(rightStemRight)} ${f(bottom - weight * 1.2)}`,
    `C ${f(rightStemRight)} ${f(bottom - weight * 0.3)}, ${f(rightStemRight + rightFoot - weight * 0.15)} ${f(bottom)}, ${f(rightStemRight + rightFoot)} ${f(bottom)}`,
    `L ${f(rightStemLeft + weight * 0.9)} ${f(bottom)}`,
    `C ${f(rightStemLeft + weight * 0.35)} ${f(bottom)}, ${f(rightStemLeft)} ${f(bottom - weight * 0.3)}, ${f(rightStemLeft)} ${f(bottom - weight)}`,
    'Z'
  ].join(' ')

  return `${topBar} ${leftLeg} ${rightLeg}`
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
    bulge,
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
  if (!element || element.type !== 'stroke') {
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
  if (!element || element.type !== 'shape') {
    return
  }
  element.end = constrainShapeEnd(element.shape, element.start, pointFromEvent(event), event.shiftKey)
  if (element.shape === 'arc') {
    element.sagittaRatio = event.shiftKey ? SHIFT_ARC_SAGITTA_FACTOR : ARC_SAGITTA_FACTOR
  }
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
    editingId: null,
    // Blur до автофокуса относится к смене фокуса при клике и не должен закрывать поле.
    focused: false
  }
  nextTick(() => {
    textFieldElement.value?.focus()
  })
}

function startTextFieldForEdit(item) {
  if (!item || item.type !== 'text' || saving.value) {
    return
  }
  selectedId.value = item.id
  textField.value = {
    start: { x: item.start.x, y: item.start.y },
    color: item.color,
    fontSize: item.fontSize,
    value: item.text,
    editingId: item.id,
    focused: false
  }
  nextTick(() => {
    textFieldElement.value?.focus()
    textFieldElement.value?.select?.()
  })
}

function commitTextField() {
  const field = textField.value
  if (!field) {
    return
  }
  textField.value = null
  const text = field.value.trim()
  if (field.editingId) {
    if (text === '') {
      selectedId.value = null
      commit(elements.value.filter((item) => item.id !== field.editingId))
      return
    }
    const target = elements.value.find((item) => item.id === field.editingId)
    if (!target || target.text === text) {
      updateSelectionBoxSoon()
      return
    }
    commit(elements.value.map((item) => {
      if (item.id !== field.editingId) {
        return item
      }
      return { ...cloneItem(item), text }
    }))
    return
  }
  if (text === '') {
    return
  }
  const item = {
    id: newId(),
    type: 'text',
    text,
    color: field.color,
    fontSize: field.fontSize,
    start: { ...field.start }
  }
  commit([...elements.value, item])
}

function cancelTextField() {
  if (!textField.value) {
    return
  }
  textField.value = null
  // Фокус возвращается на холст, чтобы горячие клавиши продолжали работать.
  canvas.value?.focus()
  updateSelectionBoxSoon()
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

function selectItem(id) {
  if (!id || saving.value || loading.value) {
    return
  }
  if (selectedId.value === id) {
    return
  }
  selectedId.value = id
  updateSelectionBoxSoon()
}

function itemLabel(item) {
  if (item.type === 'shape') {
    return `Фигура: ${toolLabels[item.shape] || item.shape}`
  }
  if (item.type === 'stroke') {
    return item.tool === 'eraser' ? 'Штрих ластика' : 'Штрих'
  }
  if (item.type === 'text') {
    return `Подпись: ${item.text}`
  }
  return item.texts?.length && !item.paths?.length ? 'Группа подписи' : 'Векторный объект'
}

function onItemPointerDown(event, item) {
  if (saving.value || loading.value) {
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
  if (textField.value) {
    commitTextField()
  }
  if (!elements.value.some((current) => current.id === item.id)) {
    return
  }
  selectItem(item.id)
  const point = pointFromEvent(event)
  gesture = {
    kind: 'move',
    pointerId: event.pointerId,
    itemId: item.id,
    originalItem: item,
    startPoint: point,
    changed: false
  }
  activePointerId.value = event.pointerId
  canvas.value?.setPointerCapture?.(event.pointerId)
}

function onItemDoubleClick(event, item) {
  if (item.type !== 'text' || saving.value) {
    return
  }
  event.preventDefault()
  startTextFieldForEdit(item)
}

function onItemFocus(item) {
  selectItem(item.id)
}

function startResize(event, corner) {
  if (saving.value || loading.value) {
    return
  }
  if (event.pointerType === 'mouse' && event.button !== 0) {
    return
  }
  if (!event.isPrimary) {
    return
  }
  const item = selectedItem.value
  const box = selectionBox.value
  if (!item || !box) {
    return
  }
  event.preventDefault()
  const points = {
    nw: { x: box.x, y: box.y },
    ne: { x: box.x + box.width, y: box.y },
    sw: { x: box.x, y: box.y + box.height },
    se: { x: box.x + box.width, y: box.y + box.height }
  }
  const opposite = { nw: 'se', ne: 'sw', sw: 'ne', se: 'nw' }[corner]
  gesture = {
    kind: 'resize',
    pointerId: event.pointerId,
    itemId: item.id,
    originalItem: item,
    startPoint: points[corner],
    anchor: points[opposite],
    changed: false
  }
  activePointerId.value = event.pointerId
  canvas.value?.setPointerCapture?.(event.pointerId)
}

function computeGestureItem(activeGesture, point) {
  const original = activeGesture.originalItem
  if (activeGesture.kind === 'move') {
    const dx = point.x - activeGesture.startPoint.x
    const dy = point.y - activeGesture.startPoint.y
    if (Math.abs(dx) < 1e-6 && Math.abs(dy) < 1e-6) {
      return { item: original, changed: false }
    }
    return { item: shiftItem(original, dx, dy), changed: true }
  }
  const dx = activeGesture.startPoint.x - activeGesture.anchor.x
  const dy = activeGesture.startPoint.y - activeGesture.anchor.y
  let sx = dx === 0 ? 1 : (point.x - activeGesture.anchor.x) / dx
  let sy = dy === 0 ? 1 : (point.y - activeGesture.anchor.y) / dy
  if (!Number.isFinite(sx) || Math.abs(sx) < 0.02) {
    sx = sx < 0 ? -0.02 : 0.02
  }
  if (!Number.isFinite(sy) || Math.abs(sy) < 0.02) {
    sy = sy < 0 ? -0.02 : 0.02
  }
  if (Math.abs(sx - 1) < 1e-6 && Math.abs(sy - 1) < 1e-6) {
    return { item: original, changed: false }
  }
  return {
    item: scaleItem(original, activeGesture.anchor, sx, sy),
    changed: true
  }
}

function updateGesture(event) {
  if (!gesture || event.pointerId !== gesture.pointerId) {
    return
  }
  const point = pointFromEvent(event)
  const { item, changed } = computeGestureItem(gesture, point)
  gesture.changed = changed
  setTransientElements(elements.value.map((current) => (current.id === gesture.itemId ? item : current)))
}

function finishGesture(event, canceled = false) {
  if (!gesture || event.pointerId !== gesture.pointerId) {
    return
  }
  const activeGesture = gesture
  gesture = null
  activePointerId.value = null
  if (canvas.value?.hasPointerCapture?.(event.pointerId)) {
    canvas.value.releasePointerCapture(event.pointerId)
  }
  if (canceled) {
    setTransientElements(elements.value.map((current) =>
      current.id === activeGesture.itemId ? activeGesture.originalItem : current
    ))
    return
  }
  const result = event.type === 'pointerup'
    ? computeGestureItem(activeGesture, pointFromEvent(event))
    : { item: activeGesture.originalItem, changed: false }
  const nextElements = elements.value.map((current) =>
    current.id === activeGesture.itemId ? result.item : current
  )
  if (!result.changed) {
    setTransientElements(nextElements)
    return
  }
  commit(nextElements)
}

function onCanvasPointerDown(event) {
  if (saving.value || loading.value || loadError.value) {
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

  if (tool.value === SELECT_TOOL) {
    event.preventDefault()
    if (textField.value) {
      commitTextField()
    }
    selectedId.value = null
    selectionBox.value = null
    return
  }

  if (tool.value === 'text') {
    startTextField(event)
    return
  }

  if (textField.value) {
    commitTextField()
  }
  event.preventDefault()
  selectedId.value = null
  selectionBox.value = null
  canvas.value?.setPointerCapture?.(event.pointerId)
  activePointerId.value = event.pointerId
  const point = pointFromEvent(event)
  if (tool.value === TRAPEZOID_FREE) {
    if (pendingBase.value) {
      activeElement.value = {
        id: newId(),
        type: 'shape',
        shape: TRAPEZOID_FREE,
        color: color.value,
        width: width.value,
        start: { ...point },
        end: { ...point },
        points: freeTrapezoidPoints(pendingBase.value, { y: point.y, x1: point.x, x2: point.x })
      }
    } else {
      activeElement.value = {
        type: 'trapezoid-base',
        color: color.value,
        width: width.value,
        start: { ...point },
        end: { ...point }
      }
    }
  } else if (SHAPE_TOOLS.includes(tool.value)) {
    activeElement.value = {
      id: newId(),
      type: 'shape',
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
      id: newId(),
      type: 'stroke',
      tool: tool.value,
      color: color.value,
      width: width.value,
      points: [point]
    }
  }
}

function onCanvasPointerMove(event) {
  if (gesture) {
    if (event.pointerId !== gesture.pointerId) {
      return
    }
    event.preventDefault()
    updateGesture(event)
    return
  }
  if (event.pointerId !== activePointerId.value || !activeElement.value) {
    return
  }
  event.preventDefault()
  if (activeElement.value.type === 'trapezoid-base') {
    activeElement.value.end = pointFromEvent(event)
    return
  }
  if (activeElement.value.type === 'shape') {
    updateShapeEnd(event)
    if (activeElement.value.shape === TRAPEZOID_FREE && pendingBase.value) {
      const second = normalizeBase(activeElement.value.start, activeElement.value.end)
      activeElement.value.points = freeTrapezoidPoints(pendingBase.value, second)
    }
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
  if (element && element.type === 'trapezoid-base') {
    if (event.type === 'pointerup') {
      const base = normalizeBase(element.start, element.end)
      if (base.x2 - base.x1 >= MIN_SHAPE_SIZE) {
        pendingBase.value = base
      }
    }
    return
  }
  if (element && element.type === 'shape' && element.shape === TRAPEZOID_FREE && pendingBase.value) {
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
    return
  }
  if (element && element.type === 'shape') {
    if (distance(element.start, element.end) >= MIN_SHAPE_SIZE) {
      commit([...elements.value, element])
    }
    return
  }
  if (element && element.type === 'stroke' && element.points.length > 0) {
    commit([...elements.value, element])
  }
}

function onCanvasPointerUp(event) {
  if (gesture) {
    finishGesture(event)
    return
  }
  finishElement(event)
}

function onCanvasPointerCancel(event) {
  if (gesture) {
    finishGesture(event, true)
    return
  }
  finishElement(event)
}

function onCanvasLostCapture(event) {
  if (gesture) {
    finishGesture(event, true)
    return
  }
  if (activeElement.value) {
    finishElement(event)
  }
}

function onCanvasKeyDown(event) {
  const target = event.target
  if (target instanceof Element && target.closest('input, textarea, select')) {
    return
  }
  if (saving.value || loading.value) {
    return
  }
  const item = selectedItem.value
  if (event.key.startsWith('Arrow') && item) {
    const moves = {
      ArrowLeft: [-1, 0],
      ArrowRight: [1, 0],
      ArrowUp: [0, -1],
      ArrowDown: [0, 1]
    }
    const delta = moves[event.key]
    if (!delta) {
      return
    }
    event.preventDefault()
    const step = event.shiftKey ? 10 : 1
    commit(elements.value.map((current) =>
      current.id === item.id ? shiftItem(item, delta[0] * step, delta[1] * step) : current
    ))
    return
  }
  if ((event.key === 'Delete' || event.key === 'Backspace') && item) {
    event.preventDefault()
    deleteSelected()
    return
  }
  if (event.key === 'Enter' && item && item.type === 'text') {
    event.preventDefault()
    startTextFieldForEdit(item)
    return
  }
  if (event.key === 'Escape' && selectedId.value) {
    event.preventDefault()
    selectedId.value = null
    selectionBox.value = null
  }
}

function deleteSelected() {
  const item = selectedItem.value
  if (!item || saving.value) {
    return
  }
  if (textField.value?.editingId === item.id) {
    textField.value = null
  }
  selectedId.value = null
  selectionBox.value = null
  commit(elements.value.filter((current) => current.id !== item.id))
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
  const simplified = simplifyPoints(points || [])
  if (simplified.length === 0) {
    return ''
  }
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

function shapePrimitives(shape) {
  const strokeAttrs = {
    fill: 'none',
    stroke: shape.color,
    'stroke-width': formatNumber(shape.width)
  }

  if (shape.shape === PI_SHAPE) {
    const box = normalizedBox(shape.start, shape.end)
    const d = piPathData(box, shape.width)
    if (!d) {
      return []
    }
    return [{
      tag: 'path',
      attrs: {
        d,
        fill: shape.color,
        stroke: 'none'
      }
    }]
  }

  if (shape.shape === 'line') {
    return [{
      tag: 'line',
      attrs: {
        x1: formatNumber(shape.start.x),
        y1: formatNumber(shape.start.y),
        x2: formatNumber(shape.end.x),
        y2: formatNumber(shape.end.y),
        ...strokeAttrs,
        'stroke-linecap': 'round'
      }
    }]
  }

  if (POLYGON_SHAPES.includes(shape.shape)) {
    const points = shapePolygonPoints(shape)
    if (!points || points.length < 3) {
      return []
    }
    const list = points.map((point) => `${formatNumber(point.x)},${formatNumber(point.y)}`).join(' ')
    const primitives = [{
      tag: 'polygon',
      attrs: { points: list, ...strokeAttrs, 'stroke-linejoin': 'round' }
    }]
    if (RIGHT_ANGLE_MARKER_SHAPES.includes(shape.shape)) {
      const marker = shapeRightAnglePoints(shape)
      const markerList = marker.map((point) => `${formatNumber(point.x)},${formatNumber(point.y)}`).join(' ')
      primitives.push({
        tag: 'polyline',
        attrs: { points: markerList, ...strokeAttrs, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' }
      })
    }
    return primitives
  }

  if (shape.shape === 'arc') {
    const arc = arcGeometry(shape.start, shape.end, shape.sagittaRatio ?? ARC_SAGITTA_FACTOR)
    if (!arc) {
      return []
    }
    const d = `M ${formatNumber(shape.start.x)} ${formatNumber(shape.start.y)} A ${formatNumber(arc.radius)} ${formatNumber(arc.radius)} 0 ${arc.largeArc} ${arc.sweep} ${formatNumber(shape.end.x)} ${formatNumber(shape.end.y)}`
    return [{ tag: 'path', attrs: { d, ...strokeAttrs, 'stroke-linecap': 'round' } }]
  }

  if (shape.shape === RIGHT_ANGLE) {
    const points = rightAngleGeometry(shape.start, shape.end)
    if (!points) {
      return []
    }
    const list = points.map((point) => `${formatNumber(point.x)},${formatNumber(point.y)}`).join(' ')
    return [{ tag: 'polyline', attrs: { points: list, ...strokeAttrs, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' } }]
  }

  const box = normalizedBox(shape.start, shape.end)
  if (shape.shape === 'rect') {
    return [{
      tag: 'rect',
      attrs: {
        x: formatNumber(box.x),
        y: formatNumber(box.y),
        width: formatNumber(box.width),
        height: formatNumber(box.height),
        ...strokeAttrs,
        'stroke-linejoin': 'round'
      }
    }]
  }

  if (shape.shape === 'ellipse') {
    return [{
      tag: 'ellipse',
      attrs: {
        cx: formatNumber(box.x + box.width / 2),
        cy: formatNumber(box.y + box.height / 2),
        rx: formatNumber(box.width / 2),
        ry: formatNumber(box.height / 2),
        ...strokeAttrs,
        'stroke-linejoin': 'round'
      }
    }]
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
  const primitives = [{
    tag: 'rect',
    attrs: {
      x: formatNumber(box.x),
      y: formatNumber(box.y),
      width: formatNumber(box.width),
      height: formatNumber(box.height),
      ...strokeAttrs,
      'stroke-linejoin': 'round'
    }
  }]
  for (const [x1, y1, x2, y2] of edges) {
    primitives.push({
      tag: 'line',
      attrs: {
        x1: formatNumber(x1),
        y1: formatNumber(y1),
        x2: formatNumber(x2),
        y2: formatNumber(y2),
        ...strokeAttrs,
        'stroke-linecap': 'round',
        'stroke-linejoin': 'round'
      }
    })
  }
  return primitives
}

function strokePrimitives(stroke) {
  const d = pathData(stroke.points)
  if (!d) {
    return []
  }
  const strokeColor = stroke.tool === 'eraser' ? '#ffffff' : stroke.color
  const lineWidth = stroke.tool === 'eraser' ? stroke.width * ERASER_WIDTH_FACTOR : stroke.width
  return [{
    tag: 'path',
    attrs: {
      d,
      fill: 'none',
      stroke: strokeColor,
      'stroke-width': formatNumber(lineWidth),
      'stroke-linecap': 'round',
      'stroke-linejoin': 'round'
    }
  }]
}

function textPrimitives(element) {
  return textRunsLayout(element).map((run) => ({
    tag: 'text',
    attrs: {
      x: formatNumber(run.x),
      y: formatNumber(run.y),
      'font-family': TEXT_FONT_FAMILY,
      'font-size': formatNumber(run.fontSize),
      fill: element.color
    },
    text: run.text
  }))
}

function vectorPrimitives(item) {
  const primitives = []
  for (const path of item.paths || []) {
    const stroke = path.stroke || 'none'
    const attrs = {
      d: path.d,
      fill: path.fill || 'none',
      stroke
    }
    if (stroke !== 'none') {
      attrs['stroke-width'] = formatPrecise(path.strokeWidth || 1)
      if (path.strokeLinecap) {
        attrs['stroke-linecap'] = path.strokeLinecap
      }
      if (path.strokeLinejoin) {
        attrs['stroke-linejoin'] = path.strokeLinejoin
      }
      if (path.strokeMiterLimit !== undefined) {
        attrs['stroke-miterlimit'] = formatPrecise(path.strokeMiterLimit)
      }
    }
    if (path.fillRule) {
      attrs['fill-rule'] = path.fillRule
    }
    primitives.push({ tag: 'path', attrs })
  }
  for (const text of item.texts || []) {
    const attrs = {
      x: formatPrecise(text.x),
      y: formatPrecise(text.y),
      fill: text.fill || '#000000',
      'font-family': text.fontFamily || 'serif',
      'font-size': formatPrecise(text.fontSize)
    }
    if (text.fontStyle && text.fontStyle !== 'normal') {
      attrs['font-style'] = text.fontStyle
    }
    if (text.fontWeight && text.fontWeight !== 'normal') {
      attrs['font-weight'] = text.fontWeight
    }
    if (text.stroke && text.stroke !== 'none') {
      attrs.stroke = text.stroke
      attrs['stroke-width'] = formatPrecise(text.strokeWidth || 1)
    }
    primitives.push({ tag: 'text', attrs, text: text.text })
  }
  return primitives
}

function itemPrimitives(item) {
  if (!item) {
    return []
  }
  if (item.type === 'shape') {
    return shapePrimitives(item)
  }
  if (item.type === 'stroke') {
    return strokePrimitives(item)
  }
  if (item.type === 'text') {
    return textPrimitives(item)
  }
  if (item.type === 'vector') {
    return vectorPrimitives(item)
  }
  return []
}

function escapeText(value) {
  return String(value).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

function escapeAttribute(value) {
  return escapeText(value).replace(/"/g, '&quot;')
}

function primitiveToSVG(primitive) {
  const attributes = Object.entries(primitive.attrs || {})
    .filter(([, value]) => value !== undefined && value !== null && value !== '')
    .map(([name, value]) => ` ${name}="${escapeAttribute(value)}"`)
    .join('')
  if (primitive.tag === 'text') {
    return `<text${attributes}>${escapeText(primitive.text ?? '')}</text>`
  }
  return `<${primitive.tag}${attributes}/>`
}

function itemSVG(item) {
  const content = itemPrimitives(item).map(primitiveToSVG).join('')
  if (!content) {
    return ''
  }
  if (item.type === 'vector') {
    return `<g transform="${matrixString(item.transform)}">${content}</g>`
  }
  return content
}

function buildSVG() {
  const logicalWidth = formatPrecise(canvasSize.value.width)
  const logicalHeight = formatPrecise(canvasSize.value.height)
  const content = elements.value.map(itemSVG)

  return [
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${logicalWidth} ${logicalHeight}" width="${logicalWidth}" height="${logicalHeight}">`,
    `<rect width="${logicalWidth}" height="${logicalHeight}" fill="#ffffff"/>`,
    ...content,
    '</svg>'
  ].join('')
}

async function save() {
  if (!canSave.value) {
    return
  }
  error.value = ''
  saving.value = true
  try {
    const scene = serializeScene(canvasSize.value, elements.value)
    const result = await api('/admin/tools/drawings/manual', {
      method: 'POST',
      body: jsonBody({
        svg: buildSVG(),
        caption: caption.value,
        scene,
        kind: isEditing.value ? originalKind.value : DEFAULT_KIND
      })
    })
    const payload = {
      url: result.url,
      caption: result.caption ?? caption.value,
      kind: result.kind || originalKind.value
    }
    if (isEditing.value) {
      closeDialog()
      emit('update', {
        ...payload,
        previousUrl: props.drawing?.url || '',
        previousCaption: props.drawing?.caption ?? props.drawing?.alt ?? ''
      })
      return
    }
    closeDialog()
    emit('insert', payload)
  } catch (err) {
    error.value = err.fields?.scene || err.fields?.svg || err.fields?.kind || err.fields?.caption || err.message || 'Не удалось сохранить рисунок'
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  if (props.open) {
    openDialog()
  }
})

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKeyDown)
})
</script>

<template>
  <Teleport to="body">
    <dialog
      ref="dialog"
      class="drawing-dialog"
      :aria-labelledby="dialogTitleId"
      @close="onDialogClose"
      @cancel="onDialogCancel"
      @click="onBackdropClick"
    >
      <article>
        <header>
          <strong :id="dialogTitleId">{{ dialogTitle }}</strong>
          <div class="drawing-dialog__header-actions">
            <button
              type="button"
              class="admin-help-close drawing-dialog__help-toggle"
              :popovertarget="helpId"
              aria-label="Справка по рисованию"
              title="Справка по рисованию"
            >
              ?
            </button>
            <button type="button" class="admin-help-close" aria-label="Закрыть" @click="closeDialog">×</button>
          </div>
        </header>

        <div :id="helpId" popover class="drawing-dialog__help" aria-label="Справка по рисованию">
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
            <h3>Дуга, прямой угол, текст и знак π</h3>
            <ul>
              <li><strong>Дуга</strong> — по хорде со стрелкой изгиба; сторона изгиба зависит от направления.</li>
              <li><strong>Прямой угол</strong> — от вершины внутрь угла; маркер — квадратная скобка.</li>
              <li><strong>Текст</strong> — клик открывает поле ввода, <kbd>Enter</kbd> или клик мимо поля ставит метку, <kbd>Esc</kbd> отменяет ввод, пустая строка метку не добавляет.</li>
              <li>Индексы: <code>A_1</code> — нижний, <code>x^2</code> — верхний, <code>B_{12}</code> — группой; <code>A_{}</code> индексом не становится.</li>
              <li><strong>π</strong> — вставляет математический знак числа π в центр холста текущим цветом; знак сразу выделяется, поддерживает перемещение, масштабирование, перекрашивание, изменение толщины и удаление. Толщина штрихов знака задаётся выбранной толщиной линии. Повторные нажатия добавляют копии со смещением.</li>
            </ul>
          </section>

          <section class="drawing-dialog__help-section">
            <h3>Выделение и редактирование объектов</h3>
            <ul>
              <li>Клик по объекту или <kbd>Tab</kbd> выделяет его и показывает рамку с угловыми ручками масштабирования.</li>
              <li>Перетаскивание выделенного объекта перемещает его; перетаскивание ручки масштабирует относительно противоположного угла.</li>
              <li>Стрелки сдвигают объект на 1 единицу, со <kbd>Shift</kbd> — на 10; <kbd>Delete</kbd> или <kbd>Backspace</kbd> удаляет.</li>
              <li>Кнопка «Копировать» или <kbd>Ctrl</kbd>+<kbd>C</kbd> копирует выделенный объект во внутренний буфер диалога; «Вставить» или <kbd>Ctrl</kbd>+<kbd>V</kbd> добавляет копию с новым идентификатором и небольшим диагональным смещением, сразу выделяя её. Повторные вставки продолжают смещение, история сохраняет каждый шаг.</li>
              <li>Цвет и толщина выбранного нативного объекта меняются кнопками панели; у знака π меняются цвет заливки и толщина штрихов; <kbd>Enter</kbd> или двойной клик по подписи открывает её текст.</li>
              <li>Импортированный векторный объект и группа глифов формулы перемещаются, масштабируются и удаляются целиком; их внутренние узлы и символы не редактируются.</li>
            </ul>
          </section>

          <section class="drawing-dialog__help-section">
            <h3>Клавиши и общие правила</h3>
            <ul>
              <li><strong>Shift</strong> — линия и прямой угол по шагу 45°, прямоугольник — квадрат, эллипс — круг, дуга — полуокружность.</li>
              <li><kbd>Esc</kbd> — отменяет незавершённое основание трапеции или поле ввода метки, а при выделенном объекте снимает выделение и не закрывает диалог.</li>
              <li><kbd>Ctrl</kbd>+<kbd>Z</kbd> (<kbd>Ctrl</kbd>+<kbd>я</kbd>) — отмена; <kbd>Ctrl</kbd>+<kbd>Y</kbd> или <kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>Z</kbd> — повтор; <kbd>Ctrl</kbd>+<kbd>C</kbd> — копировать выделенный объект, <kbd>Ctrl</kbd>+<kbd>V</kbd> — вставить копию; история — до 50 шагов.</li>
              <li>Холст 654×458, 640×400, 480×320 или 320×200; при смене размера всё пересчитывается.</li>
              <li>В режиме редактирования загруженная сцена — начальный шаг истории: отмена не убирает её до пустого холста.</li>
            </ul>
          </section>
        </div>

        <p v-if="loading" class="admin-hint" role="status" aria-live="polite">Загрузка рисунка…</p>
        <div v-if="loadError" class="admin-error drawing-dialog__load-error" role="alert">
          <p>{{ loadError }}</p>
          <div class="drawing-dialog__group">
            <button type="button" class="secondary" @click="loadEditingDrawing()">Повторить</button>
            <button type="button" class="secondary" @click="loadEditingDrawing({ forceImport: true })">Импортировать SVG</button>
          </div>
        </div>

        <template v-if="!loading && !loadError">
          <div class="drawing-dialog__tools">
            <div class="drawing-dialog__group" role="group" aria-label="Инструмент, история и буфер обмена">
              <button
                type="button"
                class="secondary drawing-dialog__tool drawing-dialog__icon"
                :aria-label="toolLabels.select"
                :title="toolLabels.select"
                :aria-pressed="tool === SELECT_TOOL"
                :disabled="saving"
                @click="selectTool(SELECT_TOOL)"
              >
                <ToolIcon name="select" />
              </button>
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
                aria-label="Копировать"
                title="Копировать"
                :disabled="!selectedItem || saving"
                @click="copySelected"
              >
                <ToolIcon name="copy" />
              </button>
              <button
                type="button"
                class="secondary drawing-dialog__icon"
                aria-label="Вставить"
                title="Вставить"
                :disabled="!clipboardItem || saving"
                @click="pasteClipboard"
              >
                <ToolIcon name="paste" />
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

            <div class="drawing-dialog__group" role="group" aria-label="Дуга, прямой угол, текст и знак π">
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
              <button
                type="button"
                class="secondary drawing-dialog__tool drawing-dialog__pi"
                aria-label="Вставить знак π"
                title="Вставить знак π"
                :disabled="saving"
                @click="insertPi"
              >
                π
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

          <div v-if="selectedItem" class="drawing-dialog__selection-bar" role="group" aria-label="Выбранный объект">
            <span class="admin-hint">
              Выбран: {{ itemLabel(selectedItem) }}
              <template v-if="selectedItem.type === 'vector'"> — перемещение и масштаб целиком</template>
              <template v-else-if="selectedItem.type === 'shape' && selectedItem.shape === PI_SHAPE"> — заливка текущим цветом, толщина берётся из выбранной толщины линии</template>
            </span>
            <button
              v-if="selectedItem.type === 'text'"
              type="button"
              class="secondary"
              :disabled="saving"
              @click="startTextFieldForEdit(selectedItem)"
            >
              Изменить текст
            </button>
            <button type="button" class="secondary" :disabled="saving" @click="deleteSelected">Удалить</button>
          </div>

          <div
            class="drawing-dialog__canvas-wrap"
            :style="{
              '--drawing-aspect': `${canvasSize.width} / ${canvasSize.height}`,
              '--drawing-max-width': `calc(58vh * ${canvasSize.width} / ${canvasSize.height})`
            }"
          >
            <svg
              ref="canvas"
              class="drawing-dialog__canvas"
              :class="{ 'drawing-dialog__canvas--select': tool === SELECT_TOOL }"
              :viewBox="`0 0 ${canvasSize.width} ${canvasSize.height}`"
              preserveAspectRatio="xMidYMid meet"
              tabindex="0"
              aria-label="Холст для рисования"
              :aria-busy="saving || loading"
              @pointerdown="onCanvasPointerDown"
              @pointermove="onCanvasPointerMove"
              @pointerup="onCanvasPointerUp"
              @pointercancel="onCanvasPointerCancel"
              @lostpointercapture="onCanvasLostCapture"
              @keydown="onCanvasKeyDown"
            >
              <rect
                x="0"
                y="0"
                :width="canvasSize.width"
                :height="canvasSize.height"
                fill="#ffffff"
              />

              <g
                v-for="item in elements"
                :key="item.id"
                class="drawing-dialog__item"
                :class="{ 'is-selected': item.id === selectedId }"
                :data-item-id="item.id"
                :transform="item.type === 'vector' ? matrixString(item.transform) : undefined"
                tabindex="0"
                role="button"
                :aria-label="itemLabel(item)"
                :aria-pressed="item.id === selectedId"
                @pointerdown.stop="onItemPointerDown($event, item)"
                @dblclick.stop="onItemDoubleClick($event, item)"
                @focus="onItemFocus(item)"
              >
                <template v-for="(primitive, index) in itemPrimitives(item)" :key="index">
                  <path v-if="primitive.tag === 'path'" v-bind="primitive.attrs" />
                  <line v-else-if="primitive.tag === 'line'" v-bind="primitive.attrs" />
                  <rect v-else-if="primitive.tag === 'rect'" v-bind="primitive.attrs" />
                  <ellipse v-else-if="primitive.tag === 'ellipse'" v-bind="primitive.attrs" />
                  <polygon v-else-if="primitive.tag === 'polygon'" v-bind="primitive.attrs" />
                  <polyline v-else-if="primitive.tag === 'polyline'" v-bind="primitive.attrs" />
                  <text v-else-if="primitive.tag === 'text'" v-bind="primitive.attrs">{{ primitive.text }}</text>
                </template>
              </g>

              <g
                v-if="activeElement"
                class="drawing-dialog__item drawing-dialog__item--preview"
                aria-hidden="true"
              >
                <template v-if="activeElement.type === 'trapezoid-base'">
                  <line
                    :x1="activeElement.start.x"
                    :y1="activeElement.start.y"
                    :x2="activeElement.end.x"
                    :y2="activeElement.start.y"
                    :stroke="activeElement.color"
                    :stroke-width="activeElement.width"
                    stroke-linecap="round"
                  />
                </template>
                <template v-else>
                  <template v-for="(primitive, index) in itemPrimitives(activeElement)" :key="index">
                    <path v-if="primitive.tag === 'path'" v-bind="primitive.attrs" />
                    <line v-else-if="primitive.tag === 'line'" v-bind="primitive.attrs" />
                    <rect v-else-if="primitive.tag === 'rect'" v-bind="primitive.attrs" />
                    <ellipse v-else-if="primitive.tag === 'ellipse'" v-bind="primitive.attrs" />
                    <polygon v-else-if="primitive.tag === 'polygon'" v-bind="primitive.attrs" />
                    <polyline v-else-if="primitive.tag === 'polyline'" v-bind="primitive.attrs" />
                    <text v-else-if="primitive.tag === 'text'" v-bind="primitive.attrs">{{ primitive.text }}</text>
                  </template>
                </template>
              </g>

              <line
                v-if="pendingBase"
                class="drawing-dialog__pending-base"
                :x1="pendingBase.x1"
                :y1="pendingBase.y"
                :x2="pendingBase.x2"
                :y2="pendingBase.y"
                :stroke="color"
                :stroke-width="width"
                stroke-linecap="round"
              />

              <g v-if="selectionBox" class="drawing-dialog__selection" aria-hidden="true">
                <rect
                  :x="selectionBox.x"
                  :y="selectionBox.y"
                  :width="selectionBox.width"
                  :height="selectionBox.height"
                  fill="none"
                  stroke="#1565c0"
                  stroke-width="1.5"
                  vector-effect="non-scaling-stroke"
                />
                <rect
                  v-for="handle in selectionHandles"
                  :key="handle.name"
                  class="drawing-dialog__handle"
                  :x="handle.x - handleRadius"
                  :y="handle.y - handleRadius"
                  :width="handleRadius * 2"
                  :height="handleRadius * 2"
                  fill="#ffffff"
                  stroke="#1565c0"
                  stroke-width="1.5"
                  vector-effect="non-scaling-stroke"
                  @pointerdown.stop="startResize($event, handle.name)"
                />
              </g>
            </svg>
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
        </template>

        <p v-if="error" class="admin-error" role="alert">
          {{ error }}
          <button type="button" class="secondary" :disabled="saving" @click="save">Повторить</button>
        </p>
        <p v-if="saving" class="admin-hint" role="status" aria-live="polite">Сохранение рисунка…</p>

        <footer class="drawing-dialog__footer">
          <button type="button" class="secondary" :disabled="saving" @click="closeDialog">Отмена</button>
          <button type="button" :disabled="!canSave" @click="save">
            {{ saving ? 'Сохранение…' : (isEditing ? 'Сохранить' : 'Вставить') }}
          </button>
        </footer>
      </article>
    </dialog>
  </Teleport>
</template>
