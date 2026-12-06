<script setup>
import { onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import ErrorToast from '../components/ErrorToast.vue'

const items = ref([])
const subjects = ref([])
const error = ref('')
const actionError = ref('')
const actionDetails = ref([])
const form = reactive({ code: '', title: '', subject: 'math', subtopic_prompt_file: '' })
const editing = ref(null)
const editForm = reactive({ code: '', title: '', subject: 'math', subtopic_prompt_file: '' })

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
    form.subtopic_prompt_file = ''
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

function startEdit(item) {
  error.value = ''
  editing.value = item
  editForm.code = item.code
  editForm.title = item.title
  editForm.subject = item.subject
  editForm.subtopic_prompt_file = item.subtopic_prompt_file || ''
}

function cancelEdit() {
  editing.value = null
}

async function saveEdit() {
  if (!editing.value) return
  error.value = ''
  actionError.value = ''
  try {
    const payload = { ...editForm, subtopic_prompt_file: editForm.subtopic_prompt_file.trim() }
    await api(`/admin/exams/${editing.value.id}`, { method: 'PATCH', body: JSON.stringify(payload) })
    editing.value = null
    await load()
  } catch (err) {
    actionError.value = err.message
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
    <input v-model="form.subtopic_prompt_file" placeholder="prompts/themes-oge-math-rubriks-generator.md" />
    <button type="submit">Создать</button>
  </form>
  <table>
    <thead>
      <tr><th>Код</th><th>Название</th><th>Предмет</th><th>Файл промпта подтем</th><th>Статус</th><th></th></tr>
    </thead>
    <tbody>
      <tr v-for="item in items" :key="item.id">
        <td>{{ item.code }}</td>
        <td>{{ item.title }}</td>
        <td>{{ item.subject }}</td>
        <td>{{ item.subtopic_prompt_file || '—' }}</td>
        <td>{{ item.status }}</td>
        <td class="admin-actions">
          <button v-if="item.status !== 'published'" @click="publish(item)">Опубликовать</button>
          <button class="secondary" @click="startEdit(item)">Изменить</button>
          <button class="secondary" @click="remove(item)">Удалить</button>
        </td>
      </tr>
    </tbody>
  </table>

  <section v-if="editing">
    <h3>Изменение трека {{ editing.code }}</h3>
    <form class="admin-form" @submit.prevent="saveEdit">
      <label>
        Код
        <input v-model="editForm.code" required />
      </label>
      <label>
        Название
        <input v-model="editForm.title" required />
      </label>
      <label>
        Предмет
        <select v-model="editForm.subject" required>
          <option value="" disabled>Предмет</option>
          <option v-for="subject in subjects" :key="subject.Code" :value="subject.Code">{{ subject.Title }}</option>
        </select>
      </label>
      <label class="admin-wide">
        Файл промпта подтем
        <input v-model="editForm.subtopic_prompt_file" placeholder="prompts/themes-oge-math-rubriks-generator.md" />
        <small>Пустое значение отключает действие «Создать подтемы» для тем трека.</small>
      </label>
      <button type="submit">Сохранить</button>
      <button type="button" class="secondary" @click="cancelEdit">Отмена</button>
    </form>
  </section>
</template>