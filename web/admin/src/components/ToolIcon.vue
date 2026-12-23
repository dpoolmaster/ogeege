<script setup>
defineProps({
  name: { type: String, required: true },
  size: { type: [Number, String], default: 20 }
})
</script>

<template>
  <svg
    class="tool-icon"
    :width="size"
    :height="size"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.75"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
    focusable="false"
  >
    <template v-if="name === 'select'">
      <path d="M5 4l13 7-6 1.5L10 19z" />
    </template>
    <template v-else-if="name === 'pen'">
      <path d="M4 20l4-1 10-10a2 2 0 0 0-3-3L5 16l-1 4z" />
      <path d="M13.5 6.5l3 3" />
    </template>
    <template v-else-if="name === 'eraser'">
      <path d="M8 19l-4-4a1.5 1.5 0 0 1 0-2l9-9a1.5 1.5 0 0 1 2 0l4 4a1.5 1.5 0 0 1 0 2L11 19H8z" />
      <path d="M10 8l6 6" />
      <path d="M11 19h9" />
    </template>
    <template v-else-if="name === 'line'">
      <path d="M4 19L20 5" />
      <circle cx="4" cy="19" r="1.2" />
      <circle cx="20" cy="5" r="1.2" />
    </template>
    <template v-else-if="name === 'rect'">
      <rect x="4" y="6" width="16" height="12" rx="1" />
    </template>
    <template v-else-if="name === 'parallelogram'">
      <polygon points="7,6 21,6 17,18 3,18" />
    </template>
    <template v-else-if="name === 'rhombus'">
      <polygon points="12,4 20,12 12,20 4,12" />
    </template>
    <template v-else-if="name === 'triangle-acute'">
      <polygon points="12,5 19,18 5,18" />
    </template>
    <template v-else-if="name === 'triangle-right'">
      <polygon points="5,5 5,18 19,18" />
    </template>
    <template v-else-if="name === 'triangle-right-right'">
      <polygon points="19,5 19,18 5,18" />
    </template>
    <template v-else-if="name === 'triangle-obtuse'">
      <polygon points="9,14 21,18 3,18" />
    </template>
    <template v-else-if="name === 'triangle-obtuse-base'">
      <polygon points="3,5 21,18 10,18" />
    </template>
    <template v-else-if="name === 'triangle-obtuse-base-right'">
      <polygon points="21,5 3,18 14,18" />
    </template>
    <template v-else-if="name === 'ellipse'">
      <ellipse cx="12" cy="12" rx="8" ry="6" />
    </template>
    <template v-else-if="name === 'arc'">
      <path d="M4 17 Q12 4 20 17" />
    </template>
    <template v-else-if="name === 'cuboid'">
      <path d="M4 9l4-3h12v12l-4 3H4z" />
      <path d="M4 9h12v12" />
      <path d="M16 9l4-3" />
    </template>
    <template v-else-if="name === 'trapezoid-isosceles'">
      <polygon points="8,6 16,6 20,18 4,18" />
    </template>
    <template v-else-if="name === 'trapezoid-right-left'">
      <polygon points="4,6 12,6 20,18 4,18" />
    </template>
    <template v-else-if="name === 'trapezoid-right-right'">
      <polygon points="12,6 20,6 20,18 4,18" />
    </template>
    <template v-else-if="name === 'trapezoid-free'">
      <polygon points="10,6 18,6 21,18 4,18" />
      <path d="M10 6L8 18" />
    </template>
    <template v-else-if="name === 'right-angle'">
      <polyline points="5,5 12,12 19,5" />
    </template>
    <template v-else-if="name === 'text'">
      <path d="M5 19L12 5l7 14" />
      <path d="M8 13h8" />
    </template>
    <template v-else-if="name === 'undo'">
      <path d="M9 7L4 12l5 5" />
      <path d="M4 12h10a5 5 0 0 1 0 10h-2" />
    </template>
    <template v-else-if="name === 'redo'">
      <path d="M15 7l5 5-5 5" />
      <path d="M20 12H10a5 5 0 0 0 0 10h2" />
    </template>
    <template v-else-if="name === 'copy'">
      <rect x="8" y="8" width="11" height="11" rx="1" />
      <path d="M5 16V6a1 1 0 0 1 1-1h9" />
    </template>
    <template v-else-if="name === 'paste'">
      <rect x="5" y="5" width="14" height="16" rx="1" />
      <path d="M9 5V3h6v2" />
      <path d="M8 12h8M8 16h6" />
    </template>
    <template v-else-if="name === 'clear'">
      <path d="M4 7h16" />
      <path d="M9 7V4h6v3" />
      <path d="M6 7l1 13h10l1-13" />
      <path d="M10 11v6M14 11v6" />
    </template>
    <template v-else-if="name.startsWith('width-')">
      <path d="M4 12h16" :stroke-width="Number(name.slice(6))" />
    </template>
  </svg>
</template>
