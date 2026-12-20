<script setup>
import { computed, onMounted, ref } from 'vue'
import { api } from '../api'

const documents = ref([])
const chapters = ref([])
const tree = ref(null)
const selectedDocument = ref('')
const selectedChapter = ref('')
const loadingDocuments = ref(false)
const loadingChapters = ref(false)
const loadingTree = ref(false)
const busy = ref(false)
const error = ref('')
const message = ref('')
const forbidden = ref(false)
const expandedNodes = ref(new Set())

const expandedStorageKey = 'adminFopExpanded'
const selectionStorageKey = 'adminFopSelection'

const selectedKind = ref('')
const selectedNode = ref(null)
const selectedRow = ref(null)
const fieldErrors = ref({})
const nodeForm = ref(emptyNodeForm())
const rowForm = ref(emptyRowForm())

const fileInput = ref(null)
const importFile = ref(null)
const importPreview = ref(null)
const confirmOverwrite = ref(false)
const importBusy = ref(false)
const importError = ref('')
const importFieldErrors = ref({})

const nodeTypeLabels = {
  chapter: 'Глава',
  section: 'Раздел',
  paragraph: 'Абзац',
  table: 'Таблица'
}

const rowTypeLabels = {
  group: 'Группа',
  item: 'Строка'
}

const paragraphKindLabels = {
  body: 'Обычный текст',
  amendment_note: 'Примечание о редакции'
}

const importResultMessages = {
  unchanged: 'Изменений нет — данные главы не изменялись.',
  replaced: 'Глава перезаписана по загруженному файлу.',
  created_document: 'Создана новая редакция документа и импортирована глава.',
  created_chapter: 'Глава импортирована в существующую редакцию.'
}

function emptyNodeForm() {
  return {
    code: '',
    code_occurrence: '',
    heading: '',
    title: '',
    text: '',
    kind: 'body',
    caption: '',
    columns: [],
    order_index: 0,
    page_start: 1,
    page_end: 1
  }
}

function emptyRowForm() {
  return {
    code: '',
    text: '',
    extraText: '',
    order_index: 0
  }
}

function nodeTypeLabel(type) {
  return nodeTypeLabels[type] || type || '—'
}

function rowTypeLabel(type) {
  return rowTypeLabels[type] || type || '—'
}

function paragraphKindLabel(kind) {
  return paragraphKindLabels[kind] || kind || '—'
}

function diffKindLabel(kind) {
  return nodeTypeLabels[kind] || rowTypeLabels[kind] || kind || '—'
}

function shortText(value) {
  const text = String(value || '').trim()
  if (text.length <= 120) return text
  return text.slice(0, 119) + '…'
}

function revisionLabel(document) {
  return `№ ${document.order_number} от ${document.order_date} (ред. ${document.revision_date})`
}

function chapterLabel(chapter) {
  const title = chapter.title || chapter.heading || ''
  return title ? `${chapter.code}. ${title}` : chapter.code
}

function numeric(value) {
  if (value === '' || value === null || value === undefined) return 0
  return Number(value)
}

function handleError(err, target) {
  if (err && err.status === 403) {
    forbidden.value = true
  }
  target.value = err?.message || 'Ошибка запроса'
}

function chapterStorageKey() {
  return `${selectedDocument.value}:${selectedChapter.value}`
}

function readStorageMap(key) {
  try {
    const raw = localStorage.getItem(key)
    if (!raw) return {}
    const value = JSON.parse(raw)
    return value && typeof value === 'object' && !Array.isArray(value) ? value : {}
  } catch {
    return {}
  }
}

function loadExpandedState() {
  const map = readStorageMap(expandedStorageKey)
  const list = map[chapterStorageKey()]
  return new Set(Array.isArray(list) ? list : [])
}

function saveExpandedState() {
  const map = readStorageMap(expandedStorageKey)
  map[chapterStorageKey()] = Array.from(expandedNodes.value)
  try {
    localStorage.setItem(expandedStorageKey, JSON.stringify(map))
  } catch {
    // Хранилище браузера может быть недоступно; дерево продолжает работать без запоминания.
  }
}

function loadSavedSelection() {
  try {
    const raw = localStorage.getItem(selectionStorageKey)
    if (!raw) return null
    const value = JSON.parse(raw)
    if (!value || typeof value !== 'object') return null
    return { documentId: value.documentId || '', chapterCode: value.chapterCode || '' }
  } catch {
    return null
  }
}

function saveSelection() {
  try {
    localStorage.setItem(
      selectionStorageKey,
      JSON.stringify({ documentId: selectedDocument.value, chapterCode: selectedChapter.value })
    )
  } catch {
    // Хранилище браузера может быть недоступно; выбор работает до перезагрузки.
  }
}

function clearSelection() {
  selectedKind.value = ''
  selectedNode.value = null
  selectedRow.value = null
  fieldErrors.value = {}
}

