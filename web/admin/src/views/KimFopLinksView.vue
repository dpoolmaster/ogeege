<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { api } from '../api'

const exams = ref([])
const examYears = ref([])
const selectedExam = ref('')
const selectedYear = ref('')
const view = ref(null)
const loading = ref(false)
const error = ref('')
const message = ref('')
const forbidden = ref(false)

const fileInput = ref(null)
const selectedFile = ref(null)
const preview = ref(null)
const previewBusy = ref(false)
const applyBusy = ref(false)
const confirmApply = ref(false)
const previewError = ref('')
const previewFieldErrors = ref({})

const years = computed(() =>
  examYears.value.filter((year) => !selectedExam.value || year.exam_id === selectedExam.value),
)

const links = computed(() => (view.value && view.value.links) || [])
const fopDocument = computed(() => (view.value && view.value.fop_document) || null)

const groupedLinks = computed(() => {
  const byNumber = new Map()
  for (const link of links.value) {
    const list = byNumber.get(link.kim_number) || []
    list.push(link.content_code)
    byNumber.set(link.kim_number, list)
  }
  return Array.from(byNumber.entries())
    .map(([kimNumber, codes]) => ({
      kim_number: kimNumber,
      codes: codes.slice().sort((a, b) => a.localeCompare(b, 'ru')),
    }))
    .sort((a, b) => a.kim_number - b.kim_number)
})

const previewCanApply = computed(
  () =>
    Boolean(preview.value) &&
    preview.value.can_apply &&
    Boolean(preview.value.fop_document) &&
    preview.value.errors.length === 0,
)

const previewUnchanged = computed(() => Boolean(preview.value && preview.value.unchanged))

const previewNoPairChanges = computed(
  () =>
    Boolean(preview.value) &&
    !previewUnchanged.value &&
    preview.value.added.length === 0 &&
    preview.value.removed.length === 0,
)

const canApply = computed(
  () =>
    previewCanApply.value &&
    !previewUnchanged.value &&
    confirmApply.value &&
    !applyBusy.value &&
    !previewBusy.value,
)

const applyDisabledReason = computed(() => {
  if (!preview.value) return 'Сначала загрузите JSON-файл и выполните предпросмотр.'
  if (preview.value.errors.length > 0) {
    return 'Применение недоступно: исправьте ошибки проверки файла и повторите предпросмотр.'
  }
  if (!preview.value.fop_document) {
    return 'Применение недоступно: ни одна редакция ФОП не содержит весь набор кодов однозначно.'
  }
  if (previewUnchanged.value) return 'Изменений нет — применять нечего.'
  if (!confirmApply.value) return 'Установите подтверждение замены связей выбранного учебного года.'
  return ''
})

function academicYear(year) {
  return `${year - 1}/${year}`
}

function revisionLabel(document) {
  return `№ ${document.order_number} от ${document.order_date} (ред. ${document.revision_date})`
}

function pairLabel(pair) {
  return `№ ${pair.task_number} → ${pair.content_code}`
}

function issuePrefix(issue) {
  if (issue.index === null || issue.index === undefined) return ''
  return `Запись ${issue.index + 1}: `
}

function resetImport(resetFile = true) {
  preview.value = null
  confirmApply.value = false
  previewError.value = ''
  previewFieldErrors.value = {}
  if (resetFile) {
    selectedFile.value = null
    if (fileInput.value) fileInput.value.value = ''
  }
}

function onFileChange(event) {
  selectedFile.value = event.target.files?.[0] || null
  preview.value = null
  confirmApply.value = false
  previewError.value = ''
  previewFieldErrors.value = {}
  message.value = ''
}

async function loadExams() {
  try {
    const data = await api('/admin/exams?limit=200')
    exams.value = data.items || []
    if (!selectedExam.value && exams.value.length > 0) selectedExam.value = exams.value[0].id
  } catch (err) {
    handleError(err, error)
  }
}

async function loadYears() {
  try {
    const data = await api('/admin/exam-years?limit=200')
    examYears.value = data.items || []
    if (!selectedYear.value && years.value.length > 0) selectedYear.value = years.value[0].id
  } catch (err) {
    handleError(err, error)
  }
}

async function loadLinks() {
  if (!selectedYear.value) {
    view.value = null
    return
  }
  loading.value = true
  error.value = ''
  try {
    view.value = await api(`/admin/kim-fop-links?exam_year_id=${selectedYear.value}`)
  } catch (err) {
    handleError(err, error)
    view.value = null
  } finally {
    loading.value = false
  }
}

function handleError(err, target) {
  if (err && err.status === 403) {
    forbidden.value = true
  }
  target.value = err?.message || 'Ошибка запроса'
}

