<script setup>
import { nextTick, onMounted, ref, watch } from 'vue'
import { marked } from 'marked'
import renderMathInElement from 'katex/contrib/auto-render'

const props = defineProps({
  source: { type: String, default: '' },
  plain: { type: Boolean, default: false }
})

const root = ref(null)

const blockedTags = new Set([
  'SCRIPT', 'STYLE', 'IFRAME', 'OBJECT', 'EMBED', 'LINK', 'META', 'FORM',
  'INPUT', 'BUTTON', 'TEXTAREA', 'SELECT'
])

function sanitize(html) {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  for (const element of doc.body.querySelectorAll('*')) {
    if (blockedTags.has(element.tagName)) {
      element.remove()
      continue
    }
    for (const attribute of [...element.attributes]) {
      const name = attribute.name.toLowerCase()
      if (name.startsWith('on')) {
        element.removeAttribute(attribute.name)
        continue
      }
      if ((name === 'href' || name === 'src') && /^\s*javascript:/i.test(attribute.value)) {
        element.removeAttribute(attribute.name)
      }
    }
  }

  return doc.body.innerHTML
}

function render() {
  nextTick(() => {
    if (!root.value) {
      return
    }
    if (props.plain) {
      root.value.textContent = props.source || ''
      return
    }
    root.value.innerHTML = sanitize(marked.parse(props.source || ''))
    renderMathInElement(root.value, {
      delimiters: [
        { left: '$$', right: '$$', display: true },
        { left: '$', right: '$', display: false }
      ],
      throwOnError: false
    })
  })
}

watch(() => [props.source, props.plain], render)
onMounted(render)
</script>

<template>
  <div ref="root" class="md-view" :class="{ 'md-view--plain': plain }"></div>
</template>
