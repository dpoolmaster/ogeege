<script setup>
import { onMounted, reactive, ref } from 'vue'
import { api } from '../api'

const items = ref([])
const loading = ref(true)
const error = ref('')
const testError = ref('')
const testResult = ref(null)
const testingId = ref('')
const form = reactive({
  code: '',
  subject: '',
  answer_kind: '',
  system_prompt: '',
  user_prompt: '',
  response_schema: ''
})
const testForm = reactive({
  statement_md: '',
  reference_solution_md: '',
  answer: '',
  max_points: 2,
  criteria: '[{"code":"C1","description":"Обоснованное решение","max_points":2}]'
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const data = await api('/admin/prompts?limit=200')
    items.value = data.items || []
  } catch (err) {
    error.value = err.message
  } finally {
    loading.value = false
  }
}

async function createVersion() {
  error.value = ''
  try {
    const payload = { ...form }
    if (payload.response_schema) {
      payload.response_schema = JSON.parse(payload.response_schema)
    } else {
      delete payload.response_schema
    }
    await api('/admin/prompts', { method: 'POST', body: JSON.stringify(payload) })
    form.code = ''
    form.subject = ''
    form.answer_kind = ''
    form.system_prompt = ''
    form.user_prompt = ''
    form.response_schema = ''
    await load()
  } catch (err) {
    error.value = err.message
  }
}

async function activate(item) {
  error.value = ''
  try {
    await api(`/admin/prompts/${item.id}/activate`, { method: 'POST' })
    await load()
  } catch (err) {
    error.value = err.message
  }
}

function startTest(item) {
  testingId.value = item.id
  testResult.value = null
  testError.value = ''
}

async function runTest() {
  testError.value = ''
  testResult.value = null
  try {
    const criteria = JSON.parse(testForm.criteria)
    const data = await api(`/admin/prompts/${testingId.value}/test`, {
      method: 'POST',
      body: JSON.stringify({ ...testForm, criteria })
    })
    testResult.value = data
  } catch (err) {
    testError.value = err.message
  }
}

onMounted(load)
</script>

<template>
  <h2>Промпты</h2>
  <p v-if="error" class="admin-error">{{ error }}</p>
  <p v-if="loading" aria-busy="true">Загрузка...</p>
  <template v-else>
    <form class="admin-form" @submit.prevent="createVersion">
      <label>Код <input v-model="form.code" required placeholder="check_extended_answer" /></label>
      <label>Предмет <input v-model="form.subject" placeholder="math или пусто" /></label>
      <label>Тип ответа <input v-model="form.answer_kind" placeholder="extended или пусто" /></label>
      <label>Системная часть <textarea v-model="form.system_prompt" required></textarea></label>
      <label>Пользовательская часть <textarea v-model="form.user_prompt" required></textarea></label>
      <label>Схема ответа (JSON) <textarea v-model="form.response_schema" placeholder='{"type":"object"}'></textarea></label>
      <button type="submit">Создать черновик версии</button>
    </form>

    <p v-if="items.length === 0">Шаблонов пока нет. Создайте первую версию.</p>
    <table v-else>
      <thead><tr><th>Код</th><th>Версия</th><th>Предмет</th><th>Тип ответа</th><th>Статус</th><th></th></tr></thead>
      <tbody>
        <tr v-for="item in items" :key="item.id">
          <td>{{ item.code }}</td>
          <td>{{ item.version }}</td>
          <td>{{ item.subject || '—' }}</td>
          <td>{{ item.answer_kind || '—' }}</td>
          <td>{{ item.status }}</td>
          <td class="admin-actions">
            <button v-if="item.status !== 'active'" @click="activate(item)">Активировать</button>
            <button @click="startTest(item)">Тестовый запуск</button>
          </td>
        </tr>
      </tbody>
    </table>

    <section v-if="testingId">
      <h3>Тестовый запуск версии</h3>
      <form class="admin-form" @submit.prevent="runTest">
        <label>Условие <textarea v-model="testForm.statement_md" required></textarea></label>
        <label>Эталонное решение <textarea v-model="testForm.reference_solution_md" required></textarea></label>
        <label>Ответ ученика <textarea v-model="testForm.answer" required></textarea></label>
        <label>Максимальный балл <input v-model.number="testForm.max_points" type="number" min="0" step="0.5" required /></label>
        <label>Критерии (JSON) <textarea v-model="testForm.criteria" required></textarea></label>
        <button type="submit">Запустить</button>
      </form>
      <p v-if="testError" class="admin-error">{{ testError }}</p>
      <pre v-if="testResult">{{ JSON.stringify(testResult, null, 2) }}</pre>
    </section>
  </template>
</template>