function selectNode(node) {
  clearSelection()
  error.value = ''
  message.value = ''
  selectedKind.value = 'node'
  selectedNode.value = node
  nodeForm.value = {
    code: node.code || '',
    code_occurrence: node.code_occurrence ?? '',
    heading: node.heading || '',
    title: node.title || '',
    text: node.text || '',
    kind: node.kind || 'body',
    caption: node.caption || '',
    columns: (node.columns || []).map((column) => ({ key: column.key, label: column.label })),
    order_index: node.order_index,
    page_start: node.page_start,
    page_end: node.page_end
  }
}

function formatExtra(extra) {
  if (extra === null || extra === undefined) return ''
  try {
    return JSON.stringify(extra, null, 2)
  } catch {
    return String(extra)
  }
}

function selectRow(row) {
  clearSelection()
  error.value = ''
  message.value = ''
  selectedKind.value = 'row'
  selectedRow.value = row
  rowForm.value = {
    code: row.code || '',
    text: row.text || '',
    extraText: formatExtra(row.extra),
    order_index: row.order_index
  }
}

function isSelected(entry) {
  if (entry.type === 'node') {
    return selectedKind.value === 'node' && selectedNode.value?.id === entry.item.id
  }
  return selectedKind.value === 'row' && selectedRow.value?.id === entry.item.id
}

const treeIndex = computed(() => {
  const current = tree.value
  if (!current) {
    return { childrenByNode: new Map(), rowsByTable: new Map(), roots: [] }
  }
  const nodes = current.nodes || []
  const rows = current.rows || []
  const nodesById = new Map(nodes.map((node) => [node.id, node]))
  const childrenByNode = new Map()
  const roots = []
  for (const node of nodes) {
    if (node.parent_id && nodesById.has(node.parent_id)) {
      const list = childrenByNode.get(node.parent_id) || []
      list.push(node)
      childrenByNode.set(node.parent_id, list)
    } else {
      roots.push(node)
    }
  }
  const rowsByTable = new Map()
  for (const row of rows) {
    const list = rowsByTable.get(row.table_node_id) || []
    list.push(row)
    rowsByTable.set(row.table_node_id, list)
  }

  return { childrenByNode, rowsByTable, roots }
})

function sortNodeEntries(left, right) {
  return (
    left.order_index - right.order_index ||
    String(left.code || left.source_id).localeCompare(String(right.code || right.source_id), 'ru')
  )
}

function sortRowEntries(left, right) {
  return (
    left.order_index - right.order_index || String(left.source_id).localeCompare(String(right.source_id), 'ru')
  )
}

function nodeHasChildren(node) {
  if (!node) return false
  const { childrenByNode, rowsByTable } = treeIndex.value
  if ((childrenByNode.get(node.id) || []).length > 0) return true
  return node.node_type === 'table' && (rowsByTable.get(node.id) || []).length > 0
}

function toggleNode(nodeId) {
  const next = new Set(expandedNodes.value)
  if (next.has(nodeId)) {
    next.delete(nodeId)
  } else {
    next.add(nodeId)
  }
  expandedNodes.value = next
  saveExpandedState()
}

function toggleNodeOnDoubleClick(node) {
  if (nodeHasChildren(node)) {
    toggleNode(node.id)
  }
}

function toggleNodeLabel(node) {
  const expanded = expandedNodes.value.has(node.id)
  const action = expanded ? 'Свернуть' : 'Раскрыть'
  return node.node_type === 'table' ? `${action} строки таблицы` : `${action} вложенные узлы`
}

const treeEntries = computed(() => {
  const current = tree.value
  if (!current) return []
  const { childrenByNode, rowsByTable, roots } = treeIndex.value
  const entries = []
  const visitNode = (node, depth) => {
    entries.push({ key: 'node-' + node.id, type: 'node', item: node, depth })
    if (!expandedNodes.value.has(node.id)) return
    if (node.node_type === 'table') {
      const tableRows = rowsByTable.get(node.id) || []
      const rowIds = new Set(tableRows.map((row) => row.id))
      const childrenByRow = new Map()
      const topRows = []
      for (const row of tableRows) {
        if (row.parent_row_id && rowIds.has(row.parent_row_id)) {
          const list = childrenByRow.get(row.parent_row_id) || []
          list.push(row)
          childrenByRow.set(row.parent_row_id, list)
        } else {
          topRows.push(row)
        }
      }
      const visitRow = (row, rowDepth) => {
        entries.push({ key: 'row-' + row.id, type: 'row', item: row, depth: rowDepth })
        for (const child of (childrenByRow.get(row.id) || []).slice().sort(sortRowEntries)) {
          visitRow(child, rowDepth + 1)
        }
      }
      for (const row of topRows.slice().sort(sortRowEntries)) {
        visitRow(row, depth + 1)
      }
    }
    for (const child of (childrenByNode.get(node.id) || []).slice().sort(sortNodeEntries)) {
      visitNode(child, depth + 1)
    }
  }
  for (const root of roots.slice().sort(sortNodeEntries)) {
    visitNode(root, 0)
  }

  return entries
})

