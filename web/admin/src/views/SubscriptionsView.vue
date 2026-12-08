<script setup>
import { onMounted, reactive, ref } from 'vue'
import { api } from '../api'

const items = ref([])
const exams = ref([])
const error = ref('')
const message = ref('')
const activation = reactive({ id: '', plan_id: '' })
const filter = reactive({ user_id: '', exam_id: '', status: '' })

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
  for (const key of Object.keys(filter)) {
    if (filter[key]) params.set(key, filter[key])
  }
  try {
    const data = await api('/admin/subscriptions?' + params.toString())
    items.value = data.items || []
  } catch (err) {
    error.value = err.message
  }
}

async function activate() {
  error.value = ''
  message.value = ''
  try {
    await api('/admin/subscriptions/' + activation.id + '/activate', {
      method: 'POST',
      body: JSON.stringify(activation.plan_id ? { plan_id: activation.plan_id } : {})
    })
    message.value = 'Подписка активирована'
    activation.id = ''
    activation.plan_id = ''
    await load()
  } catch (err) {
    error.value = err.message
  }
}

function date(value) {
  return value ? new Date(value).toLocaleDateString('ru-RU') : '—'
}

onMounted(async () => {
  await loadRefs()
  await load()
})
</script>

<template>
  <h2>Подписки</h2>
  <p v-if="error" class="admin-error">{{ error }}</p>
  <p v-if="message" class="admin-notice">{{ message }}</p>
  <form class="admin-form" @submit.prevent="load">
    <input v-model="filter.user_id" placeholder="ID пользователя" />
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
        <option value="active">Действует</option>
        <option value="canceled">Отменена</option>
      </select>
    </label>
    <button type="submit">Фильтр</button>
  </form>
  <p v-if="items.length === 0" class="admin-empty">Подписок нет.</p>
  <table v-else>
    <thead>
      <tr><th>Пользователь</th><th>Тариф</th><th>Состояние</th><th>Начало</th><th>Окончание</th></tr>
    </thead>
    <tbody>
      <tr v-for="item in items" :key="item.id">
        <td>{{ item.user_id || 'Обезличен' }}</td>
        <td>{{ item.plan_title || item.plan_id }}</td>
        <td>{{ item.status }}</td>
        <td>{{ date(item.started_at) }}</td>
        <td>{{ date(item.current_period_end) }}</td>
      </tr>
    </tbody>
  </table>
  <form class="admin-form" @submit.prevent="activate">
    <h3>Ручная активация</h3>
    <p class="admin-hint">Укажите ID подписки для продления или ID пользователя вместе с ID тарифа.</p>
    <label>ID подписки или пользователя <input v-model="activation.id" required /></label>
    <label>ID тарифа (необязательно) <input v-model="activation.plan_id" /></label>
    <button type="submit">Активировать</button>
  </form>
</template>
