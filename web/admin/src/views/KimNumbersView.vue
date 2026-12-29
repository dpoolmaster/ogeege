<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import ErrorToast from '../components/ErrorToast.vue'
import { loadAllTopics, topicOptionLabel } from '../topics'

const items = ref([])
const examYears = ref([])
const exams = ref([])
const expandedRows = ref(new Set())
const error = ref('')
const actionError = ref('')
const actionDetails = ref([])
const actionMessage = ref('')
const attachingRows = ref(new Set())
const descriptionDrafts = reactive({})
const descriptionSaving = reactive({})
const descriptionSuccess = reactive({})
const descriptionErrors = reactive({})
const filter = reactive({ exam_year_id: '' })
const topicsDialog = ref(null)
const topicsKim = ref(null)
const allTopics = ref([])
const selectedTopics = ref({})
const topicsLoading = ref(false)
const topicsBusy = ref(false)
const topicsError = ref('')
const topicsWeightSum = computed(() =>
  Object.values(selectedTopics.value).reduce((sum, weight) => sum + (Number(weight) || 0), 0),
)
const form = reactive({
  exam_year_id: '',
  number: 1,
  part: 1,
  answer_type: 'short',
  max_primary_score: 1,
  title: ''
})

const examTitles = computed(() => {
  const map = {}
  for (const exam of exams.value) map[exam.id] = exam.title
  return map
})

const examYearLabels = computed(() => {
  const map = {}
  for (const year of examYears.value) {
    const title = examTitles.value[year.exam_id]
    map[year.id] = title ? `${title} — ${year.year}` : String(year.year)
  }
  return map
})

function syncDescriptionState(list) {
  const ids = new Set()
  for (const item of list) {
    ids.add(item.id)
    if (!(item.id in descriptionDrafts)) {
      descriptionDrafts[item.id] = item.description || ''
    }
  }
  for (const id of Object.keys(descriptionDrafts)) {
    if (ids.has(id)) continue
    delete descriptionDrafts[id]
    delete descriptionSaving[id]
    delete descriptionSuccess[id]
    delete descriptionErrors[id]
  }
}

async function load() {
  error.value = ''
  try {
    const query = filter.exam_year_id ? `?exam_year_id=${filter.exam_year_id}&limit=200` : '?limit=200'
    const data = await api('/admin/kim-numbers' + query)
    const list = data.items || []
    syncDescriptionState(list)
    items.value = list
  } catch (err) {
    error.value = err.message
  }
}

function descriptionChanged(item) {
  return (descriptionDrafts[item.id] ?? '') !== (item.description ?? '')
}

function onDescriptionInput(item) {
  descriptionSuccess[item.id] = ''
  descriptionErrors[item.id] = ''
}

async function saveDescription(item) {
  if (descriptionSaving[item.id] || !descriptionChanged(item)) return
  const id = item.id
  descriptionSaving[id] = true
  descriptionSuccess[id] = ''
  descriptionErrors[id] = ''
  try {
    const data = await api(`/admin/kim-numbers/${id}/description`, {
      method: 'PATCH',
      body: JSON.stringify({ description: descriptionDrafts[id] ?? '' })
    })
    item.description = data.description || ''
    descriptionDrafts[id] = item.description
    descriptionSuccess[id] = 'Сохранено'
  } catch (err) {
    descriptionErrors[id] = (err.fields && err.fields.description) || err.message || 'Не удалось сохранить описание'
  } finally {
    descriptionSaving[id] = false
  }
}

async function loadRefs() {
  try {
    const [years, examList] = await Promise.all([
      api('/admin/exam-years?limit=200'),
      api('/admin/exams?limit=200')
    ])
    examYears.value = years.items || []
    exams.value = examList.items || []
    if (!form.exam_year_id && examYears.value.length > 0) form.exam_year_id = examYears.value[0].id
  } catch (err) {
    error.value = err.message
  }
}

async function create() {
  error.value = ''
  try {
    await api('/admin/kim-numbers', { method: 'POST', body: JSON.stringify(form) })
    await load()
  } catch (err) {
    error.value = err.message
  }
}

function examIDForYear(yearID) {
  const year = examYears.value.find((item) => item.id === yearID)
  return year ? year.exam_id : ''
}

function topicLabel(topic) {
  return topic.code ? topicOptionLabel(topic) : topic.title
}

const theoryStateTitles = {
  published: 'Теория опубликована',
  published_with_draft: 'Теория опубликована, есть более новый черновик',
  empty: 'Теория пустая',
  unpublished: 'Теория не опубликована',
  missing: 'Теории нет'
}

function topicLinkTitle(link) {
  return theoryStateTitles[link.theory_state] || 'Состояние теории неизвестно'
}

