<script setup lang="ts">
import { ref, watch } from 'vue'
import FetchTagsButton from './FetchTagsButton.vue'
import UiIcon from './UiIcon.vue'

const props = defineProps<{ disabled: boolean }>()
defineEmits<{ verify: []; open: [] }>()
const expanded = ref(false)
const tools = ref<HTMLElement>()
const trigger = ref<HTMLButtonElement>()

function show(open: boolean) {
  expanded.value = open
  trigger.value?.focus()
}

function outside(event: Event) {
  if (!tools.value?.contains(event.target as Node)) expanded.value = false
}

watch(expanded, (open, _, onCleanup) => {
  if (!open) return
  document.addEventListener('pointerdown', outside)
  document.addEventListener('focusin', outside)
  onCleanup(() => {
    document.removeEventListener('pointerdown', outside)
    document.removeEventListener('focusin', outside)
  })
})
watch(() => props.disabled, () => { expanded.value = false })
</script>

<template>
  <div ref="tools" class="relative" @keydown.esc="show(false)">
    <button ref="trigger" :disabled="disabled" aria-controls="library-tools" :aria-expanded="expanded"
            title="深度校验、补全标签、只读打开" class="hover:bg-slate-100 aria-expanded:bg-slate-100"
            @click="show(!expanded)">
      更多工具 <UiIcon name="down" class="size-3.5" />
    </button>
    <div v-show="expanded" id="library-tools" role="group" aria-label="更多工具"
         class="absolute top-full right-0 z-30 mt-2 w-44 rounded-xl border border-slate-200 bg-white p-1.5 shadow-lg"
         @click.capture="show(false)">
      <button :disabled="disabled" aria-haspopup="dialog" title="离线扫描并逐页校验 CBZ，耗时较长" @click="$emit('verify')">
        <UiIcon name="check" />深度校验
      </button>
      <FetchTagsButton :disabled="disabled"><UiIcon name="tag" />补全标签 <span class="ml-auto text-xs text-slate-500">联网</span></FetchTagsButton>
      <hr class="my-1 border-slate-100">
      <button :disabled="disabled" @click="$emit('open')"><UiIcon name="folder" />只读打开…</button>
    </div>
  </div>
</template>

<style scoped>
#library-tools :deep(button) {
  width: 100%;
  justify-content: start;
  border: 0;
  padding: 0.55rem 0.75rem;
  gap: 0.65rem;
}
#library-tools :deep(button:hover) { background: var(--color-teal-50); }
#library-tools :deep(svg) { color: var(--color-slate-500); }
</style>