async function previewImport() {
  if (!selectedYear.value) {
    previewError.value = 'Выберите трек и учебный год'
    return
  }
  if (!selectedFile.value) {
    previewError.value = 'Выберите JSON-файл снимка связей'
    return
  }
  previewBusy.value = true
  previewError.value = ''
  previewFieldErrors.value = {}
  message.value = ''
  preview.value = null
  confirmApply.value = false
  try {
    const form = new FormData()
    form.append('exam_year_id', selectedYear.value)
    form.append('file', selectedFile.value, selectedFile.value.name)
    preview.value = await api('/admin/kim-fop-links/preview', { method: 'POST', body: form })
  } catch (err) {
    handleError(err, previewError)
    previewFieldErrors.value = err?.fields || {}
  } finally {
    previewBusy.value = false
  }
}

async function applyImport() {
  if (!selectedYear.value || !selectedFile.value || !preview.value || !canApply.value) return
  applyBusy.value = true
  previewError.value = ''
  previewFieldErrors.value = {}
  message.value = ''
  try {
    const form = new FormData()
    form.append('exam_year_id', selectedYear.value)
    form.append('file', selectedFile.value, selectedFile.value.name)
    form.append('source_hash', preview.value.source_hash)
    form.append('fop_document_id', preview.value.fop_document.id)
    const result = await api('/admin/kim-fop-links/apply', { method: 'POST', body: form })
    preview.value = null
    confirmApply.value = false
    selectedFile.value = null
    if (fileInput.value) fileInput.value.value = ''
    await loadLinks()
    message.value = result.unchanged
      ? 'Изменений нет — связи выбранного учебного года не изменились.'
      : `Снимок связей применён: всего ${result.link_count}, добавлено ${result.added}, удалено ${result.removed}.`
  } catch (err) {
    handleError(err, previewError)
    previewFieldErrors.value = err?.fields || {}
    if (err && (err.status === 409 || err.status === 422)) {
      preview.value = null
      confirmApply.value = false
    }
  } finally {
    applyBusy.value = false
  }
}

watch(selectedExam, () => {
  const firstYear = years.value[0]
  selectedYear.value = firstYear ? firstYear.id : ''
  resetImport()
  message.value = ''
})

watch(selectedYear, () => {
  resetImport()
  message.value = ''
  previewError.value = ''
  previewFieldErrors.value = {}
  loadLinks()
})

onMounted(async () => {
  await Promise.all([loadExams(), loadYears()])
  if (!selectedYear.value && years.value.length > 0) selectedYear.value = years.value[0].id
  await loadLinks()
})
</script>

