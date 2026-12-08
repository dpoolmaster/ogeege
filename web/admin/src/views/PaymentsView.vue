<script setup>
import { onMounted, reactive, ref } from 'vue'
import { api } from '../api'

const items = ref([])
const exams = ref([])
const error = ref('')
const message = ref('')
const refund = reactive({ id: '', amount_kopecks: '', reason: '' })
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
    const data = await api('/admin/payments?' + params.toString())
    items.value = data.items || []
  } catch (err) {
    error.value = err.message
  }
}

async function refundPayment() {
  error.value = ''
  message.value = ''
  try {
    await api('/admin/payments/' + refund.id + '/refund', {
      method: 'POST',
      body: JSON.stringify({
        amount_kopecks: Number(refund.amount_kopecks),
        reason: refund.reason
      })
    })
    message.value = 'Возврат оформлен'
    refund.id = ''
    refund.amount_kopecks = ''
    refund.reason = ''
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

function date(value) {
  return value ? new Date(value).toLocaleDateString('ru-RU') : '—'
}

onMounted(async () => {
  await loadRefs()
  await load()
})
</script>

<template>
  <h2>Платежи</h2>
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
      Состояние
      <select v-model="filter.status">
        <option value="">Все</option>
        <option value="pending">Ожидает</option>
        <option value="succeeded">Оплачен</option>
        <option value="canceled">Отменён</option>
      </select>
    </label>
    <button type="submit">Фильтр</button>
  </form>
  <p v-if="items.length === 0" class="admin-empty">Платежей нет.</p>
  <table v-else>
    <thead>
      <tr><th>Дата</th><th>Тариф</th><th>Сумма</th><th>Состояние</th><th>Чек</th></tr>
    </thead>
    <tbody>
      <tr v-for="item in items" :key="item.id">
        <td>{{ date(item.created_at) }}</td>
        <td>{{ item.plan_title || item.order_id }}</td>
        <td>{{ money(item.amount_kopecks) }}</td>
        <td>{{ item.status }}</td>
        <td>{{ item.receipt_registration || '—' }}</td>
      </tr>
    </tbody>
  </table>
  <form class="admin-form" @submit.prevent="refundPayment">
    <h3>Возврат платежа</h3>
    <label>ID платежа <input v-model="refund.id" required /></label>
    <label>Сумма, копеек <input v-model="refund.amount_kopecks" type="number" min="1" required /></label>
    <label>Причина <input v-model="refund.reason" /></label>
    <button type="submit">Оформить возврат</button>
  </form>
</template>
