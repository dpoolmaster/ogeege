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

export function markerSignature(marker) {
  return JSON.stringify([marker.kind, marker.caption, marker.brief])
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
