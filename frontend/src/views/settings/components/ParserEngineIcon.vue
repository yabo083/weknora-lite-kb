<template>
  <svg
    class="parser-engine-icon"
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
    <template v-if="kind === 'local'">
      <rect x="3.5" y="4.5" width="17" height="6" rx="1.5" />
      <rect x="3.5" y="13.5" width="17" height="6" rx="1.5" />
      <path d="M7 7.5h.01M7 16.5h.01" />
    </template>
    <template v-else-if="kind === 'office'">
      <path d="M14 3.5H7A1.5 1.5 0 0 0 5.5 5v14A1.5 1.5 0 0 0 7 20.5h10a1.5 1.5 0 0 0 1.5-1.5V8Z" />
      <path d="M14 3.5V8h4.5" />
      <path d="M8.75 12.5h6.5M8.75 16h4.5" />
    </template>
    <template v-else-if="kind === 'cloud'">
      <path d="M7.6 18.5h9.3a3.5 3.5 0 0 0 .4-6.98A5.5 5.5 0 0 0 6.68 9.3 4.6 4.6 0 0 0 7.6 18.5Z" />
    </template>
    <template v-else-if="kind === 'vision'">
      <path d="M3.2 12S6.7 6 12 6s8.8 6 8.8 6-3.5 6-8.8 6-8.8-6-8.8-6Z" />
      <circle cx="12" cy="12" r="2.75" />
    </template>
    <template v-else>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M3.5 12h17" />
      <path d="M12 3.5c2.5 2.4 3.8 5.3 3.8 8.5s-1.3 6.1-3.8 8.5c-2.5-2.4-3.8-5.3-3.8-8.5s1.3-6.1 3.8-8.5Z" />
    </template>
  </svg>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { parserEngineIcon } from '../parserEngineDisplay'

const props = withDefaults(
  defineProps<{
    engine: string
    size?: number
  }>(),
  { size: 18 },
)

const kind = computed(() => parserEngineIcon(props.engine))
</script>
