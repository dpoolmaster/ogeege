// Модель редактируемой сцены рисунка версии 1. Сцена — источник истины
// редактора; публичный SVG собирается из неё при сохранении.

export const SCENE_VERSION = 1
export const DEFAULT_CANVAS = { width: 320, height: 200 }
export const IDENTITY_TRANSFORM = [1, 0, 0, 1, 0, 0]

const ITEM_TYPES = new Set(['shape', 'stroke', 'text', 'vector'])
const SHAPE_NAMES = new Set([
  'line',
  'rect',
  'ellipse',
  'cuboid',
  'arc',
  'right-angle',
  'trapezoid-free',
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
  'pi'
])

export function newId() {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  // Запасной вариант для окружений без Web Crypto: формат UUID v4.
  const bytes = new Uint8Array(16)
  for (let index = 0; index < bytes.length; index += 1) {
    bytes[index] = Math.floor(Math.random() * 256)
  }
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = [...bytes].map((value) => value.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

function finite(value, fallback = 0) {
  return typeof value === 'number' && Number.isFinite(value) ? value : fallback
}

function stringOr(value, fallback = '') {
  return typeof value === 'string' ? value : fallback
}

function normalizePoint(raw, fallback = { x: 0, y: 0 }) {
  return {
    x: finite(raw?.x, fallback.x),
    y: finite(raw?.y, fallback.y)
  }
}

function normalizeTransform(raw) {
  if (!Array.isArray(raw) || raw.length !== 6) {
    return [...IDENTITY_TRANSFORM]
  }
  return raw.map((value, index) => finite(value, IDENTITY_TRANSFORM[index]))
}

function normalizePath(raw) {
  return {
    d: stringOr(raw?.d),
    fill: stringOr(raw?.fill, ''),
    stroke: stringOr(raw?.stroke, ''),
    strokeWidth: finite(raw?.strokeWidth, 0),
    strokeLinecap: stringOr(raw?.strokeLinecap, ''),
    strokeLinejoin: stringOr(raw?.strokeLinejoin, ''),
    strokeMiterLimit: raw?.strokeMiterLimit === undefined ? undefined : finite(raw.strokeMiterLimit, 0),
    fillRule: stringOr(raw?.fillRule, '')
  }
}

function normalizeText(raw) {
  return {
    x: finite(raw?.x, 0),
    y: finite(raw?.y, 0),
    text: stringOr(raw?.text),
    fontFamily: stringOr(raw?.fontFamily, 'serif'),
    fontSize: finite(raw?.fontSize, 16),
    fill: stringOr(raw?.fill, ''),
    stroke: stringOr(raw?.stroke, ''),
    strokeWidth: finite(raw?.strokeWidth, 0),
    fontStyle: stringOr(raw?.fontStyle, ''),
    fontWeight: stringOr(raw?.fontWeight, '')
  }
}

function normalizeItem(raw) {
  if (!raw || typeof raw !== 'object' || !ITEM_TYPES.has(raw.type)) {
    throw new Error('Некорректная сцена рисунка: неизвестный тип объекта')
  }
  const id = typeof raw.id === 'string' && raw.id.trim() ? raw.id : newId()
  if (raw.type === 'shape') {
    if (!SHAPE_NAMES.has(raw.shape)) {
      throw new Error('Некорректная сцена рисунка: неизвестная фигура')
    }
    const item = {
      id,
      type: 'shape',
      shape: raw.shape,
      start: normalizePoint(raw.start),
      end: normalizePoint(raw.end),
      color: stringOr(raw.color, '#111111'),
      width: finite(raw.width, 1)
    }
    if (raw.shape === 'trapezoid-free') {
      item.points = (Array.isArray(raw.points) ? raw.points : []).map((point) => normalizePoint(point))
    } else if (Array.isArray(raw.points) && raw.points.length > 0) {
      item.points = raw.points.map((point) => normalizePoint(point))
    }
    if (raw.sagittaRatio !== undefined) {
      item.sagittaRatio = finite(raw.sagittaRatio, 0.25)
    }
    if (raw.angleSize !== undefined) {
      item.angleSize = finite(raw.angleSize, 9)
    }
    return item
  }
  if (raw.type === 'stroke') {
    return {
      id,
      type: 'stroke',
      tool: raw.tool === 'eraser' ? 'eraser' : 'pen',
      color: stringOr(raw.color, '#111111'),
      width: finite(raw.width, 1),
      points: (Array.isArray(raw.points) ? raw.points : []).map((point) => normalizePoint(point))
    }
  }
  if (raw.type === 'text') {
    return {
      id,
      type: 'text',
      text: stringOr(raw.text),
      start: normalizePoint(raw.start),
      color: stringOr(raw.color, '#111111'),
      fontSize: finite(raw.fontSize, 12)
    }
  }
  return {
    id,
    type: 'vector',
    transform: normalizeTransform(raw.transform),
    paths: (Array.isArray(raw.paths) ? raw.paths : []).map(normalizePath),
    texts: (Array.isArray(raw.texts) ? raw.texts : []).map(normalizeText)
  }
}

// normalizeScene проверяет версию и приводит сцену к чистому виду без
// служебных полей редактора. Неизвестная версия — явная ошибка.
export function normalizeScene(raw) {
  if (!raw || typeof raw !== 'object') {
    throw new Error('Некорректная сцена рисунка')
  }
  if (raw.version !== SCENE_VERSION) {
    throw new Error(`Неизвестная версия сцены рисунка: ${raw.version ?? 'не указана'}`)
  }
  const width = finite(raw.canvas?.width, 0)
  const height = finite(raw.canvas?.height, 0)
  if (width <= 0 || height <= 0) {
    throw new Error('Некорректный размер холста сцены')
  }
  if (!Array.isArray(raw.items)) {
    throw new Error('Некорректная сцена рисунка: нет списка объектов')
  }
  const items = raw.items.map(normalizeItem)
  return {
    version: SCENE_VERSION,
    canvas: { width, height },
    items
  }
}

// serializeScene собирает сериализуемую сцену из состояния редактора.
export function serializeScene(canvas, items) {
  return normalizeScene({
    version: SCENE_VERSION,
    canvas: { width: canvas.width, height: canvas.height },
    items
  })
}

export function cloneItem(item) {
  if (item.type === 'shape') {
    const copy = {
      ...item,
      start: { ...item.start },
      end: { ...item.end }
    }
    if (item.points) {
      copy.points = item.points.map((point) => ({ ...point }))
    }
    return copy
  }
  if (item.type === 'stroke') {
    return { ...item, points: item.points.map((point) => ({ ...point })) }
  }
  if (item.type === 'text') {
    return { ...item, start: { ...item.start } }
  }
  return {
    ...item,
    transform: [...item.transform],
    paths: item.paths.map((path) => ({ ...path })),
    texts: item.texts.map((text) => ({ ...text }))
  }
}
