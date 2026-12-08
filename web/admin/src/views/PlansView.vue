<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { api } from '../api'

const items = ref([])
const exams = ref([])
const error = ref('')
const message = ref('')
const editing = ref(null)
const filter = reactive({ exam_id: '', status: '' })

const examTitles = computed(() => {
  const map = {}
  for (const exam of exams.value) map[exam.id] = exam.title
  return map
})

async function loadRefs() {
  try {
    const data = await api('/admin/exams?limit=200')
    exams.value = data.items || []
  } catch (err) {
    error.value = err.message
  }
}

async function load() {
  error.value = ''
  const params = new URLSearchParams()
  if (filter.exam_id) params.set('exam_id', filter.exam_id)
  if (filter.status) params.set('status', filter.status)
  try {
    const data = await api('/admin/plans?' + params.toString())
    items.value = data.items || []
  } catch (err) {
    error.value = err.message
  }
}

function startEdit(plan) {
  editing.value = {
    id: plan.id,
    title: plan.title,
    period: plan.period,
    price_kopecks: plan.price_kopecks,
    status: plan.status,
    features: (plan.features || []).join(', ')
  }
}

async function save() {
  error.value = ''
  message.value = ''
  const current = editing.value
  try {
    await api('/admin/plans/' + current.id, {
      method: 'PATCH',
      body: JSON.stringify({
        title: current.title,
        period: current.period,
        price_kopecks: Number(current.price_kopecks),
        status: current.status,
        features: current.features.split(',').map((item) => item.trim()).filter(Boolean)
      })
    })
    message.value = 'Тариф сохранён'
    editing.value = null
    await load()
  } catch (err) {
    error.value = err.message
  }
}

function money(kopecks) {
  const rubles = Math.floor(kopecks / 100)
  const rest = String(kopecks % 100).padStart(2, '0')
  return kopecks % 100 === 0 ? `${rubles} ₽` : `${rubles},${rest} ₽`
}

onMounted(async () => {
  await loadRefs()
  await load()
})
</script>

<template>
  <h2>Тарифы</h2>
  <p v-if="error" class="admin-error">{{ error }}</p>
  <p v-if="message" class="admin-notice">{{ message }}</p>
  <form class="admin-form" @submit.prevent="load">
    <label>
      Трек
      <select v-model="filter.exam_id">
        <option value="">Все</option>
        <option v-for="exam in exams" :key="exam.id" :value="exam.id">{{ exam.title }}</option>
      </select>
    </label>
    <label>
      Статус
      <select v-model="filter.status">
        <option value="">Все</option>
        <option value="draft">Черновик</option>
        <option value="published">Опубликован</option>
        <option value="archived">Архив</option>
      </select>
    </label>
    <button type="submit">Фильтр</button>
  </form>
  <p v-if="items.length === 0" class="admin-empty">Тарифов нет.</p>
  <table v-else>
    <thead>
      <tr><th>Код</th><th>Название</th><th>Трек</th><th>Период</th><th>Цена</th><th>Статус</th><th></th></tr>
    </thead>
    <tbody>
      <tr v-for="plan in items" :key="plan.id">
        <td>{{ plan.code }}</td>
        <td>{{ plan.title }}</td>
        <td>{{ plan.exam_id ? examTitles[plan.exam_id] || plan.exam_id : 'Все треки' }}</td>
        <td>{{ plan.period }}</td>
        <td>{{ money(plan.price_kopecks) }}</td>
        <td>{{ plan.status }}</td>
        <td><button type="button" class="secondary" @click="startEdit(plan)">Изменить</button></td>
      </tr>
    </tbody>
  </table>
  <form v-if="editing" class="admin-form" @submit.prevent="save">
    <h3>Изменение тарифа</h3>
    <label>Название <input v-model="editing.title" required /></label>
    <label>
      Период
      <select v-model="editing.period">
        <option value="none">Без периода</option>
        <option value="month">Месяц</option>
        <option value="year">Год</option>
      </select>
    </label>
    <label>Цена, копеек <input v-model="editing.price_kopecks" type="number" min="0" required /></label>
    <label>
      Статус
      <select v-model="editing.status">
        <option value="draft">Черновик</option>
        <option value="published">Опубликован</option>
        <option value="archived">Архив</option>
      </select>
    </label>
    <label>Возможности (через запятую) <input v-model="editing.features" /></label>
    <div class="admin-actions">
      <button type="submit">Сохранить</button>
      <button type="button" class="secondary" @click="editing = null">Отмена</button>
    </div>
  </form>
</template>
