import { api } from './api'

const TOPIC_PAGE_SIZE = 200

// loadAllTopics читает дерево тем по курсору, чтобы список не обрывался
// на одной странице API.
export async function loadAllTopics(params = {}) {
  const items = []
  let cursor = ''
  while (true) {
    const query = new URLSearchParams()
    for (const [key, value] of Object.entries(params)) {
      if (value === undefined || value === null || value === '') continue
      query.set(key, String(value))
    }
    query.set('limit', String(TOPIC_PAGE_SIZE))
    if (cursor) query.set('cursor', cursor)
    const data = await api('/admin/topics?' + query.toString())
    const page = data.items || []
    items.push(...page)
    if (!data.next_cursor) break
    cursor = data.next_cursor
  }

  return orderTopicsForTree(items)
}

// orderTopicsForTree выстраивает темы в порядке дерева: родитель перед
// потомками, внутри уровня — по order_index и коду.
export function orderTopicsForTree(topics) {
  const ids = new Set(topics.map((topic) => topic.id))
  const byParent = new Map()
  for (const topic of topics) {
    const parent = topic.parent_id && ids.has(topic.parent_id) ? topic.parent_id : ''
    const list = byParent.get(parent) || []
    list.push(topic)
    byParent.set(parent, list)
  }

  const sort = (a, b) => a.order_index - b.order_index || a.code.localeCompare(b.code, 'ru')
  const result = []
  const visit = (parent) => {
    for (const topic of (byParent.get(parent) || []).slice().sort(sort)) {
      result.push(topic)
      visit(topic.id)
    }
  }
  visit('')

  return result
}

export function topicDepth(topic) {
  switch (topic.node_type) {
    case 'section':
      return 0
    case 'topic':
      return 1
    case 'subtopic':
      return 2
    default:
      return 0
  }
}

export function topicOptionLabel(topic) {
  return `${'— '.repeat(topicDepth(topic))}${topic.code}. ${topic.title}`
}
