<script setup>
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { api } from '../api'

const props = defineProps({
  kind: { type: String, default: 'database' },
  basePath: { type: String, default: '/admin/maintenance/backup' },
  title: { type: String, default: 'Резервное копирование базы данных' },
  showFormat: { type: Boolean, default: true },
  startLabel: { type: String, default: 'Создать копию сейчас' },
  emptyText: {
    type: String,
    default: 'Запусков ещё нет. Создайте первую копию вручную или дождитесь расписания.'
  }
})

const settings = reactive({
  kind: props.kind,
  enabled: true,
  time_of_day: props.kind === 'files' ? '03:30' : '03:00',
  timezone: 'Europe/Moscow',
  retention_days: 30,
  format: 'custom'
})
const settingsLoading = ref(true)
const settingsLoaded = ref(false)
const settingsSaving = ref(false)
const settingsError = ref('')
const settingsSuccess = ref('')
const fieldErrors = ref({})
const available = ref(true)
const unavailableReason = ref('')
const nextRunAt = ref(null)

const runs = ref([])
const runsLoading = ref(true)
const runsError = ref('')
const nextCursor = ref('')
const manualStarting = ref(false)
const actionError = ref('')
const actionSuccess = ref('')
const deletingId = ref('')

let pollTimer = null

const hasActiveRun = computed(() => runs.value.some((run) => run.status === 'pending' || run.status === 'running'))

const statusLabels = {
  pending: 'Ожидает',
  running: 'Выполняется',
  succeeded: 'Успешно',
  failed: 'Ошибка',
  interrupted: 'Прервано'
}

const triggerLabels = {
  manual: 'Вручную',
  scheduled: 'По расписанию'
}

function statusLabel(value) {
  return statusLabels[value] || value || '—'
}

function triggerLabel(value) {
  return triggerLabels[value] || value || '—'
}

function formatDate(value) {
  return value ? new Date(value).toLocaleString('ru-RU') : '—'
}

function formatDuration(seconds) {
  if (seconds === null || seconds === undefined) {
    return '—'
  }
  if (seconds < 60) {
    return seconds + ' с'
  }
  const minutes = Math.floor(seconds / 60)
  const rest = seconds % 60
  return minutes + ' мин ' + rest + ' с'
}

function formatSize(bytes) {
  if (bytes === null || bytes === undefined) {
    return '—'
  }
  if (bytes < 1024) {
    return bytes + ' Б'
  }
  if (bytes < 1024 * 1024) {
    return (bytes / 1024).toFixed(1) + ' КБ'
  }
  return (bytes / (1024 * 1024)).toFixed(1) + ' МБ'
}

function applySettings(data) {
  settings.kind = data.kind || props.kind
  settings.enabled = Boolean(data.enabled)
  settings.time_of_day = data.time_of_day || (props.kind === 'files' ? '03:30' : '03:00')
  settings.timezone = data.timezone || 'Europe/Moscow'
  settings.retention_days = data.retention_days || 30
  settings.format = data.format || 'custom'
  available.value = data.available !== false
  unavailableReason.value = data.unavailable_reason || ''
  nextRunAt.value = data.next_run_at || null
}

async function loadSettings() {
  settingsLoading.value = true
  settingsError.value = ''
  settingsLoaded.value = false
  try {
    applySettings(await api(props.basePath))
    settingsLoaded.value = true
  } catch (err) {
    settingsError.value = err.message
  } finally {
    settingsLoading.value = false
  }
}

async function saveSettings() {
  fieldErrors.value = {}
  settingsError.value = ''
  settingsSuccess.value = ''
  settingsSaving.value = true
  try {
    const data = await api(props.basePath, {
      method: 'PUT',
      body: JSON.stringify({
        enabled: settings.enabled,
        time_of_day: settings.time_of_day,
        timezone: settings.timezone,
        retention_days: Number(settings.retention_days),
        format: settings.format
      })
    })
    applySettings(data)
    settingsSuccess.value = 'Настройки сохранены'
  } catch (err) {
    fieldErrors.value = err.fields || {}
    settingsError.value = err.message
  } finally {
    settingsSaving.value = false
  }
}

function clearPoll() {
  if (pollTimer) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
}

