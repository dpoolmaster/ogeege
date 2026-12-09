const allowedTags = new Set([
  'P', 'BR', 'HR',
  'H1', 'H2', 'H3', 'H4', 'H5', 'H6',
  'STRONG', 'B', 'EM', 'I', 'U', 'S', 'DEL', 'SUB', 'SUP', 'MARK',
  'UL', 'OL', 'LI',
  'BLOCKQUOTE',
  'CODE', 'PRE',
  'TABLE', 'THEAD', 'TBODY', 'TFOOT', 'TR', 'TH', 'TD',
  'DIV', 'SPAN', 'A', 'IMG'
])

const classTags = new Set(['DIV', 'SPAN', 'CODE', 'PRE', 'TABLE', 'TH', 'TD'])
const tagAttrs = {
  A: new Set(['href', 'title']),
  IMG: new Set(['src', 'alt', 'title']),
  TH: new Set(['colspan', 'rowspan']),
  TD: new Set(['colspan', 'rowspan'])
}
const urlAttrs = new Set(['href', 'src'])

function safeUrl(value, image) {
  const url = String(value || '').trim()
  if (!url) {
    return false
  }
  if (url.startsWith('/') && !url.startsWith('//')) {
    return true
  }
  if (url.startsWith('#')) {
    return true
  }
  if (/^(https?:|mailto:)/i.test(url)) {
    return true
  }
  if (image && /^data:image\/(png|jpeg|gif|webp);base64,/i.test(url)) {
    return true
  }
  return false
}

export function sanitizeHtml(html) {
  const doc = new DOMParser().parseFromString(String(html || ''), 'text/html')

  for (const element of [...doc.body.querySelectorAll('*')]) {
    if (!allowedTags.has(element.tagName)) {
      element.remove()
      continue
    }

    for (const attribute of [...element.attributes]) {
      const name = attribute.name.toLowerCase()
      const allowed = tagAttrs[element.tagName]?.has(name) ||
        (name === 'class' && classTags.has(element.tagName)) ||
        (name === 'title' && classTags.has(element.tagName))
      if (!allowed) {
        element.removeAttribute(attribute.name)
        continue
      }
      if (urlAttrs.has(name) && !safeUrl(attribute.value, element.tagName === 'IMG')) {
        element.removeAttribute(attribute.name)
      }
    }
  }

  return doc.body.innerHTML
}
