<script setup>
import { onBeforeUnmount, watch } from 'vue'
import { relatedLabel, relatedLink } from '../related'

const props = defineProps({
  message: { type: String, default: '' },
  details: { type: Array, default: () => [] },
  duration: { type: Number, default: 6000 },
  role: { type: String, default: 'alert' },
  variant: { type: String, default: 'error' }
})
const emit = defineEmits(['close'])

let timer = 0

function clearTimer() {
  if (timer) {
    window.clearTimeout(timer)
    timer = 0
  }
}

watch(
  [() => props.message, () => props.details.length],
  ([message]) => {
    clearTimer()
    if (message && props.details.length === 0 && props.duration > 0) {
      timer = window.setTimeout(() => emit('close'), props.duration)
    }
  },
  { immediate: true }
)

onBeforeUnmount(clearTimer)

function close() {
  clearTimer()
  emit('close')
}

function detailText(item) {
  return item.count ? `${relatedLabel(item)} (${item.count})` : relatedLabel(item)
}
</script>

<template>
  <Teleport to="body">
    <div
      v-if="message"
      class="admin-toast"
      :class="{ 'admin-toast--success': variant === 'success' }"
      :role="role"
    >
      <div class="admin-toast__body">
        <span class="admin-toast__text">{{ message }}</span>
        <ul v-if="details.length" class="admin-toast__links">
          <li v-for="(item, index) in details" :key="`${item.kind}-${item.id}-${index}`">
            <router-link v-if="relatedLink(item)" :to="relatedLink(item)" @click="close">
              {{ detailText(item) }}
            </router-link>
            <span v-else>{{ detailText(item) }}</span>
          </li>
        </ul>
      </div>
      <button type="button" class="admin-toast__close" aria-label="Закрыть" @click="close">×</button>
    </div>
  </Teleport>
</template>
