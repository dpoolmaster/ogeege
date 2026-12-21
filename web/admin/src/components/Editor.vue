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
const uploading = ref(false)
const drawingOpen = ref(false)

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
  uploading.value = true
  emit('uploading', true)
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
    uploading.value = false
    emit('uploading', false)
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
      <EditorContent :editor="editor" class="editor-surface" :class="{ 'editor-surface--disabled': disabled }" />
      <div ref="preview" class="editor-preview"></div>
    </div>
    <p v-if="uploading" class="admin-hint" role="status">Загрузка изображения…</p>
    <DrawingDialog v-model:open="drawingOpen" @insert="insertDrawing" />
  </div>
</template>
