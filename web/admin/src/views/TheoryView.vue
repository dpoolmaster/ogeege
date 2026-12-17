<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import { illustrationKindLabel } from '../labels'
import { orderTopicsForTree, topicOptionLabel } from '../topics'
import Editor from '../components/Editor.vue'
import TopicSelect from '../components/TopicSelect.vue'

const route = useRoute()
const router = useRouter()

const items = ref([])
const error = ref('')
const topicId = ref('')
const content = ref('')
const selectedId = ref('')
const exams = ref([])
const topics = ref([])
const topicBar = ref(null)
const topicBarHeight = ref(0)
let topicBarObserver = null

const generating = ref(false)
const generatingIndex = ref(-1)
const generationProgress = ref('')
const generationError = ref({ index: null, message: '' })

const selected = computed(() => items.value.find((item) => item.id === selectedId.value) || null)

const illustrations = computed(() => {
  const item = selected.value
  if (!item || item.status !== 'draft') {
    return []
  }
  return Array.isArray(item.illustrations) ? item.illustrations : []
})

const groups = computed(() => {
  const byExam = new Map()
  for (const topic of topics.value) {
    if (!byExam.has(topic.exam_id)) {
      byExam.set(topic.exam_id, [])
    }
    byExam.get(topic.exam_id).push(topic)
  }

  return exams.value
    .map((exam) => ({
      id: exam.id,
      title: exam.title,
      options: toOptions(orderTopicsForTree(byExam.get(exam.id) || []))
    }))
    .filter((group) => group.options.length > 0)
})

// toOptions добавляет к подписи отступ по уровню дерева: раздел — без
// отступа, крупная тема и подтема — со сдвигом. Крупные темы выделяются
// полужирным, как в разделе «Темы».
function toOptions(sorted) {
  return sorted.map((topic) => ({
    id: topic.id,
    label: topicOptionLabel(topic),
    bold: topic.node_type === 'topic'
  }))
}

async function loadCatalog() {
  error.value = ''
  try {
    const examData = await api('/admin/exams?limit=200')
    exams.value = examData.items || []

    const all = []
    let cursor = ''
    for (;;) {
      const params = new URLSearchParams({ limit: '200' })
      if (cursor) {
        params.set('cursor', cursor)
      }
      const data = await api('/admin/topics?' + params.toString())
      all.push(...(data.items || []))
      if (!data.next_cursor) {
        break
      }
      cursor = data.next_cursor
    }
    topics.value = all
  } catch (err) {
    error.value = err.message
  }
}

async function loadVersions() {
  const data = await api(`/admin/theory?topic_id=${topicId.value}`)
  items.value = data.items || []
}

async function loadActive() {
  try {
    const active = await api(`/admin/theory/active?topic_id=${topicId.value}`)
    content.value = active.content_md || ''
    selectedId.value = active.id || ''
  } catch (err) {
    if (err.status !== 404) {
      throw err
    }
    content.value = ''
    selectedId.value = ''
  }
}

async function load() {
  if (!topicId.value) {
    return
  }
  error.value = ''
  generationError.value = { index: null, message: '' }
  try {
    await loadVersions()
    await loadActive()
  } catch (err) {
    error.value = err.message
  }
}

async function loadDraft(draft) {
  if (!topicId.value) {
    return
  }
  error.value = ''
  generationError.value = { index: null, message: '' }
  try {
    await loadVersions()
    content.value = draft
    selectedId.value = ''
  } catch (err) {
    error.value = err.message
  }
}

function changeTopic() {
  if (!topicId.value) {
    return
  }
  router.replace({ query: { ...route.query, topic_id: topicId.value } })
  load()
}

function selectVersion(item) {
  if (generating.value) {
    return
  }
  content.value = item.content_md || ''
  selectedId.value = item.id
  generationError.value = { index: null, message: '' }
}

