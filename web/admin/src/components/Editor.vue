<script setup>
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { EditorContent, useEditor } from '@tiptap/vue-3'
import StarterKit from '@tiptap/starter-kit'
import CodeBlockLowlight from '@tiptap/extension-code-block-lowlight'
import Image from '@tiptap/extension-image'
import { createLowlight, common } from 'lowlight'
import TurndownService from 'turndown'
import { gfm } from '@joplin/turndown-plugin-gfm'
import renderMathInElement from 'katex/contrib/auto-render'
import { api } from '../api'
import { markdownToHtml, protectHtmlMath, restoreMathTokens } from '../markdown'
import { sanitizeHtml } from '../sanitize'
import DrawingDialog from './DrawingDialog.vue'

const props = defineProps({
  modelValue: { type: String, default: '' },
  uploadUrl: { type: String, default: '' },
  disabled: { type: Boolean, default: false }
})
const emit = defineEmits(['update:modelValue', 'uploading', 'error'])

const ALLOWED_IMAGE_TYPES = new Set(['image/png', 'image/jpeg', 'image/gif', 'image/webp'])
const MAX_IMAGE_BYTES = 5 * 1024 * 1024
const DRAWING_URL_PATTERN = /^\/drawings\/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.svg$/i

const uploading = ref(false)
let uploadCount = 0
const drawingOpen = ref(false)
const editingDrawing = ref(null)
let editingImage = null

const lowlight = createLowlight(common)
const turndown = new TurndownService({ headingStyle: 'atx', codeBlockStyle: 'fenced' })
turndown.use(gfm)
const preview = ref(null)

function serializeMarkdown() {
  const protectedHtml = protectHtmlMath(editor.value.getHTML())
  const markdown = turndown.turndown(protectedHtml.html)
  return restoreMathTokens(markdown, protectedHtml.prefix, protectedHtml.segments)
}

const editor = useEditor({
  content: markdownToHtml(props.modelValue || ''),
  extensions: [
    StarterKit.configure({ codeBlock: false }),
    CodeBlockLowlight.configure({ lowlight }),
    Image.configure({ inline: true })
  ],
  editorProps: {
    handlePaste: (_view, event) => {
      if (!props.uploadUrl) {
        return false
      }
      const files = imageFiles(event.clipboardData?.files)
      if (!files.length) {
        return false
      }
      event.preventDefault()
      uploadImages(files)
      return true
    },
    handleDrop: (_view, event, _slice, moved) => {
      if (moved || !props.uploadUrl) {
        return false
      }
      const files = imageFiles(event.dataTransfer?.files)
      if (!files.length) {
        return false
      }
      event.preventDefault()
      uploadImages(files)
      return true
    }
  },
  onUpdate: () => {
    const markdown = serializeMarkdown()
    emit('update:modelValue', markdown)
    renderPreview(markdown)
  }
})

function imageFiles(files) {
  return Array.from(files || []).filter((file) => ALLOWED_IMAGE_TYPES.has(file.type))
}

async function uploadImages(files) {
  uploadCount += 1
  uploading.value = true
  if (uploadCount === 1) {
    emit('uploading', true)
  }
  try {
    for (const file of files) {
      if (file.size > MAX_IMAGE_BYTES) {
        emit('error', 'Файл больше 5 МиБ')
        continue
      }
      const data = new FormData()
      data.append('file', file)
      try {
        const result = await api(props.uploadUrl, { method: 'POST', body: data })
        editor.value?.chain().focus().setImage({ src: result.url, alt: '' }).run()
      } catch (err) {
        emit('error', err.message || 'Не удалось загрузить изображение')
      }
    }
  } finally {
    uploadCount -= 1
    if (uploadCount === 0) {
      uploading.value = false
      emit('uploading', false)
    }
  }
}

watch(
  () => props.disabled,
  (value) => {
    editor.value?.setEditable(!value)
  },
  { immediate: true }
)

watch(
  () => props.modelValue,
  (value) => {
    if (editor.value) {
      const current = serializeMarkdown()
      if (current !== value) {
        editor.value.commands.setContent(markdownToHtml(value || ''), { emitUpdate: false })
      }
    }
    renderPreview(value)
  },
  { immediate: true }
)

function renderPreview(markdown) {
  nextTick(() => {
    if (!preview.value) {
      return
    }
    preview.value.innerHTML = sanitizeHtml(markdownToHtml(markdown || ''))
    renderMathInElement(preview.value, {
      delimiters: [
        { left: '$$', right: '$$', display: true },
        { left: '$', right: '$', display: false }
      ],
      throwOnError: false
    })
  })
}

function insertFormula() {
  const formula = window.prompt('Формула LaTeX', 'x^2')
  if (formula && editor.value) {
    editor.value.chain().focus().insertContent('$' + formula + '$').run()
  }
}

let drawingSelection = null

function openDrawing() {
  drawingSelection = editor.value?.state.selection ?? null
  editingDrawing.value = null
  editingImage = null
  drawingOpen.value = true
}

function insertDrawing({ url, caption }) {
  if (!url || !editor.value) {
    drawingOpen.value = false
    return
  }
  const captionText = String(caption || '').trim()
  const chain = editor.value.chain().focus()
  if (drawingSelection) {
    chain.setTextSelection({ from: drawingSelection.from, to: drawingSelection.to })
  }
  chain.setImage({ src: url, alt: captionText })
  if (captionText) {
    // Markdown не выводит alt под изображением: дублируем подпись отдельной
    // курсивной строкой, как у иллюстраций теории.
    chain.insertContent({
      type: 'paragraph',
      content: [{ type: 'text', text: captionText, marks: [{ type: 'italic' }] }]
    })
  }
  chain.run()
  drawingSelection = null
  drawingOpen.value = false
}