function topicLinkClass(link) {
  if (link.theory_state === 'published_with_draft') {
    return 'kim-topic-link--published-draft'
  }
  return link.theory_state === 'published' ? 'kim-topic-link--published' : 'kim-topic-link--unavailable'
}

function isExpanded(id) {
  return expandedRows.value.has(id)
}

function toggleExpanded(id) {
  const next = new Set(expandedRows.value)
  if (next.has(id)) {
    next.delete(id)
  } else {
    next.add(id)
  }
  expandedRows.value = next
}

function fopNodeLabel(node) {
  const code = String(node.code || '').trim()
  const text = String(node.title || node.heading || node.text || node.caption || '').trim()
  if (code && text) {
    return text.startsWith(code) ? text : `${code} — ${text}`
  }
  return code || text || 'Без названия'
}

function hierarchyFromSecondLevel(fopCode) {
  return (fopCode.hierarchy || []).filter((node) => node.depth > 0)
}

function toggleTopic(topic, checked) {
  const next = { ...selectedTopics.value }
  if (checked) {
    next[topic.id] = 1
  } else {
    delete next[topic.id]
  }
  selectedTopics.value = next
}

async function openTopics(item) {
  topicsKim.value = item
  allTopics.value = []
  selectedTopics.value = {}
  topicsError.value = ''
  topicsLoading.value = true
  topicsDialog.value?.showModal()
  try {
    const examID = examIDForYear(item.exam_year_id)
    const [topicData, linkData] = await Promise.all([
      loadAllTopics(examID ? { exam_id: examID } : {}),
      api(`/admin/kim-numbers/${item.id}/topics`)
    ])
    allTopics.value = topicData || []
    const selected = {}
    for (const link of linkData.items || []) {
      selected[link.topic_id] = link.weight
    }
    selectedTopics.value = selected
  } catch (err) {
    topicsError.value = err.message
  } finally {
    topicsLoading.value = false
  }
}

function closeTopics() {
  topicsDialog.value?.close()
}

async function saveTopics() {
  if (!topicsKim.value) return
  topicsError.value = ''
  topicsBusy.value = true
  try {
    const topics = Object.entries(selectedTopics.value).map(([topicID, weight]) => ({
      topic_id: topicID,
      weight: Number(weight) || 0
    }))
    await api(`/admin/kim-numbers/${topicsKim.value.id}/topics`, {
      method: 'PUT',
      body: JSON.stringify({ topics })
    })
    closeTopics()
    await load()
  } catch (err) {
    topicsError.value = err.message
  } finally {
    topicsBusy.value = false
  }
}

function isAttaching(id) {
  return attachingRows.value.has(id)
}

function setAttaching(id, busy) {
  const next = new Set(attachingRows.value)
  if (busy) {
    next.add(id)
  } else {
    next.delete(id)
  }
  attachingRows.value = next
}

async function attachTopicsFromFop(item) {
  if (isAttaching(item.id)) return
  error.value = ''
  actionError.value = ''
  actionDetails.value = []
  actionMessage.value = `Привязка тем по ФОП для номера КИМ №${item.number}...`
  setAttaching(item.id, true)
  try {
    const data = await api(`/admin/kim-numbers/${item.id}/topics/from-fop`, { method: 'POST' })
    if (data.added > 0) {
      actionMessage.value = `Номер КИМ №${item.number}: добавлено связей тем — ${data.added}.`
    } else if (data.existing > 0) {
      actionMessage.value = `Номер КИМ №${item.number}: новых связей нет — все выведенные темы уже связаны.`
    } else {
      actionMessage.value = `Номер КИМ №${item.number}: нет кодов ФОП или размеченных абзацев — новые связи не добавлены.`
    }
    await load()
  } catch (err) {
    actionMessage.value = ''
    actionError.value = err.message
    actionDetails.value = err.details || []
  } finally {
    setAttaching(item.id, false)
  }
}

async function remove(item) {
  error.value = ''
  actionError.value = ''
  actionDetails.value = []
  actionMessage.value = ''
  if (!window.confirm(`Удалить номер КИМ №${item.number}?`)) return
  try {
    await api(`/admin/kim-numbers/${item.id}`, { method: 'DELETE' })
    await load()
  } catch (err) {
    actionError.value = err.message
    actionDetails.value = err.details || []
  }
}

onMounted(() => {
  load()
  loadRefs()
})
</script>