function schedulePoll() {
  clearPoll()
  if (hasActiveRun.value) {
    pollTimer = setTimeout(async () => {
      await loadRuns(true)
    }, 3000)
  }
}

async function loadRuns(reset = true) {
  runsLoading.value = true
  runsError.value = ''
  const params = new URLSearchParams({ limit: '50' })
  if (!reset && nextCursor.value) {
    params.set('cursor', nextCursor.value)
  }
  try {
    const data = await api(props.basePath + '/runs?' + params.toString())
    const items = data.items || []
    if (reset) {
      runs.value = items
    } else {
      runs.value = runs.value.concat(items)
    }
    nextCursor.value = data.next_cursor || ''
  } catch (err) {
    runsError.value = err.message
  } finally {
    runsLoading.value = false
    schedulePoll()
  }
}

async function loadMore() {
  if (!nextCursor.value || runsLoading.value) {
    return
  }
  await loadRuns(false)
}

async function startRun() {
  actionError.value = ''
  actionSuccess.value = ''
  manualStarting.value = true
  try {
    await api(props.basePath + '/runs', { method: 'POST' })
    actionSuccess.value = 'Резервное копирование запущено'
    await loadRuns(true)
  } catch (err) {
    actionError.value = err.message
  } finally {
    manualStarting.value = false
  }
}

async function removeFile(run) {
  if (!window.confirm('Удалить файл резервной копии? Запись о запуске останется.')) {
    return
  }
  actionError.value = ''
  actionSuccess.value = ''
  deletingId.value = run.id
  try {
    await api(props.basePath + '/runs/' + run.id + '/file', { method: 'DELETE' })
    actionSuccess.value = 'Файл удалён'
    await loadRuns(true)
  } catch (err) {
    actionError.value = err.message
  } finally {
    deletingId.value = ''
  }
}

function downloadFile(run) {
  window.location.href = '/api' + props.basePath + '/runs/' + run.id + '/file'
}

onMounted(async () => {
  await loadSettings()
  await loadRuns(true)
})

onUnmounted(clearPoll)
</script>

