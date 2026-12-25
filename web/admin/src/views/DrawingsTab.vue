<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '../api'
import { drawingSourceLabel, illustrationKindLabel } from '../labels'
import HelpButton from '../components/HelpButton.vue'

const route = useRoute()
const router = useRouter()

const pageSizes = [10, 20, 50, 100]
const sourceFilters = [
  { value: '', label: 'Все источники' },
  { value: 'task', label: 'Задания' },
  { value: 'theory', label: 'Теория' },
  { value: 'manual', label: 'Вручную' }
]

function normalizeSource(value) {
  return value === 'task' || value === 'theory' || value === 'manual' ? value : ''
}

function normalizePage(value) {
  const page = Number.parseInt(value, 10)
  return Number.isFinite(page) && page >= 1 ? page : 1
}

function normalizePageSize(value) {
  const size = Number.parseInt(value, 10)
  return pageSizes.includes(size) ? size : 20
}

const taskText = ref('')
const fieldError = ref('')
const error = ref('')
const success = ref('')
const loading = ref(false)
const deleting = ref(false)
const copied = ref('')
const result = ref(null)

const items = ref([])
const total = ref(0)
const listLoading = ref(false)
const listError = ref('')
const listSuccess = ref('')
const deletingId = ref('')
const page = reactive({ page: 1, page_size: 20, source: '' })

const canGenerate = computed(() => taskText.value.trim() !== '' && !loading.value)

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / page.page_size)))

const pageItems = computed(() => {
  const last = totalPages.value
  const current = Math.min(Math.max(1, page.page), last)
  const wanted = new Set([1, last, current - 1, current, current + 1])
  const pages = [...wanted].filter((item) => item >= 1 && item <= last).sort((a, b) => a - b)
  const result = []
  let previous = 0
  for (const item of pages) {
    if (previous && item - previous > 1) result.push('…')
    result.push(item)
    previous = item
  }
  return result
})

function formatDate(value) {
  return value ? new Date(value).toLocaleString('ru-RU') : '—'
}

const usageStatusLabels = {
  draft: 'Черновик',
  published: 'Опубликовано',
  archived: 'Архив'
}

const usageKindLabels = {
  theory: 'Теория',
  tasks: 'Задание',
  task_versions: 'Старая версия задания'
}

const usageFieldLabels = {
  content_md: 'текст теории',
  statement_md: 'условие',
  reference_solution_md: 'эталонное решение',
  option_content_md: 'варианты ответов'
}

function usageStatusLabel(status) {
  return usageStatusLabels[status] || status || '—'
}

function usageLink(usage) {
  if (usage.kind === 'theory') {
    return { path: '/theory', query: { topic_id: usage.id } }
  }
  return { path: '/tasks', query: { task_id: usage.id } }
}

function usageLinkLabel(usage) {
  const kind = usageKindLabels[usage.kind] || usage.kind || 'Материал'
  const title = (usage.title || '').trim()
  return title ? `${kind}: ${title}` : kind
}

function usageFieldsLabel(fields) {
  return (fields || []).map((field) => usageFieldLabels[field] || field).join(', ')
}

function hasUsage(item) {
  return (item.usage?.length || 0) > 0 || (item.session_usage || 0) > 0
}

function usageKey(usage, index) {
  return `${usage.kind}:${usage.id}:${usage.version}:${index}`
}

// Просмотр рисунка целиком: сетка картинок не ограничивает ширину текста,
// поэтому в диалоге доступно и полное условие задачи, и кнопка копирования кода.
const viewer = reactive({ item: null })
const viewerDialog = ref(null)

function openViewer(item) {
  viewer.item = item
  viewerDialog.value?.showModal()
}

function closeViewer() {
  viewerDialog.value?.close()
  viewer.item = null
}

function closeViewerOnBackdrop(event) {
  if (event.target === viewerDialog.value) {
    closeViewer()
  }
}

function copyViewerCode() {
  if (viewer.item) {
    copyText(viewer.item.markdown, 'Код скопирован')
  }
}

async function copyText(text, message) {
  error.value = ''
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
    } else {
      const area = document.createElement('textarea')
      area.value = text
      area.setAttribute('readonly', '')
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.appendChild(area)
      area.select()
      document.execCommand('copy')
      document.body.removeChild(area)
    }
    listSuccess.value = message
  } catch (err) {
    error.value = 'Не удалось скопировать код: ' + (err.message || 'буфер обмена недоступен')
  }
}

function applyRouteQuery() {
  page.page = normalizePage(route.query.page)
  page.page_size = normalizePageSize(route.query.page_size)
  page.source = normalizeSource(route.query.source)
}

function queryForPage(value, source = page.source) {
  const query = { page: String(value), page_size: String(page.page_size) }
  if (source) {
    query.source = source
  }
  return query
}

function goToPage(value) {
  router.push({ query: queryForPage(value) })
}

