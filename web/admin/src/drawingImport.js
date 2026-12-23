// Импорт очищенного SVG в сцену редактора. Разбор идёт через DOMParser как
// XML без исполнения скриптов и загрузки внешних ресурсов; неподдерживаемые
// конструкции завершают импорт ошибкой, а не теряют элементы молча.

import { SCENE_VERSION, newId } from './drawingScene'

const XLINK_NAMESPACE = 'http://www.w3.org/1999/xlink'
const ALLOWED_ELEMENTS = new Set([
  'svg', 'g', 'defs', 'use', 'path', 'rect', 'circle', 'ellipse',
  'line', 'polygon', 'polyline', 'text', 'title', 'desc'
])
const COMMON_ATTRIBUTES = new Set([
  'id', 'style', 'transform', 'fill', 'stroke', 'stroke-width',
  'stroke-linecap', 'stroke-linejoin', 'stroke-miterlimit', 'fill-rule',
  'font-family', 'font-size', 'font-style', 'font-weight', 'text-anchor'
])
const ELEMENT_ATTRIBUTES = {
  svg: new Set(['version', 'width', 'height', 'viewbox']),
  g: new Set([]),
  defs: new Set([]),
  use: new Set(['x', 'y', 'href']),
  path: new Set(['d']),
  rect: new Set(['x', 'y', 'width', 'height', 'rx', 'ry']),
  circle: new Set(['cx', 'cy', 'r']),
  ellipse: new Set(['cx', 'cy', 'rx', 'ry']),
  line: new Set(['x1', 'y1', 'x2', 'y2']),
  polygon: new Set(['points']),
  polyline: new Set(['points']),
  text: new Set(['x', 'y'])
}
const STYLE_PROPERTIES = new Set([
  'fill', 'stroke', 'stroke-width', 'stroke-linecap', 'stroke-linejoin',
  'stroke-miterlimit', 'fill-rule', 'font-family', 'font-size', 'font-style',
  'font-weight', 'text-anchor'
])
const DEFAULT_STYLE = {
  fill: '#000000',
  stroke: 'none',
  strokeWidth: 1,
  strokeLinecap: 'butt',
  strokeLinejoin: 'miter',
  strokeMiterLimit: 4,
  fillRule: 'nonzero',
  fontFamily: 'serif',
  fontSize: 16,
  fontStyle: 'normal',
  fontWeight: 'normal',
  textAnchor: 'start'
}
const IDENTITY = [1, 0, 0, 1, 0, 0]

function multiplyMatrices(left, right) {
  const [a, b, c, d, e, f] = left
  const [a2, b2, c2, d2, e2, f2] = right
  return [
    a * a2 + c * b2,
    b * a2 + d * b2,
    a * c2 + c * d2,
    b * c2 + d * d2,
    a * e2 + c * f2 + e,
    b * e2 + d * f2 + f
  ]
}

function applyMatrix(matrix, point) {
  return {
    x: matrix[0] * point.x + matrix[2] * point.y + matrix[4],
    y: matrix[1] * point.x + matrix[3] * point.y + matrix[5]
  }
}

function invertLinear(matrix) {
  const [a, b, c, d] = matrix
  const det = a * d - b * c
  if (!Number.isFinite(det) || Math.abs(det) < 1e-12) {
    throw new Error('Недопустимая трансформация текста в SVG')
  }
  return [d / det, -b / det, -c / det, a / det]
}

function translateMatrix(x, y) {
  return [1, 0, 0, 1, x, y]
}

function parseNumbers(value) {
  return String(value || '')
    .trim()
    .split(/[\s,]+/)
    .filter(Boolean)
    .map((item) => Number(item))
    .filter((item) => Number.isFinite(item))
}

