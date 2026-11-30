<script setup>
import { onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import ErrorToast from '../components/ErrorToast.vue'

const items = ref([])
const subjects = ref([])
const error = ref('')
const actionError = ref('')
const actionDetails = ref([])
const form = reactive({ code: '', title: '', subject: 'math' })

async function load() {
  try {
    const data = await api('/admin/exams?limit=200')
    items.value = data.items || []
  } catch (err) {
    error.value = err.message
  }
}

async function loadSubjects() {
  try {
    const data = await api('/admin/subjects')
    subjects.value = data.items || []
  } catch (err) {
    error.value = err.message
  }
}

async function create() {
  error.value = ''
  try {
    await api('/admin/exams', { method: 'POST', body: JSON.stringify(form) })
    form.code = ''
    form.title = ''
    form.subject = 'math'
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function publish(item) {
  error.value = ''
  try {
    await api(`/admin/exams/${item.id}/publish`, { method: 'POST' })
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function remove(item) {
  error.value = ''
  actionError.value = ''
  actionDetails.value = []
  if (!window.confirm(`Удалить трек «${item.title}»?`)) return
  try {
    await api(`/admin/exams/${item.id}`, { method: 'DELETE' })
    await load()
  } catch (err) {
    actionError.value = err.message
    actionDetails.value = err.details || []
  }
}

onMounted(load)
onMounted(loadSubjects)
</script>

<template>
  <h2>Треки</h2>
  <ErrorToast :message="actionError" :details="actionDetails" @close="actionError = ''; actionDetails = []" />
  <p v-if="error" class="admin-error">{{ error }}</p>
  <form class="admin-form" @submit.prevent="create">
    <input v-model="form.code" placeholder="Код" required />
    <input v-model="form.title" placeholder="Название" required />
    <select v-model="form.subject" required>
      <option value="" disabled>Предмет</option>
      <option v-for="subject in subjects" :key="subject.Code" :value="subject.Code">{{ subject.Title }}</option>
    </select>
    <button type="submit">Создать</button>
  </form>
  <table>
    <thead>
      <tr><th>Код</th><th>Название</th><th>Предмет</th><th>Статус</th><th></th></tr>
    </thead>
    <tbody>
      <tr v-for="item in items" :key="item.id">
        <td>{{ item.code }}</td>
        <td>{{ item.title }}</td>
        <td>{{ item.subject }}</td>
        <td>{{ item.status }}</td>
        <td class="admin-actions">
          <button v-if="item.status !== 'published'" @click="publish(item)">Опубликовать</button>
          <button class="secondary" @click="remove(item)">Удалить</button>
        </td>
      </tr>
    </tbody>
  </table>
</template>