async function create() {
  error.value = ''
  try {
    const created = await api('/admin/theory', {
      method: 'POST',
      body: JSON.stringify({ topic_id: topicId.value, content_md: content.value })
    })
    selectedId.value = created.id
    await loadVersions()
    if (created.content_md !== content.value) {
      content.value = created.content_md || ''
    }
  } catch (err) {
    error.value = err.message
  }
}

async function saveDraftEdits() {
  if (!selected.value || selected.value.status !== 'draft') {
    return false
  }
  if (content.value === (selected.value.content_md || '')) {
    return true
  }
  try {
    const updated = await api(`/admin/theory/${selected.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ content_md: content.value })
    })
    await loadVersions()
    if (updated.content_md !== content.value) {
      content.value = updated.content_md || ''
    }
    return true
  } catch (err) {
    error.value = err.message
    return false
  }
}

async function updateVersion() {
  if (!selected.value || generating.value) {
    return
  }
  error.value = ''
  try {
    const updated = await api(`/admin/theory/${selected.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ content_md: content.value })
    })
    await loadVersions()
    if (updated.content_md !== content.value) {
      content.value = updated.content_md || ''
    }
  } catch (err) {
    error.value = err.message
  }
}

async function generateIllustration(index) {
  if (generating.value || !selected.value || selected.value.status !== 'draft') {
    return
  }
  error.value = ''
  generationError.value = { index: null, message: '' }
  generating.value = true
  generatingIndex.value = index
  generationProgress.value = 'Сохранение черновика...'
  try {
    if (!(await saveDraftEdits())) {
      return
    }
    const markers = illustrations.value
    if (index < 0 || index >= markers.length) {
      generationError.value = { index: null, message: 'Маркер иллюстрации не найден: обновите черновик' }
      return
    }
    generationProgress.value = `Иллюстрация ${index + 1} из ${markers.length}`
    const response = await api(`/admin/theory/${selected.value.id}/illustrations`, {
      method: 'POST',
      body: JSON.stringify({ index })
    })
    content.value = response.content_md || ''
    await loadVersions()
  } catch (err) {
    generationError.value = {
      index,
      message: err.message || 'Не удалось сгенерировать иллюстрацию'
    }
  } finally {
    generating.value = false
    generatingIndex.value = -1
    generationProgress.value = ''
  }
}

async function generateAllIllustrations() {
  if (generating.value || !selected.value || selected.value.status !== 'draft') {
    return
  }
  error.value = ''
  generationError.value = { index: null, message: '' }
  generating.value = true
  generationProgress.value = 'Сохранение черновика...'
  try {
    if (!(await saveDraftEdits())) {
      return
    }
    const initial = illustrations.value.length
    if (initial === 0) {
      return
    }
    let generated = 0
    for (;;) {
      if (!illustrations.value.length) {
        break
      }
      generationProgress.value = `Иллюстрация ${generated + 1} из ${initial}`
      try {
        const response = await api(`/admin/theory/${selected.value.id}/illustrations`, {
          method: 'POST',
          body: JSON.stringify({ index: 0 })
        })
        content.value = response.content_md || ''
        generated += 1
        await loadVersions()
        const remaining = Number.isInteger(response.remaining)
          ? response.remaining
          : (response.illustrations || []).length
        if (remaining === 0) {
          break
        }
      } catch (err) {
        generationError.value = {
          index: 0,
          message: err.message || 'Не удалось сгенерировать иллюстрацию'
        }
        break
      }
    }
  } finally {
    generating.value = false
    generatingIndex.value = -1
    generationProgress.value = ''
  }
}

function retryFailedIllustration() {
  const index = generationError.value.index
  if (index === null || index < 0) {
    return
  }
  generateIllustration(index)
}

async function publish(item) {
  if (generating.value) {
    return
  }
  error.value = ''
  try {
    await api(`/admin/theory/${item.id}/publish`, { method: 'POST' })
    await loadVersions()
  } catch (err) {
    error.value = err.message
  }
}

function updateTopicBarHeight() {
  topicBarHeight.value = topicBar.value?.offsetHeight || 0
}

