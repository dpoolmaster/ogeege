<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api'

const router = useRouter()
const items = ref([])
const query = ref('')
const error = ref('')
const roles = ref({})
const statuses = ref({})
const sessionsDialog = ref(null)
const sessionsUser = ref(null)
const sessions = ref([])
const sessionsLoading = ref(false)
const sessionsError = ref('')

const kindLabels = {
  diagnostic: 'Диагностика',
  practice: 'Практика',
  review: 'Работа над ошибками',
  mock: 'Пробник'
}

const sessionStatusLabels = {
  in_progress: 'В процессе',
  completed: 'Завершена'
}

function kindLabel(value) {
  return kindLabels[value] || value || '—'
}

function sessionStatusLabel(value) {
  return sessionStatusLabels[value] || value || '—'
}

function formatDate(value) {
  return value ? new Date(value).toLocaleString('ru-RU') : '—'
}

async function load() {
  error.value = ''
  try {
    const data = await api('/admin/users?limit=100&query=' + encodeURIComponent(query.value))
    items.value = data.items || []
    for (const item of items.value) {
      roles.value[item.id] = item.role
      statuses.value[item.id] = item.status
    }
  } catch (err) {
    error.value = err.message
  }
}

async function save(item) {
  error.value = ''
  try {
    await api(`/admin/users/${item.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ role: roles.value[item.id], status: statuses.value[item.id] })
    })
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function openSessions(item) {
  sessionsUser.value = item
  sessions.value = []
  sessionsError.value = ''
  sessionsLoading.value = true
  sessionsDialog.value?.showModal()
  try {
    const data = await api(`/admin/users/${item.id}/sessions?limit=50`)
    sessions.value = data.items || []
  } catch (err) {
    sessionsError.value = err.message
  } finally {
    sessionsLoading.value = false
  }
}

function closeSessions() {
  sessionsDialog.value?.close()
}

function openSession(id) {
  closeSessions()
  router.push('/sessions/' + id)
}

onMounted(load)
</script>

<template>
  <h2>Пользователи</h2>
  <p v-if="error" class="admin-error">{{ error }}</p>
  <form class="admin-form" @submit.prevent="load">
    <input v-model="query" placeholder="Email или ID" />
    <button type="submit">Найти</button>
  </form>
  <table>
    <thead><tr><th>Email</th><th>Роль</th><th>Статус</th><th>Сессии</th><th></th></tr></thead>
    <tbody>
      <tr v-for="item in items" :key="item.id">
        <td>{{ item.email }}</td>
        <td>
          <select v-model="roles[item.id]">
            <option value="student">student</option>
            <option value="parent">parent</option>
            <option value="methodist">methodist</option>
            <option value="admin">admin</option>
          </select>
        </td>
        <td>
          <select v-model="statuses[item.id]">
            <option value="unverified">unverified</option>
            <option value="active">active</option>
            <option value="blocked">blocked</option>
            <option value="anonymized">anonymized</option>
          </select>
        </td>
        <td><button type="button" class="secondary" @click="openSessions(item)">Сессии</button></td>
        <td><button @click="save(item)">Сохранить</button></td>
      </tr>
    </tbody>
  </table>
  <dialog ref="sessionsDialog" class="admin-help-dialog" @click.self="closeSessions">
    <article>
      <header>
        <strong>Сессии {{ sessionsUser?.email || '' }}</strong>
        <button type="button" class="admin-help-close" aria-label="Закрыть" @click="closeSessions">×</button>
      </header>
      <p v-if="sessionsLoading" aria-busy="true">Загрузка...</p>
      <p v-else-if="sessionsError" class="admin-error">{{ sessionsError }}</p>
      <p v-else-if="!sessions.length" class="admin-empty">Сессий нет.</p>
      <table v-else>
        <thead><tr><th>Начата</th><th>Тип</th><th>Статус</th><th>Балл</th><th></th></tr></thead>
        <tbody>
          <tr v-for="session in sessions" :key="session.id">
            <td>{{ formatDate(session.started_at) }}</td>
            <td>{{ kindLabel(session.kind) }}</td>
            <td>{{ sessionStatusLabel(session.status) }}</td>
            <td>{{ session.score_primary ?? '—' }}</td>
            <td><button type="button" class="secondary" @click="openSession(session.id)">Открыть</button></td>
          </tr>
        </tbody>
      </table>
    </article>
  </dialog>
</template>
