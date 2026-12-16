<script setup>
import { onMounted, reactive, ref } from 'vue'
import { api } from '../api'
import ErrorToast from '../components/ErrorToast.vue'

const items = ref([])
const subjects = ref([])
const error = ref('')
const actionError = ref('')
const actionDetails = ref([])
const form = reactive({
  code: '',
  title: '',
  subject: 'math',
  subtopic_prompt_file: '',
  theory_prompt_file: '',
  target_grade: '',
})
const formErrors = ref({})
const editing = ref(null)
const editForm = reactive({
  code: '',
  title: '',
  subject: 'math',
  subtopic_prompt_file: '',
  theory_prompt_file: '',
  target_grade: '',
})
const editErrors = ref({})

function examPayload(source) {
  const grade = source.target_grade
  return {
    ...source,
    subtopic_prompt_file: (source.subtopic_prompt_file || '').trim(),
    theory_prompt_file: (source.theory_prompt_file || '').trim(),
    target_grade: grade === '' || grade === null || grade === undefined ? null : Number(grade),
  }
}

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
  formErrors.value = {}
  try {
    await api('/admin/exams', { method: 'POST', body: JSON.stringify(examPayload(form)) })
    form.code = ''
    form.title = ''
    form.subject = 'math'
    form.subtopic_prompt_file = ''
    form.theory_prompt_file = ''
    form.target_grade = ''
    await load()
  } catch (err) {
    error.value = err.message
    formErrors.value = err.fields || {}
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
  editErrors.value = {}
  editing.value = item
  editForm.code = item.code
  editForm.title = item.title
  editForm.subject = item.subject
  editForm.subtopic_prompt_file = item.subtopic_prompt_file || ''
  editForm.theory_prompt_file = item.theory_prompt_file || ''
  editForm.target_grade = item.target_grade ?? ''
}

function cancelEdit() {
  editing.value = null
  editErrors.value = {}
}

async function saveEdit() {
  if (!editing.value) return
  error.value = ''
  actionError.value = ''
  editErrors.value = {}
  try {
    await api(`/admin/exams/${editing.value.id}`, { method: 'PATCH', body: JSON.stringify(examPayload(editForm)) })
    editing.value = null
    await load()
  } catch (err) {
    actionError.value = err.message
    editErrors.value = err.fields || {}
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
    <label>
      Файл промпта подтем
      <input v-model="form.subtopic_prompt_file" placeholder="prompts/themes-oge-math-rubriks-generator.md" />
      <small v-if="formErrors.subtopic_prompt_file" class="admin-error" role="alert">{{ formErrors.subtopic_prompt_file }}</small>
    </label>
    <label>
      Файл промпта теории
      <input v-model="form.theory_prompt_file" placeholder="prompts/theory-generator.md" />
      <small v-if="formErrors.theory_prompt_file" class="admin-error" role="alert">{{ formErrors.theory_prompt_file }}</small>
    </label>
    <label>
      Целевой класс
      <input v-model.number="form.target_grade" type="number" min="1" max="11" placeholder="1–11" />
      <small v-if="formErrors.target_grade" class="admin-error" role="alert">{{ formErrors.target_grade }}</small>
    </label>
    <button type="submit">Создать</button>
  </form>
  <table>
    <thead>
      <tr><th>Код</th><th>Название</th><th>Предмет</th><th>Файл промпта подтем</th><th>Файл промпта теории</th><th>Целевой класс</th><th>Статус</th><th></th></tr>
    </thead>
    <tbody>
      <tr v-for="item in items" :key="item.id">
        <td>{{ item.code }}</td>
        <td>{{ item.title }}</td>
        <td>{{ item.subject }}</td>
        <td>{{ item.subtopic_prompt_file || '—' }}</td>
        <td>{{ item.theory_prompt_file || '—' }}</td>
        <td>{{ item.target_grade ?? '—' }}</td>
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
        <small v-if="editErrors.subtopic_prompt_file" class="admin-error" role="alert">{{ editErrors.subtopic_prompt_file }}</small>
      </label>
      <label class="admin-wide">
        Файл промпта теории
        <input v-model="editForm.theory_prompt_file" placeholder="prompts/theory-generator.md" />
        <small>Пустое значение отключает действие «Сгенерировать теорию» для тем трека.</small>
        <small v-if="editErrors.theory_prompt_file" class="admin-error" role="alert">{{ editErrors.theory_prompt_file }}</small>
      </label>
      <label>
        Целевой класс
        <input v-model.number="editForm.target_grade" type="number" min="1" max="11" placeholder="1–11" />
        <small>От 1 до 11. Используется, если у темы и её предков класс не задан.</small>
        <small v-if="editErrors.target_grade" class="admin-error" role="alert">{{ editErrors.target_grade }}</small>
      </label>
      <button type="submit">Сохранить</button>
      <button type="button" class="secondary" @click="cancelEdit">Отмена</button>
    </form>
  </section>
</template>