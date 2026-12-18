// Клиентский разбор маркеров иллюстраций повторяет правила
// content.ParseIllustrations: fenced-блок ```illustration до строки ```,
// поля kind/caption/brief обрезаются по краям, первое непустое значение
// побеждает. Сервер остаётся источником валидации и замены маркера.

function splitLines(text) {
  const lines = []
  let start = 0
  while (start < text.length) {
    const nl = text.indexOf('\n', start)
    if (nl < 0) {
      let end = text.length
      if (end > start && text[end - 1] === '\r') {
        end -= 1
      }
      lines.push({ start, end })
      break
    }
    let end = nl
    if (end > start && text[end - 1] === '\r') {
      end -= 1
    }
    lines.push({ start, end })
    start = nl + 1
  }

  return lines
}

export function parseIllustrations(content) {
  const text = typeof content === 'string' ? content : ''
  const lines = splitLines(text)
  const markers = []
  let current = null

  for (let i = 0; i < lines.length; i += 1) {
    const raw = text.slice(lines[i].start, lines[i].end)
    const trimmed = raw.trim()

    if (!current) {
      if (trimmed === '```illustration') {
        current = {
          index: markers.length,
          kind: '',
          caption: '',
          brief: '',
          startLine: i,
          endLine: -1,
          briefLine: -1,
          closed: false
        }
      }
      continue
    }

    if (trimmed === '```') {
      current.endLine = i
      current.closed = true
      markers.push(current)
      current = null
      continue
    }

    const sep = trimmed.indexOf(':')
    if (sep < 0) {
      continue
    }
    const key = trimmed.slice(0, sep).trim()
    const value = trimmed.slice(sep + 1).trim()
    if (key === 'kind' && !current.kind) {
      current.kind = value
    } else if (key === 'caption' && !current.caption) {
      current.caption = value
    } else if (key === 'brief' && !current.brief) {
      current.brief = value
      if (current.briefLine < 0) {
        current.briefLine = i
      }
    }
  }

  if (current) {
    current.endLine = lines.length - 1
    markers.push(current)
  }

  return markers
}

// markerSignature намеренно не включает описание: при вводе в поле описания
// ключ строки панели должен оставаться прежним, иначе Vue пересоздаёт поле
// и фокус теряется после первого символа. Одинаковые маркеры различаются
// номером вхождения.
export function markerSignature(marker) {
  return JSON.stringify([marker.kind, marker.caption])
}

const drawingURLPattern = /^\/drawings\/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.svg$/i

function unescapeImageAlt(value) {
  return String(value).replace(/\\([\\[\]])/g, '$1')
}

// parseDrawingImages находит Markdown-изображения уже вставленных рисунков.
// Возвращает байтовые границы и идентификатор рисунка из адреса, чтобы
// панель могла показать такие иллюстрации для перегенерации.
export function parseDrawingImages(content) {
  const text = typeof content === 'string' ? content : ''
  const images = []
  let offset = 0

  while (offset + 1 < text.length) {
    const start = text.indexOf('![', offset)
    if (start < 0) {
      break
    }

    let altEnd = start + 2
    while (altEnd < text.length) {
      if (text[altEnd] === '\\') {
        altEnd += 2
        continue
      }
      if (text[altEnd] === ']') {
        break
      }
      altEnd += 1
    }
    if (altEnd + 1 >= text.length || text[altEnd] !== ']' || text[altEnd + 1] !== '(') {
      offset = start + 2
      continue
    }

    const urlStart = altEnd + 2
    let urlEnd = urlStart
    while (urlEnd < text.length && text[urlEnd] !== ')' && text[urlEnd] !== '\n' && text[urlEnd] !== '\r') {
      urlEnd += 1
    }
    if (urlEnd >= text.length || text[urlEnd] !== ')') {
      offset = start + 2
      continue
    }

    const url = text.slice(urlStart, urlEnd).trim()
    const match = url.match(drawingURLPattern)
    if (match) {
      images.push({
        index: images.length,
        drawingId: match[1].toLowerCase(),
        url,
        caption: unescapeImageAlt(text.slice(start + 2, altEnd)),
        start,
        end: urlEnd + 1
      })
    }
    offset = urlEnd + 1
  }

  return images
}

export function rewriteIllustrationBrief(content, index, brief) {
  const text = typeof content === 'string' ? content : ''
  const marker = parseIllustrations(text)[index]
  if (!marker) {
    return text
  }

  const value = String(brief ?? '').replace(/\r?\n/g, ' ').trim()
  const lines = splitLines(text)
  const eol = text.includes('\r\n') ? '\r\n' : '\n'

  if (marker.briefLine >= 0) {
    const line = lines[marker.briefLine]
    return text.slice(0, line.start) + 'brief: ' + value + text.slice(line.end)
  }

  if (marker.closed) {
    const closing = lines[marker.endLine]
    return text.slice(0, closing.start) + 'brief: ' + value + eol + text.slice(closing.start)
  }

  const separator = text.endsWith('\n') ? '' : eol
  return text + separator + 'brief: ' + value
}