const hasExpandableNodes = computed(() => {
  if (!tree.value) return false
  const { childrenByNode, rowsByTable } = treeIndex.value
  if (childrenByNode.size > 0) return true
  for (const rows of rowsByTable.values()) {
    if (rows.length > 0) return true
  }
  return false
})

const hasDiff = computed(() => {
  const diff = importPreview.value?.diff
  if (!diff) return false
  return ['added_nodes', 'removed_nodes', 'changed_nodes', 'added_rows', 'removed_rows', 'changed_rows']
    .some((key) => (diff[key] || []).length > 0)
})

const diffSections = computed(() => {
  const diff = importPreview.value?.diff
  if (!diff) return []
  return [
    { key: 'added_nodes', title: 'Добавленные узлы', items: diff.added_nodes || [] },
    { key: 'removed_nodes', title: 'Удалённые узлы', items: diff.removed_nodes || [] },
    { key: 'changed_nodes', title: 'Изменённые узлы', items: diff.changed_nodes || [] },
    { key: 'added_rows', title: 'Добавленные строки', items: diff.added_rows || [] },
    { key: 'removed_rows', title: 'Удалённые строки', items: diff.removed_rows || [] },
    { key: 'changed_rows', title: 'Изменённые строки', items: diff.changed_rows || [] }
  ].filter((section) => section.items.length > 0)
})

function importResultMessage(result) {
  if (result.unchanged) return importResultMessages.unchanged
  if (result.replaced) return importResultMessages.replaced
  if (result.created_document) return importResultMessages.created_document
  if (result.created_chapter) return importResultMessages.created_chapter
  return 'Импорт выполнен.'
}

async function loadDocuments(preferredId = '') {
  loadingDocuments.value = true
  try {
    const data = await api('/admin/fop/documents')
    documents.value = data.items || []
    if (preferredId && documents.value.some((document) => document.id === preferredId)) {
      selectedDocument.value = preferredId
    } else if (!documents.value.some((document) => document.id === selectedDocument.value)) {
      selectedDocument.value = documents.value[0]?.id || ''
    }
  } catch (err) {
    handleError(err, error)
    documents.value = []
    selectedDocument.value = ''
  } finally {
    loadingDocuments.value = false
  }
}

async function loadChapters(documentId, preferredCode = '') {
  chapters.value = []
  selectedChapter.value = ''
  tree.value = null
  if (!documentId) return
  loadingChapters.value = true
  try {
    const data = await api(`/admin/fop/documents/${encodeURIComponent(documentId)}/chapters`)
    chapters.value = data.items || []
    if (preferredCode && chapters.value.some((chapter) => chapter.code === preferredCode)) {
      selectedChapter.value = preferredCode
    } else if (chapters.value.length > 0) {
      selectedChapter.value = chapters.value[0].code
    }
  } catch (err) {
    handleError(err, error)
    chapters.value = []
    selectedChapter.value = ''
  } finally {
    loadingChapters.value = false
  }
}

async function loadTree(chapterCode) {
  if (!selectedDocument.value || !chapterCode) {
    tree.value = null
    return
  }
  if (selectedChapter.value !== chapterCode) {
    selectedChapter.value = chapterCode
  }
  loadingTree.value = true
  clearSelection()
  try {
    tree.value = await api(
      `/admin/fop/documents/${encodeURIComponent(selectedDocument.value)}/chapters/${encodeURIComponent(chapterCode)}/tree`
    )
    expandedNodes.value = loadExpandedState()
  } catch (err) {
    handleError(err, error)
    tree.value = null
  } finally {
    loadingTree.value = false
  }
}

async function onDocumentChange() {
  error.value = ''
  message.value = ''
  clearSelection()
  tree.value = null
  await loadChapters(selectedDocument.value)
  if (selectedChapter.value) {
    await loadTree(selectedChapter.value)
  }
  saveSelection()
}

async function onChapterChange() {
  error.value = ''
  message.value = ''
  clearSelection()
  tree.value = null
  await loadTree(selectedChapter.value)
  saveSelection()
}

function buildNodePayload() {
  const type = selectedNode.value.node_type
  const form = nodeForm.value
  if (type === 'chapter' || type === 'section') {
    const occurrence =
      form.code_occurrence === '' || form.code_occurrence === null || form.code_occurrence === undefined
        ? null
        : Number(form.code_occurrence)
    return {
      code: form.code,
      code_occurrence: occurrence,
      heading: form.heading,
      title: form.title,
      order_index: numeric(form.order_index),
      page_start: numeric(form.page_start),
      page_end: numeric(form.page_end)
    }
  }
  if (type === 'paragraph') {
    return {
      kind: form.kind,
      text: form.text,
      order_index: numeric(form.order_index),
      page_start: numeric(form.page_start),
      page_end: numeric(form.page_end)
    }
  }
  return {
    caption: form.caption,
    title: form.title,
    columns: form.columns.map((column) => ({ key: column.key, label: column.label })),
    order_index: numeric(form.order_index),
    page_start: numeric(form.page_start),
    page_end: numeric(form.page_end)
  }
}