function parseTransform(value) {
  const source = String(value || '').trim()
  if (!source) {
    return [...IDENTITY]
  }
  let result = [...IDENTITY]
  const pattern = /([a-zA-Z]+)\s*\(([^)]*)\)/g
  let matched = 0
  let match
  while ((match = pattern.exec(source))) {
    matched += 1
    const name = match[1].toLowerCase()
    const args = parseNumbers(match[2])
    let local
    if (name === 'matrix' && args.length === 6) {
      local = args
    } else if (name === 'translate' && (args.length === 1 || args.length === 2)) {
      local = translateMatrix(args[0], args[1] ?? 0)
    } else if (name === 'scale' && (args.length === 1 || args.length === 2)) {
      local = [args[0], 0, 0, args[1] ?? args[0], 0, 0]
    } else if (name === 'rotate' && (args.length === 1 || args.length === 3)) {
      const angle = (args[0] * Math.PI) / 180
      const cos = Math.cos(angle)
      const sin = Math.sin(angle)
      local = [cos, sin, -sin, cos, 0, 0]
      if (args.length === 3) {
        const [cx, cy] = [args[1], args[2]]
        local = multiplyMatrices(
          multiplyMatrices(translateMatrix(cx, cy), local),
          translateMatrix(-cx, -cy)
        )
      }
    } else if (name === 'skewx' && args.length === 1) {
      local = [1, 0, Math.tan((args[0] * Math.PI) / 180), 1, 0, 0]
    } else if (name === 'skewy' && args.length === 1) {
      local = [1, Math.tan((args[0] * Math.PI) / 180), 0, 1, 0, 0]
    } else {
      throw new Error(`Неподдерживаемая трансформация SVG: ${match[0]}`)
    }
    result = multiplyMatrices(result, local)
  }
  const remaining = source.replace(pattern, '').replace(/[\s,]/g, '')
  if (matched === 0 || remaining) {
    throw new Error(`Неподдерживаемая трансформация SVG: ${source}`)
  }
  return result
}

function parseStyleDeclarations(styleText) {
  const declarations = {}
  for (const part of String(styleText || '').split(';')) {
    const trimmed = part.trim()
    if (!trimmed) {
      continue
    }
    const separator = trimmed.indexOf(':')
    if (separator < 0) {
      throw new Error(`Некорректное свойство стиля SVG: ${trimmed}`)
    }
    const name = trimmed.slice(0, separator).trim().toLowerCase()
    const value = trimmed.slice(separator + 1).trim()
    if (!STYLE_PROPERTIES.has(name)) {
      throw new Error(`Неподдерживаемое свойство стиля SVG: ${name}`)
    }
    declarations[name] = value
  }
  return declarations
}

function parsePaint(name, value) {
  const paint = String(value).trim()
  if (!paint) {
    return DEFAULT_STYLE[name]
  }
  const lower = paint.toLowerCase()
  if (lower.startsWith('url(')) {
    throw new Error('Заливка и обводка через url(...) не поддерживаются')
  }
  if (lower === 'none' || lower === 'currentcolor' || lower === 'transparent') {
    return lower === 'none' ? 'none' : '#000000'
  }
  if (!paint || /[<>]/.test(paint)) {
    throw new Error('Некорректный цвет SVG')
  }
  return paint
}

function resolveStyle(element, inherited) {
  const next = { ...inherited }
  const apply = (name, rawValue) => {
    const value = String(rawValue).trim()
    if (!value) {
      return
    }
    switch (name) {
      case 'fill':
        next.fill = parsePaint('fill', value)
        break
      case 'stroke':
        next.stroke = parsePaint('stroke', value)
        break
      case 'stroke-width': {
        const parsed = Number.parseFloat(value)
        if (!Number.isFinite(parsed) || parsed < 0) {
          throw new Error('Некорректная толщина обводки SVG')
        }
        next.strokeWidth = parsed
        break
      }
      case 'stroke-linecap':
        if (!['butt', 'round', 'square'].includes(value)) {
          throw new Error(`Неподдерживаемое окончание линии SVG: ${value}`)
        }
        next.strokeLinecap = value
        break
      case 'stroke-linejoin':
        if (!['miter', 'round', 'bevel'].includes(value)) {
          throw new Error(`Неподдерживаемое соединение линии SVG: ${value}`)
        }
        next.strokeLinejoin = value
        break
      case 'stroke-miterlimit': {
        const parsed = Number.parseFloat(value)
        if (!Number.isFinite(parsed) || parsed < 0) {
          throw new Error('Некорректный предел скоса SVG')
        }
        next.strokeMiterLimit = parsed
        break
      }
      case 'fill-rule':
        if (!['nonzero', 'evenodd'].includes(value)) {
          throw new Error(`Неподдерживаемое правило заливки SVG: ${value}`)
        }
        next.fillRule = value
        break
      case 'font-family':
        next.fontFamily = value
        break
      case 'font-size': {
        const parsed = Number.parseFloat(value)
        if (!Number.isFinite(parsed) || parsed <= 0) {
          throw new Error('Некорректный размер шрифта SVG')
        }
        next.fontSize = parsed
        break
      }
      case 'font-style':
        if (!['normal', 'italic', 'oblique'].includes(value)) {
          throw new Error(`Неподдерживаемый наклон шрифта SVG: ${value}`)
        }
        next.fontStyle = value
        break
      case 'font-weight':
        next.fontWeight = value
        break
      case 'text-anchor':
        if (!['start', 'middle', 'end'].includes(value)) {
          throw new Error(`Неподдерживаемое выравнивание текста SVG: ${value}`)
        }
        next.textAnchor = value
        break
      default:
        throw new Error(`Неподдерживаемое свойство стиля SVG: ${name}`)
    }
  }

  for (const attribute of Array.from(element.attributes || [])) {
    const name = attribute.name.toLowerCase()
    if (name === 'style' || name.startsWith('xmlns') || name.startsWith('xml:')) {
      continue
    }
    if (STYLE_PROPERTIES.has(name)) {
      apply(name, attribute.value)
    }
  }

  if (element.hasAttribute('style')) {
    const declarations = parseStyleDeclarations(element.getAttribute('style'))
    for (const [name, value] of Object.entries(declarations)) {
      apply(name, value)
    }
  }
  return next
}