<template>
  <h2>Связи КИМ и ФОП</h2>

  <section v-if="forbidden" class="admin-empty" role="alert">
    <h3>Раздел недоступен</h3>
    <p>Раздел «Связи КИМ и ФОП» доступен только методистам и администраторам. Данные не раскрываются.</p>
  </section>

  <template v-else>
    <p v-if="error" class="admin-error" role="alert">{{ error }}</p>
    <p v-if="message" class="admin-success" role="status">{{ message }}</p>

    <form class="admin-form" @submit.prevent>
      <label>
        Трек
        <select v-model="selectedExam" :disabled="exams.length === 0">
          <option v-if="exams.length === 0" value="">Нет треков</option>
          <option v-for="exam in exams" :key="exam.id" :value="exam.id">{{ exam.title }}</option>
        </select>
      </label>
      <label>
        Учебный год
        <select v-model="selectedYear" :disabled="years.length === 0">
          <option v-if="years.length === 0" value="">Нет учебных годов</option>
          <option v-for="year in years" :key="year.id" :value="year.id">{{ academicYear(year.year) }}</option>
        </select>
      </label>
      <label>
        JSON-файл снимка связей
        <input
          ref="fileInput"
          type="file"
          accept=".json,application/json"
          :disabled="previewBusy || applyBusy"
          @change="onFileChange"
        />
      </label>
      <button type="button" :disabled="!selectedYear || !selectedFile || previewBusy || applyBusy" @click="previewImport">
        {{ previewBusy ? 'Проверка...' : 'Предпросмотр' }}
      </button>
    </form>

    <p v-if="exams.length === 0" class="admin-hint">
      В админке ещё нет треков. Создайте трек и учебный год в соответствующих разделах.
    </p>
    <p v-else-if="selectedExam && years.length === 0" class="admin-hint">
      У выбранного трека нет учебных годов. Создайте учебный год в разделе «Учебные годы».
    </p>
    <p v-else-if="!selectedYear" class="admin-hint">
      Выберите трек и учебный год, чтобы увидеть текущие связи и загрузить снимок.
    </p>
    <p v-else-if="loading" aria-busy="true">Загрузка связей...</p>

    <template v-else-if="view">
      <section v-if="!fopDocument || links.length === 0" class="admin-empty">
        <h3>Связи не импортированы</h3>
        <p>
          Для выбранного учебного года снимок связей ещё не загружен. Подготовьте JSON-массив пар
          <code>task_number</code> и <code>content_code</code>, выберите файл в форме выше и нажмите
          «Предпросмотр». Файл должен быть полным снимком связей года, а его имя — содержать год экзамена,
          например <code>oge-2027-kim-content-codes.json</code>.
        </p>
      </section>

      <template v-else>
        <section class="admin-preview" aria-labelledby="kim-fop-revision-title">
          <h3 id="kim-fop-revision-title">Зафиксированная редакция ФОП</h3>
          <p v-if="fopDocument">
            Редакция ФОП: <strong>{{ revisionLabel(fopDocument) }}</strong>
            <span v-if="fopDocument.source_title"> — {{ fopDocument.source_title }}</span>.
          </p>
          <p v-else class="admin-hint">Редакция ФОП для сохранённых связей не указана.</p>
          <p>
            Связей: <strong>{{ links.length }}</strong>, номеров КИМ: <strong>{{ groupedLinks.length }}</strong>.
          </p>
        </section>

        <h3>Текущие связи</h3>
        <div class="admin-table-scroll">
          <table>
            <thead>
              <tr>
                <th>Номер КИМ</th>
                <th>Коды элементов содержания ФОП</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in groupedLinks" :key="row.kim_number">
                <td>№ {{ row.kim_number }}</td>
                <td>
                  <div class="kim-fop-codes">
                    <code v-for="code in row.codes" :key="`${row.kim_number}-${code}`">{{ code }}</code>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </template>
    </template>

    <p v-if="previewError" class="admin-error" role="alert">{{ previewError }}</p>
    <p
      v-for="(fieldMessage, field) in previewFieldErrors"
      :key="'kim-fop-error-' + field"
      class="admin-error"
      role="alert"
    >
      {{ field }}: {{ fieldMessage }}
    </p>

    <section v-if="preview" class="admin-preview" aria-labelledby="kim-fop-preview-title">
      <h3 id="kim-fop-preview-title">Предпросмотр импорта</h3>
      <p v-if="preview.fop_document">
        Выбранная редакция ФОП: <strong>{{ revisionLabel(preview.fop_document) }}</strong>
        <span v-if="preview.fop_document.source_title"> — {{ preview.fop_document.source_title }}</span>.
      </p>
      <p v-else class="admin-hint">Редакция ФОП не выбрана: ни одна редакция не содержит весь набор кодов однозначно.</p>
      <p>Связей в файле: <strong>{{ preview.link_count }}</strong>.</p>

      <div v-if="preview.errors.length > 0" role="alert">
        <h4>Ошибки проверки ({{ preview.errors.length }})</h4>
        <ul class="admin-error">
          <li v-for="(issue, index) in preview.errors" :key="'issue-' + index">
            {{ issuePrefix(issue) }}{{ issue.message }}
            <span v-if="issue.field" class="admin-hint">({{ issue.field }})</span>
          </li>
        </ul>
      </div>

      <template v-else>
        <p v-if="preview.unchanged" class="admin-success">
          Изменений нет — снимок совпадает с текущими связями и зафиксированной редакцией ФОП.
        </p>
        <template v-else>
          <p v-if="previewNoPairChanges" class="admin-hint">
            Набор пар «номер КИМ — код ФОП» не меняется, будет зафиксирована выбранная редакция ФОП.
          </p>
          <template v-if="preview.added.length > 0">
            <h4>Добавляемые связи ({{ preview.added.length }})</h4>
            <ul>
              <li v-for="(pair, index) in preview.added" :key="'added-' + index">{{ pairLabel(pair) }}</li>
            </ul>
          </template>
          <p v-else class="admin-hint">Добавляемых связей нет.</p>
          <template v-if="preview.removed.length > 0">
            <h4>Удаляемые связи ({{ preview.removed.length }})</h4>
            <ul>
              <li v-for="(pair, index) in preview.removed" :key="'removed-' + index">{{ pairLabel(pair) }}</li>
            </ul>
          </template>
          <p v-else class="admin-hint">Удаляемых связей нет.</p>
        </template>
      </template>

      <label v-if="previewCanApply && !previewUnchanged" class="admin-confirm">
        <input v-model="confirmApply" type="checkbox" :disabled="applyBusy" />
        Подтверждаю замену всех связей выбранного учебного года
      </label>
      <button type="button" :disabled="!canApply" @click="applyImport">
        {{ applyBusy ? 'Применение...' : 'Применить снимок связей' }}
      </button>
      <p v-if="applyDisabledReason" class="admin-hint">{{ applyDisabledReason }}</p>
    </section>
  </template>
</template>
