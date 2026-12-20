// Заголовок номера КИМ. У seed-номеров заголовок равен «Задание 19», поэтому
// префикс «№19.» не добавляется, иначе номер дублируется в подписи.
export const illustrationKindLabels = {
  geometry: 'Чертёж',
  chart: 'Диаграмма',
  graph: 'График',
  scheme: 'Схема'
}

export function illustrationKindLabel(kind) {
  return illustrationKindLabels[kind] || kind || '—'
}

export const drawingSourceLabels = {
  task: 'Задание',
  theory: 'Теория',
  manual: 'Вручную'
}

export function drawingSourceLabel(source) {
  return drawingSourceLabels[source] || source || '—'
}

export function kimNumberLabel(number) {
  const title = (number.title || '').trim()
  if (!title) {
    return `№${number.number} (часть ${number.part})`
  }
  const mentionsNumber = new RegExp(`(^|\\D)${number.number}(\\D|$)`).test(title)
  if (mentionsNumber) {
    return title
  }

  return `№${number.number}. ${title}`
}