function validateAttributes(element, name) {
  const allowed = ELEMENT_ATTRIBUTES[name] || new Set()
  for (const attribute of Array.from(element.attributes || [])) {
    if (attribute.namespaceURI === XLINK_NAMESPACE) {
      if (!(name === 'use' && attribute.localName === 'href')) {
        throw new Error(`Неподдерживаемый атрибут SVG: ${attribute.name}`)
      }
      continue
    }
    const rawName = attribute.name
    if (rawName === 'xmlns' || rawName.startsWith('xmlns:') || rawName.startsWith('xml:')) {
      continue
    }
    const lower = rawName.toLowerCase()
    if (COMMON_ATTRIBUTES.has(lower) || allowed.has(lower)) {
      continue
    }
    // font-* и stroke-* вне известных свойств меняли бы внешний вид, поэтому
    // явно отклоняем их, а не теряем при первом сохранении.
    throw new Error(`Неподдерживаемый атрибут SVG: ${rawName}`)
  }
}

function numberAttribute(element, name, fallback = 0) {
  const raw = element.getAttribute(name)
  if (raw === null || raw === '') {
    return fallback
  }
  const parsed = Number.parseFloat(raw)
  if (!Number.isFinite(parsed)) {
    throw new Error(`Некорректное число в атрибуте SVG: ${name}`)
  }
  return parsed
}

function formatNumber(value) {
  if (!Number.isFinite(value)) {
    return '0'
  }
  const rounded = Math.round(value * 10000) / 10000
  return Object.is(rounded, -0) ? '0' : String(rounded)
}

function linePath(x1, y1, x2, y2) {
  return `M${formatNumber(x1)} ${formatNumber(y1)}L${formatNumber(x2)} ${formatNumber(y2)}`
}

function rectPath(element) {
  const x = numberAttribute(element, 'x')
  const y = numberAttribute(element, 'y')
  const width = numberAttribute(element, 'width')
  const height = numberAttribute(element, 'height')
  if (width <= 0 || height <= 0) {
    return ''
  }
  let rx = numberAttribute(element, 'rx', 0)
  let ry = numberAttribute(element, 'ry', 0)
  if (rx > 0 && ry <= 0) {
    ry = rx
  } else if (ry > 0 && rx <= 0) {
    rx = ry
  }
  rx = Math.min(rx, width / 2)
  ry = Math.min(ry, height / 2)
  const right = x + width
  const bottom = y + height
  if (rx <= 0 || ry <= 0) {
    return `M${formatNumber(x)} ${formatNumber(y)}H${formatNumber(right)}V${formatNumber(bottom)}H${formatNumber(x)}Z`
  }
  return [
    `M${formatNumber(x + rx)} ${formatNumber(y)}`,
    `H${formatNumber(right - rx)}`,
    `A${formatNumber(rx)} ${formatNumber(ry)} 0 0 1 ${formatNumber(right)} ${formatNumber(y + ry)}`,
    `V${formatNumber(bottom - ry)}`,
    `A${formatNumber(rx)} ${formatNumber(ry)} 0 0 1 ${formatNumber(right - rx)} ${formatNumber(bottom)}`,
    `H${formatNumber(x + rx)}`,
    `A${formatNumber(rx)} ${formatNumber(ry)} 0 0 1 ${formatNumber(x)} ${formatNumber(bottom - ry)}`,
    `V${formatNumber(y + ry)}`,
    `A${formatNumber(rx)} ${formatNumber(ry)} 0 0 1 ${formatNumber(x + rx)} ${formatNumber(y)}`,
    'Z'
  ].join('')
}

