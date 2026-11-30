const meta = {
  tasks: { label: 'Задания', route: '/tasks' },
  import_jobs: { label: 'Работы импорта', route: '/import' },
  topics: { label: 'Дочерние темы', route: '/topics' },
  theory: { label: 'Теория', route: '/theory' },
  variants: { label: 'Варианты', route: '/variants' }
}

export function relatedLabel(item) {
  return meta[item.kind]?.label || item.kind
}

export function relatedLink(item) {
  const entry = meta[item.kind]
  if (!entry) return null
  if (!item.filter || !item.id) return entry.route
  return `${entry.route}?${encodeURIComponent(item.filter)}=${encodeURIComponent(item.id)}`
}
