<script setup>
import { nextTick, onMounted, ref, watch } from 'vue'
import renderMathInElement from 'katex/contrib/auto-render'
import { markdownToHtml } from '../markdown'
import { sanitizeHtml } from '../sanitize'

const props = defineProps({
  source: { type: String, default: '' },
  plain: { type: Boolean, default: false }
})

const root = ref(null)

function render() {
  nextTick(() => {
    if (!root.value) {
      return
    }
    if (props.plain) {
      root.value.textContent = props.source || ''
      return
    }
    root.value.innerHTML = sanitizeHtml(markdownToHtml(props.source || ''))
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
