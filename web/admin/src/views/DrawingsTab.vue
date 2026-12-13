<script setup>
import { computed, ref } from 'vue'
import { api } from '../api'
import HelpButton from '../components/HelpButton.vue'

const taskText = ref('')
const fieldError = ref('')
const error = ref('')
const success = ref('')
const loading = ref(false)
const deleting = ref(false)
const copied = ref('')
const result = ref(null)

const canGenerate = computed(() => taskText.value.trim() !== '' && !loading.value)

async function generate() {
  fieldError.value = ''
  error.value = ''
  success.value = ''
  copied.value = ''

  if (taskText.value.trim() === '') {
    fieldError.value = 'Введите условие задачи'
    return
  }

  loading.value = true
  try {
    result.value = await api('/admin/tools/drawings', {
      method: 'POST',
      body: JSON.stringify({ task_text: taskText.value })
    })
    success.value = 'Рисунок готов'
  } catch (err) {
    error.value = err.message || 'Не удалось сгенерировать рисунок'
    if (err.fields && err.fields.task_text) {
      fieldError.value = err.fields.task_text
    }
  } finally {
    loading.value = false
  }
}

async function copyMarkdown() {
  if (!result.value) {
    return
  }
  copied.value = ''
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(result.value.markdown)
    } else {
      const area = document.createElement('textarea')
      area.value = result.value.markdown
      area.setAttribute('readonly', '')
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.appendChild(area)
      area.select()
      document.execCommand('copy')
      document.body.removeChild(area)
    }
    copied.value = 'Код скопирован'
  } catch (err) {
    error.value = 'Не удалось скопировать код: ' + (err.message || 'буфер обмена недоступен')
  }
}

async function remove() {
  if (!result.value) {
    return
  }
  if (!window.confirm('Удалить рисунок? Код в условии задания перестанет работать.')) {
    return
  }

  error.value = ''
  success.value = ''
  deleting.value = true
  try {
    await api('/admin/tools/drawings/' + result.value.id, { method: 'DELETE' })
    result.value = null
    success.value = 'Рисунок удалён'
  } catch (err) {
    error.value = err.message || 'Не удалось удалить рисунок'
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <article class="admin-panel">
    <div class="admin-panel__head">
      <h3>Рисунок к задаче</h3>
      <HelpButton section="admin-tools-picturess" inline />
    </div>
    <p class="admin-hint">
      Инструмент формирует SVG по условию задачи. Для работы нужны включённый AI и установленный MetaPost на сервере.
    </p>

    <form class="admin-form admin-form--prompt drawings-form" @submit.prevent="generate">
      <label class="admin-wide">
        Условие задачи
        <textarea
          v-model="taskText"
          rows="8"
          required
          placeholder="Например: в треугольнике ABC угол C равен 90°, AC = 3, BC = 4. Найдите гипотенузу."
          :aria-invalid="Boolean(fieldError)"
          :aria-describedby="fieldError ? 'drawings-task-error' : undefined"
          :disabled="loading"
        ></textarea>
      </label>
      <p v-if="fieldError" id="drawings-task-error" class="admin-error">{{ fieldError }}</p>
      <div class="admin-actions admin-actions-bar">
        <button type="submit" class="backup-action" :disabled="!canGenerate">
          {{ loading ? 'Генерация...' : 'Генерировать' }}
        </button>
        <span v-if="loading" class="admin-hint" aria-live="polite">Модель строит код, затем MetaPost рисует SVG. Это может занять несколько секунд.</span>
      </div>
    </form>

    <p v-if="error" class="admin-error" role="alert">{{ error }}</p>
    <p v-if="success" class="admin-success" role="status">{{ success }}</p>
    <p v-if="copied" class="admin-success" role="status">{{ copied }}</p>

    <template v-if="result">
      <h3>Предпросмотр</h3>
      <div class="drawings-preview">
        <img :src="result.url" alt="Сгенерированный рисунок к задаче" />
      </div>

      <h3>Код для вставки в Markdown</h3>
      <pre class="drawings-code" aria-label="Код для вставки в Markdown">{{ result.markdown }}</pre>
      <div class="admin-actions admin-actions-bar">
        <button type="button" class="backup-action" @click="copyMarkdown">Копировать код</button>
        <button type="button" class="secondary backup-action" :disabled="deleting" @click="remove">
          {{ deleting ? 'Удаление...' : 'Удалить рисунок' }}
        </button>
      </div>
      <p class="admin-hint">
        Вставьте строку в поле условия задания. Рисунок откроется у ученика без входа в систему.
      </p>
    </template>
  </article>
</template>