function addColumn() {
  nodeForm.value.columns.push({ key: '', label: '' })
}

function removeColumn(index) {
  if (nodeForm.value.columns.length <= 1) return
  nodeForm.value.columns.splice(index, 1)
}

async function saveNode() {
  if (!selectedNode.value) return
  busy.value = true
  error.value = ''
  message.value = ''
  fieldErrors.value = {}
  try {
    const updated = await api(`/admin/fop/nodes/${selectedNode.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify(buildNodePayload())
    })
    await loadTree(selectedChapter.value)
    const fresh = (tree.value?.nodes || []).find((node) => node.id === updated.id)
    if (fresh) selectNode(fresh)
    message.value = 'Изменения узла сохранены.'
  } catch (err) {
    handleError(err, error)
    fieldErrors.value = err.fields || {}
  } finally {
    busy.value = false
  }
}

function parseRowExtra() {
  const raw = rowForm.value.extraText.trim()
  if (!raw || raw === 'null') return { ok: true, value: null }
  try {
    const parsed = JSON.parse(raw)
    if (parsed === null || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return { ok: false, message: 'Ожидается JSON-объект или пустое поле' }
    }
    return { ok: true, value: parsed }
  } catch {
    return { ok: false, message: 'Некорректный JSON-объект' }
  }
}

async function saveRow() {
  if (!selectedRow.value) return
  const extra = parseRowExtra()
  fieldErrors.value = {}
  if (!extra.ok) {
    fieldErrors.value = { extra: extra.message }
    return
  }
  busy.value = true
  error.value = ''
  message.value = ''
  try {
    const updated = await api(`/admin/fop/rows/${selectedRow.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify({
        code: rowForm.value.code,
        text: rowForm.value.text,
        extra: extra.value,
        order_index: numeric(rowForm.value.order_index)
      })
    })
    await loadTree(selectedChapter.value)
    const fresh = (tree.value?.rows || []).find((row) => row.id === updated.id)
    if (fresh) selectRow(fresh)
    message.value = 'Изменения строки сохранены.'
  } catch (err) {
    handleError(err, error)
    fieldErrors.value = err.fields || {}
  } finally {
    busy.value = false
  }
}

function onFileChange(event) {
  importFile.value = event.target.files?.[0] || null
  importPreview.value = null
  confirmOverwrite.value = false
  importError.value = ''
  importFieldErrors.value = {}
  message.value = ''
}

async function previewImport() {
  importError.value = ''
  importFieldErrors.value = {}
  message.value = ''
  if (!importFile.value) {
    importError.value = 'Выберите JSON-файл главы'
    return
  }
  importBusy.value = true
  importPreview.value = null
  confirmOverwrite.value = false
  try {
    const form = new FormData()
    form.append('file', importFile.value, importFile.value.name)
    importPreview.value = await api('/admin/fop/import/preview', { method: 'POST', body: form })
    confirmOverwrite.value = false
  } catch (err) {
    if (err && err.status === 403) forbidden.value = true
    importError.value = err?.message || 'Не удалось выполнить предпросмотр'
    importFieldErrors.value = err?.fields || {}
  } finally {
    importBusy.value = false
  }
}

async function applyImport() {
  if (!importFile.value || !importPreview.value) return
  if (importPreview.value.requires_confirmation && !confirmOverwrite.value) return
  importBusy.value = true
  importError.value = ''
  importFieldErrors.value = {}
  message.value = ''
  try {
    const form = new FormData()
    form.append('file', importFile.value, importFile.value.name)
    form.append('source_hash', importPreview.value.source_hash)
    form.append(
      'confirm_overwrite',
      importPreview.value.requires_confirmation && confirmOverwrite.value ? 'true' : 'false'
    )
    const result = await api('/admin/fop/import/apply', { method: 'POST', body: form })
    const targetDocument = result.document_id
    const targetChapter = result.chapter_code
    importPreview.value = null
    confirmOverwrite.value = false
    importFile.value = null
    if (fileInput.value) fileInput.value.value = ''
    clearSelection()
    await loadDocuments(targetDocument)
    selectedDocument.value = targetDocument
    await loadChapters(targetDocument, targetChapter)
    if (selectedChapter.value) {
      await loadTree(selectedChapter.value)
    }
    saveSelection()
    message.value = importResultMessage(result)
  } catch (err) {
    if (err && err.status === 403) forbidden.value = true
    importError.value = err?.message || 'Не удалось применить импорт'
    importFieldErrors.value = err?.fields || {}
  } finally {
    importBusy.value = false
  }
}

onMounted(async () => {
  error.value = ''
  const saved = loadSavedSelection()
  await loadDocuments(saved?.documentId || '')
  if (selectedDocument.value) {
    clearSelection()
    tree.value = null
    await loadChapters(selectedDocument.value, saved?.chapterCode || '')
    if (selectedChapter.value) {
      await loadTree(selectedChapter.value)
    }
    saveSelection()
  }
})
</script>