function findImageNode(view, img, src) {
  const doc = view.state.doc
  let base = null
  try {
    base = view.posAtDOM(img, 0)
  } catch {
    base = null
  }
  const candidates = []
  if (typeof base === 'number') {
    for (let delta = -2; delta <= 2; delta += 1) {
      candidates.push(base + delta)
    }
  }
  let fallback = null
  for (const pos of candidates) {
    if (pos < 0 || pos > doc.content.size) {
      continue
    }
    const node = doc.nodeAt(pos)
    if (!node || node.type.name !== 'image' || node.attrs.src !== src) {
      continue
    }
    try {
      const domNode = view.nodeDOM(pos)
      if (domNode === img || (domNode instanceof Node && domNode.contains(img))) {
        return { pos, node }
      }
    } catch {
      // Позиция вне отрисованного DOM — проверим следующие кандидаты.
    }
    if (!fallback) {
      fallback = { pos, node }
    }
  }
  return fallback
}

function onEditorClick(event) {
  if (props.disabled || !editor.value) {
    return
  }
  const target = event.target
  if (!(target instanceof Element)) {
    return
  }
  const img = target.closest('img')
  if (!img) {
    return
  }
  const content = editor.value.view.dom
  if (!content || !content.contains(img)) {
    return
  }
  const src = img.getAttribute('src') || ''
  const match = src.match(DRAWING_URL_PATTERN)
  if (!match) {
    return
  }
  const found = findImageNode(editor.value.view, img, src)
  if (!found) {
    return
  }
  event.preventDefault()
  const alt = img.getAttribute('alt') || ''
  editingImage = { pos: found.pos, oldCaption: alt }
  editingDrawing.value = {
    id: match[1].toLowerCase(),
    url: src,
    caption: alt,
    alt
  }
  drawingOpen.value = true
}

function isItalicCaption(node, oldCaption) {
  if (!oldCaption || node.type.name !== 'paragraph') {
    return false
  }
  if (String(node.textContent || '').trim() !== oldCaption) {
    return false
  }
  let ok = node.childCount > 0
  node.forEach((child) => {
    if (!child.isText || !child.marks.some((mark) => mark.type.name === 'italic')) {
      ok = false
    }
  })
  return ok
}

function onDrawingUpdate(payload) {
  if (!editor.value || !editingImage) {
    return
  }
  const { url, caption } = payload
  const doc = editor.value.state.doc
  let targetPos = editingImage.pos
  let node = doc.nodeAt(targetPos)
  if (!node || node.type.name !== 'image') {
    targetPos = editingImage.pos - 1
    node = doc.nodeAt(targetPos)
  }
  if (!node || node.type.name !== 'image') {
    editingImage = null
    return
  }
  const newCaption = String(caption || '').trim()
  const oldCaption = String(editingImage.oldCaption || '').trim()
  const tr = editor.value.state.tr
  tr.setNodeMarkup(targetPos, undefined, {
    ...node.attrs,
    src: url,
    alt: newCaption
  })
  const $pos = doc.resolve(targetPos)
  if ($pos.depth >= 1) {
    const nextPos = $pos.after(1)
    const nextNode = doc.nodeAt(nextPos)
    if (nextNode && isItalicCaption(nextNode, oldCaption)) {
      if (newCaption) {
        const marks = [editor.value.schema.marks.italic.create()]
        tr.replaceWith(nextPos + 1, nextPos + nextNode.nodeSize - 1, editor.value.schema.text(newCaption, marks))
      } else {
        tr.delete(nextPos, nextPos + nextNode.nodeSize)
      }
    }
  }
  editingImage = null
  editor.value.view.dispatch(tr)
}

onMounted(() => {
  renderPreview(props.modelValue)
})

onBeforeUnmount(() => {
  editor.value?.destroy()
})
</script>

<template>
  <div>
    <div v-if="editor" class="editor-toolbar">
      <button type="button" :disabled="disabled" @click="editor.chain().focus().toggleBold().run()">Ж</button>
      <button type="button" :disabled="disabled" @click="editor.chain().focus().toggleItalic().run()">К</button>
      <button type="button" :disabled="disabled" @click="editor.chain().focus().toggleHeading({ level: 2 }).run()">H2</button>
      <button type="button" :disabled="disabled" @click="editor.chain().focus().toggleBulletList().run()">Список</button>
      <button type="button" :disabled="disabled" @click="editor.chain().focus().toggleCodeBlock().run()">Код</button>
      <button type="button" :disabled="disabled" @click="insertFormula">Формула</button>
      <button type="button" :disabled="disabled" @click="openDrawing">Рисунок</button>
    </div>
    <div class="editor-grid">
      <EditorContent
        :editor="editor"
        class="editor-surface"
        :class="{ 'editor-surface--disabled': disabled }"
        @click="onEditorClick"
      />
      <div ref="preview" class="editor-preview"></div>
    </div>
    <p v-if="uploading" class="admin-hint" role="status">Загрузка изображения…</p>
    <DrawingDialog
      v-model:open="drawingOpen"
      :drawing="editingDrawing"
      @insert="insertDrawing"
      @update="onDrawingUpdate"
    />
  </div>
</template>
