import { marked } from 'marked'

const TOKEN_PREFIX = 'OGEMATHSEGMENT'

function tokenFor(prefix, index) {
  return `${prefix}${index}Z`
}

function uniquePrefix(source) {
  let prefix = TOKEN_PREFIX
  while (source.includes(prefix)) {
    prefix += 'X'
  }
  return prefix
}

function escapeHtml(value) {
  return String(value)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function countRun(text, start, char) {
  let length = 0
  while (start + length < text.length && text[start + length] === char) {
    length++
  }
  return length
}

function openingFenceAt(text, index) {
  let cursor = index
  let spaces = 0
  while (cursor < text.length && text[cursor] === ' ' && spaces < 4) {
    cursor++
    spaces++
  }
  if (spaces > 3 || cursor >= text.length) {
    return null
  }
  const char = text[cursor]
  if (char !== '`' && char !== '~') {
    return null
  }
  const length = countRun(text, cursor, char)
  if (length < 3) {
    return null
  }
  const lineEnd = text.indexOf('\n', cursor)
  return {
    char,
    length,
    next: lineEnd < 0 ? text.length : lineEnd + 1,
  }
}

function isClosingFence(line, char, minLength) {
  let cursor = 0
  let spaces = 0
  while (cursor < line.length && line[cursor] === ' ' && spaces < 4) {
    cursor++
    spaces++
  }
  if (spaces > 3) {
    return false
  }
  const length = countRun(line, cursor, char)
  if (length < minLength) {
    return false
  }
  return line.slice(cursor + length).trim() === ''
}

function skipFenceBlock(text, index) {
  const open = openingFenceAt(text, index)
  if (!open) {
    return null
  }
  let cursor = open.next
  while (cursor < text.length) {
    const lineEnd = text.indexOf('\n', cursor)
    const end = lineEnd < 0 ? text.length : lineEnd
    if (isClosingFence(text.slice(cursor, end), open.char, open.length)) {
      return lineEnd < 0 ? text.length : lineEnd + 1
    }
    cursor = lineEnd < 0 ? text.length : lineEnd + 1
  }
  return text.length
}

function findBacktickClose(text, start, runLength) {
  for (let i = start; i < text.length;) {
    if (text[i] !== '`') {
      i++
      continue
    }
    const length = countRun(text, i, '`')
    if (length === runLength) {
      return i
    }
    i += length
  }
  return -1
}

function findDelimiter(text, start, delimiter) {
  for (let i = start; i < text.length;) {
    if (text[i] === '\\') {
      i += i + 1 < text.length ? 2 : 1
      continue
    }
    if (text.startsWith(delimiter, i)) {
      return i
    }
    i++
  }
  return -1
}

function findMathSegments(source, skipMarkdownCode) {
  const ranges = []
  for (let i = 0; i < source.length;) {
    if (skipMarkdownCode && (i === 0 || source[i - 1] === '\n')) {
      const next = skipFenceBlock(source, i)
      if (next !== null) {
        i = next
        continue
      }
    }

    const char = source[i]
    if (char === '\\') {
      i += i + 1 < source.length ? 2 : 1
      continue
    }
    if (skipMarkdownCode && char === '`') {
      const runLength = countRun(source, i, '`')
      const closeAt = findBacktickClose(source, i + runLength, runLength)
      i = closeAt >= 0 ? closeAt + runLength : i + runLength
      continue
    }
    if (char === '$') {
      let delimiter = '$'
      let start = i + 1
      if (source[i + 1] === '$') {
        delimiter = '$$'
        start = i + 2
      }
      const end = findDelimiter(source, start, delimiter)
      if (end < 0) {
        i = start
        continue
      }
      ranges.push({
        start: i,
        end: end + delimiter.length,
        raw: source.slice(i, end + delimiter.length),
      })
      i = end + delimiter.length
      continue
    }
    i++
  }
  return ranges
}

// markdownToHtml преобразует Markdown в HTML, не пропуская LaTeX через
// экранирование marked: обратные слэши и спецсимволы формул сохраняются.
export function markdownToHtml(source) {
  const text = String(source || '')
  const prefix = uniquePrefix(text)
  const ranges = findMathSegments(text, true)
  const segments = []

  let protectedText = ''
  let last = 0
  for (const range of ranges) {
    protectedText += text.slice(last, range.start) + tokenFor(prefix, segments.length)
    segments.push(range.raw)
    last = range.end
  }
  protectedText += text.slice(last)

  let html = marked.parse(protectedText)
  for (let index = 0; index < segments.length; index++) {
    html = html.split(tokenFor(prefix, index)).join(escapeHtml(segments[index]))
  }
  return html
}

// protectHtmlMath заменяет формулы в текстовых узлах HTML на токены, чтобы
// turndown не экранировал обратные слэши LaTeX при обратном преобразовании.
export function protectHtmlMath(html) {
  const source = String(html || '')
  const doc = new DOMParser().parseFromString(source, 'text/html')
  const prefix = uniquePrefix(source)
  const segments = []
  const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT)
  const nodes = []
  while (walker.nextNode()) {
    nodes.push(walker.currentNode)
  }

  for (const node of nodes) {
    if (node.parentElement && node.parentElement.closest('pre, code')) {
      continue
    }
    const value = node.nodeValue || ''
    const ranges = findMathSegments(value, false)
    if (!ranges.length) {
      continue
    }
    let replaced = ''
    let last = 0
    for (const range of ranges) {
      replaced += value.slice(last, range.start) + tokenFor(prefix, segments.length)
      segments.push(range.raw)
      last = range.end
    }
    replaced += value.slice(last)
    node.nodeValue = replaced
  }

  return {
    html: doc.body.innerHTML,
    prefix,
    segments,
  }
}

export function restoreMathTokens(markdown, prefix, segments) {
  let result = String(markdown || '')
  for (let index = 0; index < segments.length; index++) {
    result = result.split(tokenFor(prefix, index)).join(segments[index])
  }
  return result
}