function ellipsePath(cx, cy, rx, ry) {
  if (rx <= 0 || ry <= 0) {
    return ''
  }
  return [
    `M${formatNumber(cx - rx)} ${formatNumber(cy)}`,
    `A${formatNumber(rx)} ${formatNumber(ry)} 0 1 0 ${formatNumber(cx + rx)} ${formatNumber(cy)}`,
    `A${formatNumber(rx)} ${formatNumber(ry)} 0 1 0 ${formatNumber(cx - rx)} ${formatNumber(cy)}`,
    'Z'
  ].join('')
}

function pointsPath(value, closed) {
  const numbers = parseNumbers(value)
  if (numbers.length < 4) {
    return ''
  }
  const points = []
  for (let index = 0; index + 1 < numbers.length; index += 2) {
    points.push({ x: numbers[index], y: numbers[index + 1] })
  }
  const head = `M${formatNumber(points[0].x)} ${formatNumber(points[0].y)}`
  const rest = points
    .slice(1)
    .map((point) => `L${formatNumber(point.x)} ${formatNumber(point.y)}`)
    .join('')
  return head + rest + (closed ? 'Z' : '')
}

function elementPathData(element, name) {
  switch (name) {
    case 'path': {
      const d = String(element.getAttribute('d') || '').trim()
      if (!d) {
        throw new Error('Путь SVG без данных d')
      }
      return d
    }
    case 'line':
      return linePath(
        numberAttribute(element, 'x1'),
        numberAttribute(element, 'y1'),
        numberAttribute(element, 'x2'),
        numberAttribute(element, 'y2')
      )
    case 'rect':
      return rectPath(element)
    case 'circle':
      return ellipsePath(
        numberAttribute(element, 'cx'),
        numberAttribute(element, 'cy'),
        numberAttribute(element, 'r'),
        numberAttribute(element, 'r')
      )
    case 'ellipse':
      return ellipsePath(
        numberAttribute(element, 'cx'),
        numberAttribute(element, 'cy'),
        numberAttribute(element, 'rx'),
        numberAttribute(element, 'ry')
      )
    case 'polygon':
      return pointsPath(element.getAttribute('points'), true)
    case 'polyline':
      return pointsPath(element.getAttribute('points'), false)
    default:
      return ''
  }
}

let measureContext = null

function measureTextWidth(text, style) {
  if (!measureContext && typeof document !== 'undefined') {
    measureContext = document.createElement('canvas').getContext('2d')
  }
  if (!measureContext) {
    return String(text).length * style.fontSize * 0.55
  }
  const font = [style.fontStyle, style.fontWeight, `${style.fontSize}px`, style.fontFamily]
    .filter(Boolean)
    .join(' ')
  measureContext.font = font
  return measureContext.measureText(String(text)).width
}

function parseCanvas(root) {
  const viewBox = root.getAttribute('viewBox')
  if (viewBox) {
    const values = parseNumbers(viewBox)
    if (values.length !== 4 || values[2] <= 0 || values[3] <= 0) {
      throw new Error('Некорректный viewBox SVG')
    }
    return {
      width: values[2],
      height: values[3],
      offsetX: values[0],
      offsetY: values[1]
    }
  }
  const width = numberAttribute(root, 'width', 0)
  const height = numberAttribute(root, 'height', 0)
  if (width <= 0 || height <= 0) {
    throw new Error('Не удалось определить размер холста SVG')
  }
  return { width, height, offsetX: 0, offsetY: 0 }
}

function hrefOf(element) {
  for (const attribute of Array.from(element.attributes || [])) {
    if (attribute.name === 'href' || attribute.name === 'xlink:href' ||
      (attribute.namespaceURI === XLINK_NAMESPACE && attribute.localName === 'href')) {
      return attribute.value
    }
  }
  return ''
}

function normalizePaintForScene(value) {
  return value === 'none' ? 'none' : value
}