function onPageSizeChange() {
  page.page = 1
  router.push({ query: queryForPage(1) })
}

function onSourceChange() {
  page.page = 1
  router.push({ query: queryForPage(1, page.source) })
}

async function loadList() {
  listError.value = ''
  listLoading.value = true
  const params = new URLSearchParams({
    page: String(page.page),
    page_size: String(page.page_size)
  })
  if (page.source) {
    params.set('source', page.source)
  }
  try {
    const data = await api('/admin/tools/drawings?' + params.toString())
    items.value = data.items || []
    total.value = data.total || 0
  } catch (err) {
    listError.value = err.message || 'Не удалось загрузить список рисунков'
  } finally {
    listLoading.value = false
  }
}

// После удаления последнего элемента страницы переходим на предыдущую,
// чтобы не оставаться на пустом экране.
async function reloadAfterDelete() {
  const remaining = Math.max(0, total.value - 1)
  const lastPage = Math.max(1, Math.ceil(remaining / page.page_size))
  if (page.page > lastPage) {
    goToPage(lastPage)
    return
  }
  await loadList()
}

async function generate() {
  fieldError.value = ''
  error.value = ''
  success.value = ''
  copied.value = ''
  listSuccess.value = ''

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
    await loadList()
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

async function removePreview() {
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
    await reloadAfterDelete()
  } catch (err) {
    error.value = err.message || 'Не удалось удалить рисунок'
  } finally {
    deleting.value = false
  }
}

async function removeItem(item) {
  if (!window.confirm('Удалить рисунок? Код в условии задания перестанет работать.')) {
    return
  }

  listError.value = ''
  listSuccess.value = ''
  deletingId.value = item.id
  try {
    await api('/admin/tools/drawings/' + item.id, { method: 'DELETE' })
    if (result.value && result.value.id === item.id) {
      result.value = null
    }
    listSuccess.value = 'Рисунок удалён'
    await reloadAfterDelete()
  } catch (err) {
    listError.value = err.message || 'Не удалось удалить рисунок'
  } finally {
    deletingId.value = ''
  }
}

watch(
  () => route.query,
  () => {
    applyRouteQuery()
    loadList()
  }
)