onMounted(async () => {
  updateTopicBarHeight()
  topicBarObserver = new ResizeObserver(updateTopicBarHeight)
  if (topicBar.value) {
    topicBarObserver.observe(topicBar.value)
  }
  await loadCatalog()
  const initial = route.query.topic_id
  if (typeof initial === 'string' && initial) {
    topicId.value = initial
    const draft = window.history.state?.theoryDraft
    if (typeof draft === 'string' && draft) {
      await loadDraft(draft)
    } else {
      await load()
    }
  }
})

onBeforeUnmount(() => {
  topicBarObserver?.disconnect()
})
</script>

<template>
  <div class="theory-page" :style="{ '--theory-topic-bar-height': `${topicBarHeight}px` }">
    <h2>Теория</h2>
    <p v-if="error" class="admin-error" role="alert">{{ error }}</p>
    <div ref="topicBar" class="theory-topic-bar">
      <form class="admin-form" @submit.prevent="changeTopic">
        <div class="admin-field">
          <span id="theory-topic-label">Тема</span>
          <TopicSelect v-model="topicId" :groups="groups" aria-labelledby="theory-topic-label" @change="changeTopic" />
        </div>
        <button type="submit" :disabled="generating">Загрузить версии</button>
      </form>
    </div>
    <Editor v-model="content" :disabled="generating" />

    <section
      v-if="selected && selected.status === 'draft' && illustrations.length > 0"
      class="theory-illustrations"
      aria-label="Иллюстрации"
    >
      <div class="theory-illustrations__head">
        <h3>Иллюстрации ({{ illustrations.length }})</h3>
        <button
          type="button"
          class="backup-action"
          :disabled="generating"
          @click="generateAllIllustrations"
        >
          {{ generating ? 'Выполняется...' : 'Сгенерировать все' }}
        </button>
      </div>
      <p v-if="generating" class="admin-hint" role="status" aria-live="polite">{{ generationProgress }}</p>
      <p v-if="generationError.index === null && generationError.message" class="admin-error" role="alert">
        {{ generationError.message }}
        <button type="button" class="secondary" :disabled="generating" @click="retryFailedIllustration">
          Повторить
        </button>
      </p>
      <ul class="theory-illustrations__list">
        <li v-for="item in illustrations" :key="item.index" class="theory-illustrations__item">
          <div class="theory-illustrations__meta">
            <strong>{{ illustrationKindLabel(item.kind) }}</strong>
            <span>{{ item.caption || 'Подпись не заполнена' }}</span>
          </div>
          <p class="admin-hint">{{ item.brief || 'Описание не заполнено' }}</p>
          <p
            v-if="generationError.index === item.index && generationError.message"
            class="admin-error"
            role="alert"
          >
            {{ generationError.message }}
          </p>
          <button
            type="button"
            :disabled="generating"
            @click="generateIllustration(item.index)"
          >
            {{
              generatingIndex === item.index
                ? 'Генерация...'
                : generationError.index === item.index
                  ? 'Повторить'
                  : 'Сгенерировать'
            }}
          </button>
        </li>
      </ul>
    </section>

    <div class="admin-actions admin-actions-bar">
      <button :disabled="!topicId || generating" @click="create">Создать версию</button>
      <button v-if="selected && selected.status === 'draft'" :disabled="generating" @click="updateVersion">
        Сохранить изменения
      </button>
    </div>
    <table>
      <thead><tr><th>Версия</th><th>Статус</th><th></th></tr></thead>
      <tbody>
        <tr
          v-for="item in items"
          :key="item.id"
          class="theory-row"
          :class="{ selected: item.id === selectedId }"
          @click="selectVersion(item)"
        >
          <td>{{ item.version }}</td>
          <td>{{ item.status }}</td>
          <td>
            <button v-if="item.status !== 'published'" :disabled="generating" @click.stop="publish(item)">
              Опубликовать
            </button>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