<template>
  <h2>Номера КИМ</h2>
  <ErrorToast :message="actionError" :details="actionDetails" @close="actionError = ''; actionDetails = []" />
  <p v-if="actionMessage" class="admin-hint" role="status" aria-live="polite">{{ actionMessage }}</p>
  <p v-if="error" class="admin-error">{{ error }}</p>
  <form class="admin-form" @submit.prevent="load">
    <label>
      Учебный год
      <select v-model="filter.exam_year_id">
        <option value="">Все годы</option>
        <option v-for="year in examYears" :key="year.id" :value="year.id">{{ examYearLabels[year.id] }}</option>
      </select>
    </label>
    <button type="submit">Фильтр</button>
  </form>
  <form class="admin-form" @submit.prevent="create">
    <label>
      Учебный год
      <select v-model="form.exam_year_id" required>
        <option value="" disabled>Выберите год</option>
        <option v-for="year in examYears" :key="year.id" :value="year.id">{{ examYearLabels[year.id] }}</option>
      </select>
    </label>
    <label>
      Номер задания
      <input v-model.number="form.number" type="number" required />
    </label>
    <label>
      Часть
      <input v-model.number="form.part" type="number" required />
    </label>
    <label>
      Тип ответа
      <select v-model="form.answer_type">
        <option value="short">Краткий</option>
        <option value="extended">Развёрнутый</option>
      </select>
    </label>
    <label>
      Макс. первичный балл
      <input v-model.number="form.max_primary_score" type="number" required />
    </label>
    <label>
      Заголовок (необязательно)
      <input v-model="form.title" />
    </label>
    <button type="submit">Создать</button>
  </form>
  <div class="admin-table-scroll">
    <table>
      <thead>
        <tr><th>Номер</th><th>Год</th><th>Часть</th><th>Ответ</th><th>Балл</th><th>Темы</th><th></th></tr>
      </thead>
      <tbody>
        <template v-for="item in items" :key="item.id">
          <tr
            class="kim-number-row"
            :class="{ 'kim-number-row--expanded': isExpanded(item.id) }"
            @click="toggleExpanded(item.id)"
          >
            <td class="kim-number-cell" rowspan="2">
              <div class="kim-number-head">
                <button
                  type="button"
                  class="secondary kim-number-toggle"
                  :aria-expanded="isExpanded(item.id) ? 'true' : 'false'"
                  :aria-label="isExpanded(item.id) ? `Свернуть иерархию ФОП для номера ${item.number}` : `Раскрыть иерархию ФОП для номера ${item.number}`"
                  @click.stop="toggleExpanded(item.id)"
                >
                  {{ isExpanded(item.id) ? '▾' : '▸' }}
                </button>
                <span class="kim-number-value">{{ item.number }}</span>
              </div>
            </td>
            <td>{{ examYearLabels[item.exam_year_id] || item.exam_year_id }}</td>
            <td>{{ item.part }}</td>
            <td>{{ item.answer_type }}</td>
            <td>{{ item.max_primary_score }}</td>
            <td rowspan="2">
              <button type="button" class="secondary" @click.stop="openTopics(item)">Темы</button>
              <div v-if="item.topic_links?.length" class="kim-topic-links">
                <router-link
                  v-for="link in item.topic_links"
                  :key="link.topic_id"
                  class="kim-topic-link"
                  :class="topicLinkClass(link)"
                  :to="{ path: '/theory', query: { topic_id: link.topic_id } }"
                  target="_blank"
                  rel="noopener noreferrer"
                  :title="topicLinkTitle(link)"
                  @click.stop
                >
                  {{ link.code }}
                </router-link>
              </div>
            </td>
            <td class="admin-actions" rowspan="2">
              <button
                type="button"
                class="secondary kim-topics-attach-button"
                title="Привязать темы"
                :aria-label="`Привязать темы для номера КИМ №${item.number}`"
                :disabled="isAttaching(item.id)"
                :aria-busy="isAttaching(item.id) ? 'true' : 'false'"
                @click.stop="attachTopicsFromFop(item)"
              >
                {{ isAttaching(item.id) ? '…' : 'ПТ' }}
              </button>
              <button type="button" class="secondary" @click.stop="remove(item)">Удалить</button>
            </td>
          </tr>
          <tr class="kim-description-row">
            <td colspan="4" class="kim-description-cell" @click.stop>
              <label class="kim-description-field">
                <span class="kim-description-label">Описание</span>
                <textarea
                  v-model="descriptionDrafts[item.id]"
                  class="kim-description-input"
                  rows="3"
                  :disabled="descriptionSaving[item.id]"
                  :aria-label="`Описание номера КИМ №${item.number}`"
                  :aria-invalid="descriptionErrors[item.id] ? 'true' : 'false'"
                  @click.stop
                  @input="onDescriptionInput(item)"
                ></textarea>
              </label>
              <div class="kim-description-actions">
                <button
                  type="button"
                  class="secondary"
                  :aria-label="`Сохранить описание номера КИМ №${item.number}`"
                  :disabled="descriptionSaving[item.id] || !descriptionChanged(item)"
                  :aria-busy="descriptionSaving[item.id] ? 'true' : 'false'"
                  @click.stop="saveDescription(item)"
                >
                  {{ descriptionSaving[item.id] ? 'Сохранение...' : 'Сохранить' }}
                </button>
                <span
                  v-if="descriptionSuccess[item.id]"
                  class="admin-hint kim-description-status"
                  role="status"
                  aria-live="polite"
                >{{ descriptionSuccess[item.id] }}</span>
              </div>
              <p v-if="descriptionErrors[item.id]" class="admin-field-error kim-description-error" role="alert">
                {{ descriptionErrors[item.id] }}
              </p>
            </td>
          </tr>
          <tr v-if="isExpanded(item.id)" class="kim-number-details-row">
            <td colspan="7">
              <div v-if="item.fop_codes?.length" class="kim-fop-hierarchy">
                <div v-for="fopCode in item.fop_codes" :key="fopCode.code" class="kim-fop-hierarchy__code">
                  <ol
                    v-if="hierarchyFromSecondLevel(fopCode).length"
                    class="kim-fop-tree"
                    :aria-label="`Иерархия кода ${fopCode.code}`"
                  >
                    <li
                      v-for="node in hierarchyFromSecondLevel(fopCode)"
                      :key="node.id"
                      class="kim-fop-tree__node"
                      :class="{ 'kim-fop-tree__node--target': node.is_target }"
                      :style="{ paddingLeft: Math.max(node.depth - 1, 0) * 1.25 + 'rem' }"
                    >
                      <span v-if="node.depth > 1" aria-hidden="true">└ </span>
                      <span>{{ fopNodeLabel(node) }}</span>
                      <div v-if="node.is_leaf" class="kim-fop-node-topics">
                        <div v-if="node.topic_links?.length" class="kim-topic-links">
                          <router-link
                            v-for="link in node.topic_links"
                            :key="link.topic_id"
                            class="kim-topic-link"
                            :class="topicLinkClass(link)"
                            :to="{ path: '/theory', query: { topic_id: link.topic_id } }"
                            target="_blank"
                            rel="noopener noreferrer"
                            :title="topicLinkTitle(link)"
                            @click.stop
                          >
                            {{ link.code }}
                          </router-link>
                        </div>
                        <span v-else class="admin-hint">Нет связанных тем</span>
                      </div>
                    </li>
                  </ol>
                  <p v-else class="admin-hint">
                    Иерархия кода <code>{{ fopCode.code }}</code> не найдена в зафиксированной редакции ФОП.
                  </p>
                </div>
              </div>
              <p v-else class="admin-hint">У номера нет связанных кодов ФОП.</p>
            </td>
          </tr>
        </template>
      </tbody>
    </table>
  </div>
  <dialog ref="topicsDialog" class="admin-help-dialog" @click.self="closeTopics">
    <article>
      <header>
        <strong>Темы номера КИМ №{{ topicsKim?.number || '' }}</strong>
        <button type="button" class="admin-help-close" aria-label="Закрыть" @click="closeTopics">×</button>
      </header>
      <p v-if="topicsLoading" aria-busy="true">Загрузка...</p>
      <template v-else>
        <p v-if="topicsError" class="admin-error">{{ topicsError }}</p>
        <p v-if="topicsWeightSum > 1" class="admin-hint admin-hint--warn">
          Сумма весов связей больше 1: приоритеты повторения могут дублироваться между крупной темой и подтемами.
        </p>
        <p v-if="!allTopics.length" class="admin-empty">В треке учебного года нет тем.</p>
        <form v-else @submit.prevent="saveTopics">
          <table>
            <thead><tr><th>Тема</th><th>Связана</th><th>Вес</th></tr></thead>
            <tbody>
              <tr v-for="topic in allTopics" :key="topic.id">
                <td>{{ topicLabel(topic) }}</td>
                <td>
                  <input
                    type="checkbox"
                    :checked="selectedTopics[topic.id] !== undefined"
                    :disabled="topic.node_type === 'section' && selectedTopics[topic.id] === undefined"
                    :title="topic.node_type === 'section' ? 'Раздел нельзя связать с номером КИМ' : ''"
                    @change="toggleTopic(topic, $event.target.checked)"
                  />
                </td>
                <td>
                  <input
                    v-model.number="selectedTopics[topic.id]"
                    type="number"
                    step="0.001"
                    min="0"
                    :disabled="selectedTopics[topic.id] === undefined"
                  />
                </td>
              </tr>
            </tbody>
          </table>
          <button type="submit" :disabled="topicsBusy">{{ topicsBusy ? 'Сохранение...' : 'Сохранить' }}</button>
        </form>
      </template>
    </article>
  </dialog>
</template>