<template>
  <h2>ФОП</h2>

  <section v-if="forbidden" class="admin-empty" role="alert">
    <h3>Раздел недоступен</h3>
    <p>Раздел «ФОП» доступен только методистам и администраторам. Данные справочника не раскрываются.</p>
  </section>

  <template v-else>
    <p v-if="error" class="admin-error" role="alert">{{ error }}</p>
    <p v-if="message" class="admin-success" role="status">{{ message }}</p>

    <section class="admin-preview" aria-labelledby="fop-import-title">
      <h3 id="fop-import-title">Импорт главы ФОП</h3>
      <p class="admin-hint">
        Загрузите JSON-файл главы со схемой fop_chapter_tree версии 1.0. Предпросмотр покажет различия до
        подтверждения. Новая редакция приказа создаёт отдельный снимок документа; глава той же редакции
        ищется по коду. Изменённый файл существующей главы перезапишет ручные правки только после
        подтверждения.
      </p>
      <div class="admin-form fop-import-form">
        <label>
          JSON-файл главы
          <input
            ref="fileInput"
            type="file"
            accept=".json,application/json"
            :disabled="importBusy"
            @change="onFileChange"
          />
        </label>
        <button type="button" :disabled="!importFile || importBusy" @click="previewImport">
          {{ importBusy ? 'Загрузка...' : 'Предпросмотр импорта' }}
        </button>
      </div>
      <p v-if="!importFile && !importPreview" class="admin-hint">
        Выберите файл главы, чтобы увидеть предпросмотр и различия.
      </p>
      <p v-if="importError" class="admin-error" role="alert">{{ importError }}</p>
      <p
        v-for="(messageText, field) in importFieldErrors"
        :key="'import-error-' + field"
        class="admin-error"
        role="alert"
      >
        {{ field }}: {{ messageText }}
      </p>

      <div v-if="importPreview" class="admin-preview">
        <p>
          Документ: № {{ importPreview.order_number }} от {{ importPreview.order_date }} (ред.
          {{ importPreview.revision_date }}). Глава {{ importPreview.chapter_code }}
          <span v-if="importPreview.chapter_title">«{{ importPreview.chapter_title }}»</span>.
          Узлов: {{ importPreview.node_count }}, строк таблиц: {{ importPreview.row_count }}.
        </p>
        <p v-if="importPreview.unchanged" class="admin-success" role="status">
          Изменений нет — сохранённая глава совпадает с загруженным файлом.
        </p>
        <p v-else-if="!importPreview.document_exists" class="admin-hint">
          Файл относится к новой редакции приказа — будет создан отдельный документ.
        </p>
        <p v-else-if="!importPreview.chapter_exists" class="admin-hint">
          В выбранной редакции ещё нет главы с этим кодом — она будет добавлена, остальные главы не
          изменятся.
        </p>
        <div v-else-if="importPreview.requires_confirmation">
          <p class="admin-error" role="alert">
            Глава уже импортирована, но файл отличается. При применении глава будет перезаписана, а ручные
            правки её узлов и строк таблиц — потеряны.
          </p>
          <label class="fop-confirm">
            <input v-model="confirmOverwrite" type="checkbox" :disabled="importBusy" />
            Подтверждаю перезапись главы и ручных правок
          </label>
          <p v-if="!confirmOverwrite" class="admin-hint">
            Чтобы применить изменения, установите подтверждение перезаписи.
          </p>
        </div>

        <div v-if="hasDiff" class="fop-diff">
          <h4>Различия с сохранённой главой</h4>
          <section v-for="section in diffSections" :key="section.key">
            <h5>{{ section.title }} ({{ section.items.length }})</h5>
            <ul>
              <li v-for="item in section.items" :key="section.key + '-' + item.source_id">
                <span class="fop-badge">{{ diffKindLabel(item.kind) }}</span>
                <span v-if="item.code" class="fop-tree__code">{{ item.code }}</span>
                <span>{{ item.title }}</span>
                <span class="admin-hint">({{ item.source_id }})</span>
                <span v-if="item.changes && item.changes.length"> — {{ item.changes.join(', ') }}</span>
              </li>
            </ul>
          </section>
        </div>

        <button
          v-if="!importPreview.unchanged"
          type="button"
          :disabled="importBusy || (importPreview.requires_confirmation && !confirmOverwrite)"
          @click="applyImport"
        >
          {{
            importBusy
              ? 'Применение...'
              : importPreview.requires_confirmation
                ? 'Перезаписать главу'
                : 'Применить импорт'
          }}
        </button>
        <p v-if="!importPreview.unchanged && importPreview.requires_confirmation && !confirmOverwrite" class="admin-hint">
          Кнопка применения недоступна, пока не подтверждена перезапись главы.
        </p>
      </div>
    </section>

    <section aria-labelledby="fop-reference-title">
      <h3 id="fop-reference-title">Справочник глав</h3>
      <div class="admin-form">
        <label>
          Редакция документа
          <select
            v-model="selectedDocument"
            :disabled="documents.length === 0 || loadingDocuments || loadingChapters || loadingTree"
            @change="onDocumentChange"
          >
            <option v-if="documents.length === 0" value="">Нет редакций</option>
            <option v-for="document in documents" :key="document.id" :value="document.id">
              {{ revisionLabel(document) }}
            </option>
          </select>
        </label>
        <label>
          Глава
          <select
            v-model="selectedChapter"
            :disabled="chapters.length === 0 || loadingChapters || loadingTree"
            @change="onChapterChange"
          >
            <option v-if="chapters.length === 0" value="">Нет глав</option>
            <option v-for="chapter in chapters" :key="chapter.node_id" :value="chapter.code">
              {{ chapterLabel(chapter) }}
            </option>
          </select>
        </label>
      </div>

      <p v-if="loadingDocuments" aria-busy="true">Загрузка редакций...</p>
      <div v-else-if="documents.length === 0" class="admin-empty">
        <h4>Справочник ФОП пуст</h4>
        <p>
          В справочнике ещё нет ни одной главы. Выберите JSON-файл главы в блоке «Импорт главы ФОП» выше,
          нажмите «Предпросмотр импорта», проверьте редакцию, главу и различия, затем подтвердите импорт.
        </p>
      </div>
      <template v-else>
        <p v-if="loadingChapters || loadingTree" aria-busy="true">Загрузка главы...</p>
        <div v-else-if="chapters.length === 0" class="admin-empty">
          В выбранной редакции пока нет глав. Импортируйте JSON-файл главы в блоке «Импорт главы ФОП».
        </div>
        <div v-else-if="tree" class="fop-layout">
          <div class="fop-tree-panel" aria-label="Дерево главы">
            <h4>{{ tree.chapter.code }}. {{ tree.chapter.title }}</h4>
            <p class="admin-hint">
              Страницы {{ tree.chapter.page_start }}–{{ tree.chapter.page_end }}. Узлов:
              {{ tree.nodes.length }}, строк таблиц: {{ tree.rows.length }}.
            </p>
            <p v-if="treeEntries.length === 0" class="admin-empty">В главе нет узлов.</p>
            <ul v-else class="fop-tree" role="tree">
              <li
                v-for="entry in treeEntries"
                :key="entry.key"
                class="fop-tree__item"
                :class="{ 'fop-tree__item--selected': isSelected(entry) }"
              >
                <template v-if="entry.type === 'node'">
                  <div class="fop-tree__row" :style="{ paddingLeft: entry.depth * 1.25 + 'rem' }">
                    <button
                      v-if="nodeHasChildren(entry.item)"
                      type="button"
                      class="secondary fop-tree__toggle"
                      :aria-expanded="expandedNodes.has(entry.item.id) ? 'true' : 'false'"
                      :aria-label="toggleNodeLabel(entry.item)"
                      @click.stop="toggleNode(entry.item.id)"
                    >
                      {{ expandedNodes.has(entry.item.id) ? '▾' : '▸' }}
                    </button>
                    <span v-else class="fop-tree__spacer" aria-hidden="true"></span>
                    <button
                      type="button"
                      class="fop-tree__select"
                      @click="selectNode(entry.item)"
                      @dblclick="toggleNodeOnDoubleClick(entry.item)"
                    >
                      <span class="fop-badge" :class="'fop-badge--' + entry.item.node_type">
                        {{ nodeTypeLabel(entry.item.node_type) }}
                      </span>
                      <span v-if="entry.item.code" class="fop-tree__code">{{ entry.item.code }}</span>
                      <span v-if="entry.item.code_occurrence" class="fop-tree__occurrence">
                        повтор {{ entry.item.code_occurrence }}
                      </span>
                      <span v-if="entry.item.node_type === 'paragraph'" class="fop-tree__title">
                        {{ shortText(entry.item.text) }}
                      </span>
                      <span v-else class="fop-tree__title">
                        {{ entry.item.title || entry.item.heading || entry.item.caption }}
                      </span>
                      <span v-if="entry.item.kind === 'amendment_note'" class="fop-badge fop-badge--note">
                        {{ paragraphKindLabel(entry.item.kind) }}
                      </span>
                      <span class="fop-tree__pages">
                        с. {{ entry.item.page_start }}–{{ entry.item.page_end }}
                      </span>
                    </button>
                  </div>
                </template>
                <template v-else>
                  <div
                    class="fop-tree__row fop-tree__row--table-row"
                    :style="{ paddingLeft: entry.depth * 1.25 + 'rem' }"
                  >
                    <button type="button" class="fop-tree__select" @click="selectRow(entry.item)">
                      <span class="fop-badge" :class="'fop-badge--row-' + entry.item.row_type">
                        {{ rowTypeLabel(entry.item.row_type) }}
                      </span>
                      <span class="fop-tree__code">{{ entry.item.code }}</span>
                      <span class="fop-tree__title">{{ shortText(entry.item.text) }}</span>
                    </button>
                  </div>
                </template>
              </li>
            </ul>
            <p v-if="hasExpandableNodes && expandedNodes.size === 0" class="admin-hint">
              Дерево открыто свернутым. Одинарный клик по узлу показывает его в форме справа, двойной клик
              или стрелка раскрывают следующий уровень иерархии; раскрытые узлы запоминаются после
              обновления страницы.
            </p>
          </div>

          <aside class="fop-panel" aria-label="Панель редактирования">
            <p v-if="!selectedKind" class="admin-hint">
              Выберите узел или строку таблицы в дереве, чтобы изменить поля. Создание, удаление и
              перемещение узлов и строк недоступны.
            </p>

            <template v-else-if="selectedKind === 'node' && selectedNode">
              <h4>
                Узел: {{ nodeTypeLabel(selectedNode.node_type) }}
                <span class="admin-hint">({{ selectedNode.source_id }})</span>
              </h4>
              <p class="admin-hint">
                Доступны только поля, допустимые для типа «{{ nodeTypeLabel(selectedNode.node_type) }}».
                Родитель, тип узла и исходный идентификатор не изменяются.
              </p>
              <form class="fop-edit-form" novalidate @submit.prevent="saveNode">
                <template v-if="selectedNode.node_type === 'chapter' || selectedNode.node_type === 'section'">
                  <label class="admin-field">
                    Код
                    <input
                      v-model="nodeForm.code"
                      type="text"
                      :aria-invalid="fieldErrors.code ? 'true' : undefined"
                      aria-describedby="fop-node-code-error"
                    />
                    <span v-if="fieldErrors.code" id="fop-node-code-error" class="admin-error" role="alert">
                      {{ fieldErrors.code }}
                    </span>
                  </label>
                  <label class="admin-field">
                    Признак повторения кода
                    <input
                      v-model="nodeForm.code_occurrence"
                      type="number"
                      min="1"
                      placeholder="не задан"
                      :aria-invalid="fieldErrors.code_occurrence ? 'true' : undefined"
                    />
                    <span v-if="fieldErrors.code_occurrence" class="admin-error" role="alert">
                      {{ fieldErrors.code_occurrence }}
                    </span>
                  </label>
                  <label class="admin-field">
                    Заголовок
                    <textarea
                      v-model="nodeForm.heading"
                      rows="2"
                      :aria-invalid="fieldErrors.heading ? 'true' : undefined"
                    ></textarea>
                    <span v-if="fieldErrors.heading" class="admin-error" role="alert">
                      {{ fieldErrors.heading }}
                    </span>
                  </label>
                  <label class="admin-field">
                    Название
                    <textarea
                      v-model="nodeForm.title"
                      rows="2"
                      :aria-invalid="fieldErrors.title ? 'true' : undefined"
                    ></textarea>
                    <span v-if="fieldErrors.title" class="admin-error" role="alert">
                      {{ fieldErrors.title }}
                    </span>
                  </label>
                </template>

                <template v-else-if="selectedNode.node_type === 'paragraph'">
                  <label class="admin-field">
                    Вид абзаца
                    <select
                      v-model="nodeForm.kind"
                      :aria-invalid="fieldErrors.kind ? 'true' : undefined"
                    >
                      <option value="body">{{ paragraphKindLabel('body') }}</option>
                      <option value="amendment_note">{{ paragraphKindLabel('amendment_note') }}</option>
                    </select>
                    <span v-if="fieldErrors.kind" class="admin-error" role="alert">
                      {{ fieldErrors.kind }}
                    </span>
                  </label>
                  <label class="admin-field">
                    Текст
                    <textarea
                      v-model="nodeForm.text"
                      rows="5"
                      :aria-invalid="fieldErrors.text ? 'true' : undefined"
                    ></textarea>
                    <span v-if="fieldErrors.text" class="admin-error" role="alert">
                      {{ fieldErrors.text }}
                    </span>
                  </label>
                  <p v-if="selectedNode.kind === 'amendment_note'" class="admin-hint">
                    Абзац-примечание о редакции отображается в дереве отдельным бейджем.
                  </p>
                </template>

                <template v-else-if="selectedNode.node_type === 'table'">
                  <label class="admin-field">
                    Подпись
                    <input
                      v-model="nodeForm.caption"
                      type="text"
                      :aria-invalid="fieldErrors.caption ? 'true' : undefined"
                    />
                    <span v-if="fieldErrors.caption" class="admin-error" role="alert">
                      {{ fieldErrors.caption }}
                    </span>
                  </label>
                  <label class="admin-field">
                    Название
                    <textarea
                      v-model="nodeForm.title"
                      rows="2"
                      :aria-invalid="fieldErrors.title ? 'true' : undefined"
                    ></textarea>
                    <span v-if="fieldErrors.title" class="admin-error" role="alert">
                      {{ fieldErrors.title }}
                    </span>
                  </label>
                  <fieldset class="fop-columns">
                    <legend>Колонки таблицы</legend>
                    <p v-if="fieldErrors.columns" class="admin-error" role="alert">
                      {{ fieldErrors.columns }}
                    </p>
                    <div
                      v-for="(column, index) in nodeForm.columns"
                      :key="'column-' + index"
                      class="fop-column-row"
                    >
                      <label>
                        Ключ
                        <input v-model="column.key" type="text" :aria-label="'Ключ колонки ' + (index + 1)" />
                      </label>
                      <label>
                        Заголовок
                        <input
                          v-model="column.label"
                          type="text"
                          :aria-label="'Заголовок колонки ' + (index + 1)"
                        />
                      </label>
                      <button
                        type="button"
                        class="secondary fop-column-remove"
                        :disabled="nodeForm.columns.length <= 1 || busy"
                        @click="removeColumn(index)"
                      >
                        Удалить
                      </button>
                    </div>
                    <p v-if="nodeForm.columns.length <= 1" class="admin-hint">
                      В таблице должна остаться хотя бы одна колонка.
                    </p>
                    <button type="button" class="secondary" :disabled="busy" @click="addColumn">
                      Добавить колонку
                    </button>
                  </fieldset>
                </template>

                <label class="admin-field">
                  Порядок среди соседей
                  <input
                    v-model="nodeForm.order_index"
                    type="number"
                    min="0"
                    :aria-invalid="fieldErrors.order_index ? 'true' : undefined"
                  />
                  <span v-if="fieldErrors.order_index" class="admin-error" role="alert">
                    {{ fieldErrors.order_index }}
                  </span>
                </label>
                <div class="fop-range">
                  <label class="admin-field">
                    Страница начала
                    <input
                      v-model="nodeForm.page_start"
                      type="number"
                      min="1"
                      :aria-invalid="fieldErrors.page_start ? 'true' : undefined"
                    />
                    <span v-if="fieldErrors.page_start" class="admin-error" role="alert">
                      {{ fieldErrors.page_start }}
                    </span>
                  </label>
                  <label class="admin-field">
                    Страница конца
                    <input
                      v-model="nodeForm.page_end"
                      type="number"
                      min="1"
                      :aria-invalid="fieldErrors.page_end ? 'true' : undefined"
                    />
                    <span v-if="fieldErrors.page_end" class="admin-error" role="alert">
                      {{ fieldErrors.page_end }}
                    </span>
                  </label>
                </div>
                <p v-if="fieldErrors.fields" class="admin-error" role="alert">{{ fieldErrors.fields }}</p>
                <button type="submit" :disabled="busy">{{ busy ? 'Сохранение...' : 'Сохранить узел' }}</button>
              </form>
            </template>

            <template v-else-if="selectedKind === 'row' && selectedRow">
              <h4>
                Строка таблицы: {{ rowTypeLabel(selectedRow.row_type) }}
                <span class="admin-hint">({{ selectedRow.source_id }})</span>
              </h4>
              <p class="admin-hint">
                Родительская группа, тип строки и принадлежность таблице не изменяются.
              </p>
              <form class="fop-edit-form" novalidate @submit.prevent="saveRow">
                <label class="admin-field">
                  Код
                  <input
                    v-model="rowForm.code"
                    type="text"
                    :aria-invalid="fieldErrors.code ? 'true' : undefined"
                  />
                  <span v-if="fieldErrors.code" class="admin-error" role="alert">
                    {{ fieldErrors.code }}
                  </span>
                </label>
                <label class="admin-field">
                  Текст
                  <textarea
                    v-model="rowForm.text"
                    rows="5"
                    :aria-invalid="fieldErrors.text ? 'true' : undefined"
                  ></textarea>
                  <span v-if="fieldErrors.text" class="admin-error" role="alert">
                    {{ fieldErrors.text }}
                  </span>
                </label>
                <label class="admin-field">
                  Дополнительные колонки (JSON-объект)
                  <textarea
                    v-model="rowForm.extraText"
                    rows="3"
                    class="fop-json"
                    placeholder='{"practice_hours": 1}'
                    :aria-invalid="fieldErrors.extra ? 'true' : undefined"
                  ></textarea>
                  <span v-if="fieldErrors.extra" class="admin-error" role="alert">
                    {{ fieldErrors.extra }}
                  </span>
                </label>
                <label class="admin-field">
                  Порядок среди соседей
                  <input
                    v-model="rowForm.order_index"
                    type="number"
                    min="0"
                    :aria-invalid="fieldErrors.order_index ? 'true' : undefined"
                  />
                  <span v-if="fieldErrors.order_index" class="admin-error" role="alert">
                    {{ fieldErrors.order_index }}
                  </span>
                </label>
                <p v-if="fieldErrors.fields" class="admin-error" role="alert">{{ fieldErrors.fields }}</p>
                <button type="submit" :disabled="busy">
                  {{ busy ? 'Сохранение...' : 'Сохранить строку' }}
                </button>
              </form>
            </template>
          </aside>
        </div>
      </template>
    </section>
  </template>
</template>