function sameLinear(left, right) {
  for (let index = 0; index < 4; index += 1) {
    if (Math.abs(left[index] - right[index]) > 1e-4) {
      return false
    }
  }
  return true
}

function sameTextStyle(left, right) {
  return left.fill === right.fill &&
    left.stroke === right.stroke &&
    Math.abs(left.strokeWidth - right.strokeWidth) < 1e-4 &&
    left.fontFamily === right.fontFamily &&
    Math.abs(left.fontSize - right.fontSize) < 1e-4 &&
    left.fontStyle === right.fontStyle &&
    left.fontWeight === right.fontWeight
}

function glyphToSceneText(glyph) {
  const linear = [glyph.linear[0], glyph.linear[1], glyph.linear[2], glyph.linear[3], 0, 0]
  const inverse = invertLinear(linear)
  const local = {
    x: inverse[0] * glyph.point.x + inverse[2] * glyph.point.y,
    y: inverse[1] * glyph.point.x + inverse[3] * glyph.point.y
  }
  return {
    x: local.x,
    y: local.y,
    text: glyph.text,
    fontFamily: glyph.style.fontFamily,
    fontSize: glyph.style.fontSize,
    fill: glyph.style.fill,
    stroke: glyph.style.stroke === 'none' ? '' : glyph.style.stroke,
    strokeWidth: glyph.style.stroke === 'none' ? 0 : glyph.style.strokeWidth,
    fontStyle: glyph.style.fontStyle,
    fontWeight: glyph.style.fontWeight
  }
}

function buildTextItem(glyphs) {
  const first = glyphs[0]
  return {
    id: newId(),
    type: 'vector',
    transform: [first.linear[0], first.linear[1], first.linear[2], first.linear[3], 0, 0],
    paths: [],
    texts: glyphs.map(glyphToSceneText)
  }
}

function canJoinGlyph(group, glyph) {
  if (!sameLinear(group.linear, glyph.linear)) {
    return false
  }
  if (!sameTextStyle(group.style, glyph.style)) {
    return false
  }
  const tolerance = Math.max(0.75, group.style.fontSize * 0.1)
  if (Math.abs(group.baseline - glyph.baseline) > tolerance) {
    return false
  }
  const scale = Math.hypot(glyph.linear[0], glyph.linear[1]) || 1
  const maxGap = Math.max(glyph.style.fontSize * 5 * scale, 20)
  const gap = glyph.along - group.endAlong
  return gap >= -maxGap && gap <= maxGap
}

function applyUseTransform(matrix, element) {
  const x = numberAttribute(element, 'x')
  const y = numberAttribute(element, 'y')
  return multiplyMatrices(matrix, translateMatrix(x, y))
}

function groupEntries(entries) {
  const items = []
  let group = null
  const flush = () => {
    if (!group) {
      return
    }
    items.push(buildTextItem(group.glyphs))
    group = null
  }

  for (const entry of entries) {
    if (entry.kind === 'path') {
      flush()
      items.push(entry.item)
      continue
    }
    const glyph = entry.glyph
    if (group && canJoinGlyph(group, glyph)) {
      group.glyphs.push(glyph)
      group.endAlong = glyph.along + glyph.width
      continue
    }
    flush()
    group = {
      linear: glyph.linear,
      style: glyph.style,
      baseline: glyph.baseline,
      glyphs: [glyph],
      endAlong: glyph.along + glyph.width
    }
  }
  flush()
  return items
}