<template>
  <p v-if="settingsLoading" aria-busy="true">Загрузка настроек...</p>
  <article v-else-if="!settingsLoaded" class="admin-panel" role="alert">
    <h3>Не удалось загрузить настройки</h3>
    <p class="admin-error">{{ settingsError }}</p>
    <button type="button" class="backup-action" @click="loadSettings">Повторить</button>
  </article>

  <template v-else>
    <article v-if="!available" class="admin-panel" role="alert">
      <h3>{{ title }} недоступно</h3>
      <p class="admin-error">{{ unavailableReason || 'Причина недоступности не указана' }}</p>
      <p>Остальные данные раздела доступны. Устраните причину в окружении сервера.</p>
    </article>

    <article class="admin-panel">
      <h3>Настройки</h3>
      <p v-if="settingsError" class="admin-error" role="alert">{{ settingsError }}</p>
      <p v-if="settingsSuccess" class="admin-success" role="status">{{ settingsSuccess }}</p>
      <form class="admin-form backup-form" @submit.prevent="saveSettings">
        <label class="admin-wide">
          <input v-model="settings.enabled" type="checkbox" />
          Включить ежедневное копирование
        </label>
        <label>
          Время запуска
          <input
            v-model="settings.time_of_day"
            type="time"
            required
            :aria-invalid="Boolean(fieldErrors.time_of_day)"
            :aria-describedby="fieldErrors.time_of_day ? 'backup-time-error' : undefined"
          />
        </label>
        <p v-if="fieldErrors.time_of_day" id="backup-time-error" class="admin-error">
          {{ fieldErrors.time_of_day }}
        </p>
        <label>
          Часовой пояс
          <input
            v-model="settings.timezone"
            type="text"
            required
            placeholder="Europe/Moscow"
            :aria-invalid="Boolean(fieldErrors.timezone)"
            :aria-describedby="fieldErrors.timezone ? 'backup-timezone-error' : undefined"
          />
        </label>
        <p v-if="fieldErrors.timezone" id="backup-timezone-error" class="admin-error">
          {{ fieldErrors.timezone }}
        </p>
        <label>
          Срок хранения, дней
          <input
            v-model.number="settings.retention_days"
            type="number"
            min="1"
            required
            :aria-invalid="Boolean(fieldErrors.retention_days)"
            :aria-describedby="fieldErrors.retention_days ? 'backup-retention-error' : undefined"
          />
        </label>
        <p v-if="fieldErrors.retention_days" id="backup-retention-error" class="admin-error">
          {{ fieldErrors.retention_days }}
        </p>
        <label v-if="showFormat">
          Формат дампа
          <select
            v-model="settings.format"
            :aria-invalid="Boolean(fieldErrors.format)"
            :aria-describedby="fieldErrors.format ? 'backup-format-error' : undefined"
          >
            <option value="custom">custom (.dump, pg_restore)</option>
            <option value="plain">plain (.sql, psql)</option>
          </select>
        </label>
        <p v-if="showFormat && fieldErrors.format" id="backup-format-error" class="admin-error">
          {{ fieldErrors.format }}
        </p>
        <p v-if="nextRunAt" class="admin-hint">Следующий запуск: {{ formatDate(nextRunAt) }}</p>
        <button type="submit" class="backup-action" :disabled="settingsSaving">
          {{ settingsSaving ? 'Сохранение...' : 'Сохранить настройки' }}
        </button>
      </form>
    </article>

    <article class="admin-panel">
      <div class="admin-actions admin-actions-bar">
        <button type="button" class="backup-action" :disabled="!available || manualStarting" @click="startRun">
          {{ manualStarting ? 'Запуск...' : startLabel }}
        </button>
        <span v-if="!available" class="admin-hint">Ручной запуск недоступен: {{ unavailableReason }}</span>
      </div>
      <p v-if="actionError" class="admin-error" role="alert">{{ actionError }}</p>
      <p v-if="actionSuccess" class="admin-success" role="status">{{ actionSuccess }}</p>

      <h3>Запуски</h3>
      <p v-if="runsLoading && runs.length === 0" aria-busy="true">Загрузка запусков...</p>
      <p v-else-if="runsError" class="admin-error" role="alert">
        {{ runsError }}
        <button type="button" class="secondary" @click="loadRuns(true)">Повторить</button>
      </p>
      <p v-else-if="runs.length === 0" class="admin-empty">
        {{ emptyText }}
      </p>

      <table v-else class="backup-table">
        <thead>
          <tr>
            <th scope="col">Начало</th>
            <th scope="col">Тип</th>
            <th scope="col">Статус</th>
            <th scope="col">Длительность</th>
            <th scope="col">Размер</th>
            <th v-if="kind === 'files'" scope="col">Объектов</th>
            <th scope="col">Файл</th>
            <th scope="col">Действия</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="run in runs" :key="run.id">
            <td>{{ formatDate(run.started_at || run.created_at) }}</td>
            <td>{{ triggerLabel(run.trigger) }}</td>
            <td>
              {{ statusLabel(run.status) }}
              <span v-if="run.error" class="admin-error backup-run-error" role="note">{{ run.error }}</span>
            </td>
            <td>{{ formatDuration(run.duration_seconds) }}</td>
            <td>{{ formatSize(run.size_bytes) }}</td>
            <td v-if="kind === 'files'">{{ run.object_count }}</td>
            <td>
              <template v-if="run.file_deleted_at">удалён</template>
              <template v-else-if="run.file_name">{{ run.file_name }}</template>
              <template v-else>—</template>
            </td>
            <td class="admin-actions">
              <button
                v-if="run.status === 'succeeded' && run.file_name && !run.file_deleted_at"
                type="button"
                class="secondary backup-action"
                @click="downloadFile(run)"
              >
                Скачать
              </button>
              <button
                v-if="run.status === 'succeeded' && run.file_name && !run.file_deleted_at"
                type="button"
                class="secondary backup-action"
                :disabled="deletingId === run.id"
                @click="removeFile(run)"
              >
                {{ deletingId === run.id ? 'Удаление...' : 'Удалить файл' }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>

      <button v-if="nextCursor" type="button" class="secondary" :disabled="runsLoading" @click="loadMore">
        Загрузить ещё
      </button>
    </article>
  </template>
</template>
