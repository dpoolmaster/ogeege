<script setup>
import { computed, onBeforeUnmount, onMounted, nextTick, ref, watch } from 'vue'

// TopicSelect — список тем с выделением названий крупных тем полужирным.
// Нативный <select> не позволяет управлять начертанием пунктов в Chromium,
// поэтому используется список с ролями listbox/option.
const props = defineProps({
  modelValue: { type: String, default: '' },
  groups: { type: Array, default: () => [] },
  placeholder: { type: String, default: 'Выберите тему' }
})
const emit = defineEmits(['update:modelValue', 'change'])
defineOptions({ inheritAttrs: false })

const root = ref(null)
const button = ref(null)
const listbox = ref(null)
const expanded = ref(false)
const activeIndex = ref(-1)

// flat — все выбираемые пункты подряд: по нему ходит клавиатура.
const flat = computed(() => props.groups.flatMap((group) => group.options))
const indexById = computed(() => new Map(flat.value.map((option, index) => [option.id, index])))

const selected = computed(() => flat.value.find((option) => option.id === props.modelValue) || null)
const triggerText = computed(() => (selected.value ? selected.value.label : props.placeholder))
const activeId = computed(() => {
  const option = flat.value[activeIndex.value]
  return option ? optionId(option) : undefined
})

function optionId(option) {
  return `topic-select-option-${option.id}`
}

function open() {
  if (expanded.value) {
    return
  }
  expanded.value = true
  const index = flat.value.findIndex((option) => option.id === props.modelValue)
  activeIndex.value = index === -1 ? 0 : index
  nextTick(() => {
    listbox.value?.focus()
    scrollActiveIntoView()
  })
}

function close(refocus = true) {
  if (!expanded.value) {
    return
  }
  expanded.value = false
  activeIndex.value = -1
  if (refocus) {
    nextTick(() => button.value?.focus())
  }
}

function toggle() {
  if (expanded.value) {
    close()
    return
  }
  open()
}

function choose(index) {
  const option = flat.value[index]
  if (!option) {
    return
  }
  close()
  if (option.id !== props.modelValue) {
    emit('update:modelValue', option.id)
    emit('change', option.id)
  }
}

function move(delta) {
  if (flat.value.length === 0) {
    return
  }
  const next = activeIndex.value + delta
  activeIndex.value = Math.min(Math.max(next, 0), flat.value.length - 1)
  nextTick(scrollActiveIntoView)
}

function scrollActiveIntoView() {
  const node = listbox.value?.querySelector('[data-active="true"]')
  node?.scrollIntoView({ block: 'nearest' })
}

function onButtonKeydown(event) {
  if (event.key === 'ArrowDown' || event.key === 'ArrowUp' || event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    open()
  }
}

function onListboxKeydown(event) {
  switch (event.key) {
    case 'ArrowDown':
      event.preventDefault()
      move(1)
      break
    case 'ArrowUp':
      event.preventDefault()
      move(-1)
      break
    case 'Home':
      event.preventDefault()
      activeIndex.value = 0
      nextTick(scrollActiveIntoView)
      break
    case 'End':
      event.preventDefault()
      activeIndex.value = flat.value.length - 1
      nextTick(scrollActiveIntoView)
      break
    case 'Enter':
    case ' ':
      event.preventDefault()
      choose(activeIndex.value)
      break
    case 'Escape':
      event.preventDefault()
      close()
      break
    case 'Tab':
      close(false)
      break
  }
}

function onDocumentPointerDown(event) {
  if (expanded.value && !root.value?.contains(event.target)) {
    close(false)
  }
}

watch(() => props.groups, () => {
  if (activeIndex.value >= flat.value.length) {
    activeIndex.value = flat.value.length - 1
  }
})

onMounted(() => document.addEventListener('pointerdown', onDocumentPointerDown))
onBeforeUnmount(() => document.removeEventListener('pointerdown', onDocumentPointerDown))

// Индекс пункта в плоском списке нужен шаблону для навигации клавиатурой.
function optionIndex(option) {
  return indexById.value.get(option.id) ?? -1
}
</script>

<template>
  <div ref="root" class="topic-select">
    <button
      ref="button"
      v-bind="$attrs"
      type="button"
      class="topic-select__trigger"
      aria-haspopup="listbox"
      :aria-expanded="expanded ? 'true' : 'false'"
      @click="toggle"
      @keydown="onButtonKeydown"
    >
      <span class="topic-select__value" :class="{ 'topic-select__value--placeholder': !selected }">{{ triggerText }}</span>
      <span class="topic-select__arrow" aria-hidden="true">▾</span>
    </button>
    <ul
      v-if="expanded"
      ref="listbox"
      class="topic-select__list"
      role="listbox"
      tabindex="-1"
      :aria-activedescendant="activeId"
      @keydown="onListboxKeydown"
    >
      <template v-for="group in groups" :key="group.id">
        <li class="topic-select__group" role="presentation">{{ group.title }}</li>
        <li
          v-for="option in group.options"
          :key="option.id"
          :id="optionId(option)"
          role="option"
          :aria-selected="option.id === modelValue ? 'true' : 'false'"
          :data-active="optionIndex(option) === activeIndex ? 'true' : 'false'"
          class="topic-select__option"
          :class="{
            'topic-select__option--bold': option.bold,
            'topic-select__option--active': optionIndex(option) === activeIndex,
            'topic-select__option--selected': option.id === modelValue
          }"
          @click="choose(optionIndex(option))"
          @mouseenter="activeIndex = optionIndex(option)"
        >{{ option.label }}</li>
      </template>
    </ul>
  </div>
</template>