onMounted(() => {
  applyRouteQuery()
  loadList()
})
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
        <button
          type="button"
          class="drawings-zoom"
          aria-label="Открыть рисунок целиком"
          @click="openViewer({
            url: result.url,
            markdown: result.markdown,
            task_text: taskText,
            kind: result.kind,
            caption: result.caption,
            source: result.source
          })"
        >
          <img :src="result.url" :alt="result.caption || 'Сгенерированный рисунок'" />
        </button>
      </div>
      <p class="admin-hint">
        Вид: {{ illustrationKindLabel(result.kind) }} · Подпись: {{ result.caption }} ·
        Источник:
        <span class="drawings-badge" :class="'drawings-badge--' + (result.source || 'task')">
          {{ drawingSourceLabel(result.source) }}
        </span>
      </p>

      <h3>Код для вставки в Markdown</h3>
      <pre class="drawings-code" aria-label="Код для вставки в Markdown">{{ result.markdown }}</pre>
      <div class="admin-actions admin-actions-bar">
        <button type="button" class="backup-action" @click="copyMarkdown">Копировать код</button>
        <button type="button" class="secondary backup-action" :disabled="deleting" @click="removePreview">
          {{ deleting ? 'Удаление...' : 'Удалить рисунок' }}
        </button>
      </div>
      <p class="admin-hint">
        Вставьте строку в поле условия задания. Рисунок откроется у ученика без входа в систему.
      </p>
    </template>
  </article>

  <section class="admin-panel">
    <div class="admin-panel__head">
      <h3>Все рисунки</h3>
    </div>
    <p class="admin-hint">
      Список сгенерированных рисунков от новых к старым. Удаление убирает файл из хранилища и запись из базы.
    </p>

    <div class="drawings-filter">
      <label class="admin-wide">
        Источник
        <select v-model="page.source" @change="onSourceChange">
          <option v-for="filter in sourceFilters" :key="filter.value" :value="filter.value">
            {{ filter.label }}
          </option>
        </select>
      </label>
    </div>

    <p v-if="listError" class="admin-error" role="alert">{{ listError }}</p>
    <p v-if="listSuccess" class="admin-success" role="status">{{ listSuccess }}</p>
    <p v-if="listLoading" aria-busy="true">Загрузка...</p>
    <p v-else-if="items.length === 0" class="admin-empty">
      {{ page.source ? 'Рисунков с выбранным источником нет.' : 'Рисунков пока нет. Сгенерируйте первый в форме выше.' }}
    </p>
    <div v-else class="admin-table-scroll">
      <table>
        <thead>
          <tr>
            <th scope="col">Рисунок</th>
            <th scope="col">Вид и подпись</th>
            <th scope="col">Описание</th>
            <th scope="col">Используется в</th>
            <th scope="col">Создан</th>
            <th scope="col">Действия</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in items" :key="item.id">
            <td class="drawings-list-thumb">
              <button
                type="button"
                class="drawings-zoom"
                :aria-label="'Открыть рисунок целиком: ' + (item.caption || item.task_text)"
                @click="openViewer(item)"
              >
                <img :src="item.url" :alt="item.caption || 'Рисунок'" loading="lazy" />
              </button>
            </td>
            <td class="drawings-list-text">
              <span class="drawings-badge" :class="'drawings-badge--' + (item.source || 'task')">
                {{ drawingSourceLabel(item.source) }}
              </span>
              <strong class="drawings-list-kind">{{ illustrationKindLabel(item.kind) }}</strong>
              <span class="drawings-list-caption">{{ item.caption || '—' }}</span>
            </td>
            <td class="drawings-list-text">
              <button type="button" class="drawings-text-button" @click="openViewer(item)">
                {{ item.task_text || '—' }}
              </button>
            </td>
            <td class="drawings-usage-cell">
              <ul v-if="item.usage && item.usage.length" class="drawings-usage-list">
                <li v-for="(usage, index) in item.usage" :key="usageKey(usage, index)" class="drawings-usage-item">
                  <RouterLink class="drawings-usage-link" :to="usageLink(usage)">
                    {{ usageLinkLabel(usage) }}
                  </RouterLink>
                  <span class="drawings-usage-meta">
                    Версия {{ usage.version }} · {{ usageStatusLabel(usage.status) }}
                  </span>
                  <span v-if="usage.fields && usage.fields.length" class="drawings-usage-fields">
                    Поля: {{ usageFieldsLabel(usage.fields) }}
                  </span>
                </li>
              </ul>
              <p v-if="item.session_usage" class="drawings-usage-sessions">
                Снимки сессий обучения: {{ item.session_usage }}
              </p>
              <p v-if="!hasUsage(item)" class="drawings-usage-empty">Не используется</p>
            </td>
            <td>{{ formatDate(item.created_at) }}</td>
            <td>
              <button
                class="secondary"
                :disabled="deletingId === item.id"
                @click="removeItem(item)"
              >
                {{ deletingId === item.id ? 'Удаление...' : 'Удалить' }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div class="admin-pagination-bar">
      <label class="admin-pagination__size">
        На странице
        <select v-model.number="page.page_size" @change="onPageSizeChange">
          <option v-for="size in pageSizes" :key="size" :value="size">{{ size }}</option>
        </select>
      </label>
      <span class="admin-pagination__total">Всего: {{ total }}</span>
    </div>

    <nav v-if="totalPages > 1" class="admin-pagination admin-pagination--bottom" aria-label="Страницы рисунков">
      <template v-for="(entry, index) in pageItems" :key="index">
        <span v-if="entry === '…'" class="admin-pagination__gap" aria-hidden="true">…</span>
        <span v-else-if="entry === page.page" class="admin-pagination__link is-current" aria-current="page">{{ entry }}</span>
        <RouterLink v-else class="admin-pagination__link" :to="{ query: queryForPage(entry) }">{{ entry }}</RouterLink>
      </template>
    </nav>
  </section>

  <Teleport to="body">
    <dialog ref="viewerDialog" class="drawings-viewer-dialog" @close="viewer.item = null" @click="closeViewerOnBackdrop">
      <article v-if="viewer.item">
        <header>
          <strong>{{ viewer.item.caption || 'Рисунок' }}</strong>
          <button type="button" class="admin-help-close" aria-label="Закрыть" @click="closeViewer">×</button>
        </header>
        <div class="drawings-viewer__image">
          <img :src="viewer.item.url" :alt="viewer.item.caption || 'Рисунок'" />
        </div>
        <p class="admin-hint">
          Вид: {{ illustrationKindLabel(viewer.item.kind) }} ·
          Источник:
          <span class="drawings-badge" :class="'drawings-badge--' + (viewer.item.source || 'task')">
            {{ drawingSourceLabel(viewer.item.source) }}
          </span>
        </p>
        <div class="admin-actions admin-actions-bar">
          <a class="drawings-viewer__link" :href="viewer.item.url" target="_blank" rel="noopener">Открыть в новой вкладке</a>
          <button type="button" class="secondary" @click="copyViewerCode">Копировать код</button>
        </div>
        <h4 class="drawings-viewer__heading">Описание</h4>
        <p class="drawings-viewer__task">{{ viewer.item.task_text || '—' }}</p>
        <h4 class="drawings-viewer__heading">Код для вставки в Markdown</h4>
        <pre class="drawings-code" aria-label="Код для вставки в Markdown">{{ viewer.item.markdown }}</pre>
      </article>
    </dialog>
  </Teleport>
</template>