// importSvgToScene преобразует очищенный SVG в сцену версии 1.
export function importSvgToScene(svgText) {
  if (typeof svgText !== 'string' || !svgText.trim()) {
    throw new Error('Файл SVG пуст')
  }
  const documentNode = new DOMParser().parseFromString(svgText, 'image/svg+xml')
  if (documentNode.querySelector('parsererror')) {
    throw new Error('Не удалось разобрать SVG рисунка')
  }
  const root = documentNode.documentElement
  if (!root || String(root.localName).toLowerCase() !== 'svg') {
    throw new Error('Файл не является SVG-рисунком')
  }

  const canvas = parseCanvas(root)
  const byId = new Map()
  for (const element of Array.from(root.querySelectorAll('[id]'))) {
    const id = element.getAttribute('id')
    if (id) {
      byId.set(id, element)
    }
  }
  const rootTransform = parseTransform(root.getAttribute('transform'))
  const rootMatrix = multiplyMatrices(
    translateMatrix(-canvas.offsetX, -canvas.offsetY),
    rootTransform
  )
  const rootStyle = resolveStyle(root, { ...DEFAULT_STYLE })
  const entries = []

  const addPath = (element, name, matrix, style) => {
    const d = elementPathData(element, name)
    if (!d) {
      return
    }
    entries.push({
      kind: 'path',
      item: {
        id: newId(),
        type: 'vector',
        transform: [...matrix],
        paths: [{
          d,
          fill: normalizePaintForScene(style.fill),
          stroke: normalizePaintForScene(style.stroke),
          strokeWidth: style.strokeWidth,
          strokeLinecap: style.strokeLinecap,
          strokeLinejoin: style.strokeLinejoin,
          strokeMiterLimit: style.strokeMiterLimit,
          fillRule: style.fillRule
        }],
        texts: []
      }
    })
  }

  const addText = (element, matrix, style) => {
    for (const child of Array.from(element.childNodes)) {
      if (child.nodeType === 1) {
        throw new Error(`Неподдерживаемая конструкция SVG: <${child.localName}> внутри <text>`)
      }
    }
    const rawText = element.textContent ?? ''
    if (rawText.trim() === '') {
      return
    }
    const x = numberAttribute(element, 'x')
    const y = numberAttribute(element, 'y')
    const width = measureTextWidth(rawText, style)
    let anchorX = x
    if (style.textAnchor === 'middle') {
      anchorX -= width / 2
    } else if (style.textAnchor === 'end') {
      anchorX -= width
    }
    const point = applyMatrix(matrix, { x: anchorX, y })
    const linear = [matrix[0], matrix[1], matrix[2], matrix[3], 0, 0]
    invertLinear(linear)
    const directionLength = Math.hypot(linear[0], linear[1])
    if (directionLength < 1e-9) {
      throw new Error('Недопустимая трансформация текста в SVG')
    }
    const unitX = linear[0] / directionLength
    const unitY = linear[1] / directionLength
    const normalX = -unitY
    const normalY = unitX
    entries.push({
      kind: 'glyph',
      glyph: {
        text: rawText,
        point,
        linear,
        style: { ...style },
        baseline: point.x * normalX + point.y * normalY,
        along: point.x * unitX + point.y * unitY,
        width: width * directionLength
      }
    })
  }

  const walk = (element, matrix, inheritedStyle, stack) => {
    if (element.nodeType !== 1) {
      return
    }
    const name = String(element.localName)
    const lower = name.toLowerCase()
    if (lower === 'title' || lower === 'desc' || lower === 'defs') {
      return
    }
    if (!ALLOWED_ELEMENTS.has(lower) || lower === 'svg') {
      if (lower === 'svg') {
        throw new Error('Вложенные элементы svg не поддерживаются')
      }
      throw new Error(`Неподдерживаемая конструкция SVG: <${name}>`)
    }
    validateAttributes(element, lower)
    const nodeMatrix = multiplyMatrices(matrix, parseTransform(element.getAttribute('transform')))
    const style = resolveStyle(element, inheritedStyle)

    if (lower === 'g') {
      for (const child of Array.from(element.children)) {
        walk(child, nodeMatrix, style, stack)
      }
      return
    }
    if (lower === 'use') {
      const href = hrefOf(element).trim()
      if (!href.startsWith('#') || href.length <= 1) {
        throw new Error('Внешние ссылки use в SVG не поддерживаются')
      }
      const id = href.slice(1)
      const target = byId.get(id)
      if (!target) {
        throw new Error(`Не найдено определение SVG для ссылки #${id}`)
      }
      if (stack.has(id)) {
        throw new Error(`Циклическая ссылка SVG: #${id}`)
      }
      const nextStack = new Set(stack)
      nextStack.add(id)
      walk(target, applyUseTransform(nodeMatrix, element), style, nextStack)
      return
    }
    if (lower === 'text') {
      addText(element, nodeMatrix, style)
      return
    }
    addPath(element, lower, nodeMatrix, style)
  }

  for (const child of Array.from(root.children)) {
    walk(child, rootMatrix, rootStyle, new Set())
  }

  return {
    version: SCENE_VERSION,
    canvas: { width: canvas.width, height: canvas.height },
    items: groupEntries(entries)
  }
}
