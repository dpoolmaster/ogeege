const meta = {
  tasks: { label: 'Задания', route: '/tasks' },
  import_jobs: { label: 'Работы импорта', route: '/import' },
  import_items: { label: 'Элементы импорта', route: '/import' },
  topics: { label: 'Дочерние темы', route: '/topics' },
  theory: { label: 'Теория', route: '/theory' },
  variants: { label: 'Варианты', route: '/variants' },
  sessions: { label: 'Сессии обучения' },
  session_items: { label: 'Задания в сессиях' },
  study_plans: { label: 'Учебные планы' },
  plan_items: { label: 'Пункты плана' },
  topic_mastery: { label: 'Освоение тем' },
  kim_mastery: { label: 'Освоение номеров КИМ' },
  study_goals: { label: 'Учебные цели' },
  forecasts: { label: 'Прогнозы балла' }
}

export function relatedLabel(item) {
  return meta[item.kind]?.label || item.kind
}

export function relatedLink(item) {
  const entry = meta[item.kind]
  if (!entry || !entry.route) return null
  if (!item.filter || !item.id) return entry.route
  return `${entry.route}?${encodeURIComponent(item.filter)}=${encodeURIComponent(item.id)}`
}
