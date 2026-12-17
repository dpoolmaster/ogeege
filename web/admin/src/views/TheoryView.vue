<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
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

const selected = computed(() => items.value.find((item) => item.id === selectedId.value) || null)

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
  content.value = item.content_md || ''
  selectedId.value = item.id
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
  } catch (err) {
    error.value = err.message
  }
}

async function updateVersion() {
  if (!selected.value) {
    return
  }
  error.value = ''
  try {
    await api(`/admin/theory/${selected.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ content_md: content.value })
    })
    await loadVersions()
  } catch (err) {
    error.value = err.message
  }
}

async function publish(item) {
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
    <p v-if="error" class="admin-error">{{ error }}</p>
    <div ref="topicBar" class="theory-topic-bar">
      <form class="admin-form" @submit.prevent="changeTopic">
        <div class="admin-field">
          <span id="theory-topic-label">Тема</span>
          <TopicSelect v-model="topicId" :groups="groups" aria-labelledby="theory-topic-label" @change="changeTopic" />
        </div>
        <button type="submit">Загрузить версии</button>
      </form>
    </div>
    <Editor v-model="content" />
    <div class="admin-actions admin-actions-bar">
      <button :disabled="!topicId" @click="create">Создать версию</button>
      <button v-if="selected && selected.status === 'draft'" @click="updateVersion">Сохранить изменения</button>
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
          <td><button v-if="item.status !== 'published'" @click.stop="publish(item)">Опубликовать</button></td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
