<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { searchTags, tagNamespaces, type TagSuggestion } from './library'
import { tagHeading, tagLabel, type Editor } from './editor'

const props = defineProps<{ session: Editor; fixedNamespace?: string }>()
const { tagInputs, addTag } = props.session
const fixed = props.fixedNamespace ?? ''
const heading = tagHeading(fixed)
const namespace = fixed ? ref(fixed) : props.session.namespace
const name = computed({
  get: () => tagInputs.get(fixed) ?? '',
  set(value: string) {
    if (value) tagInputs.set(fixed, value)
    else tagInputs.delete(fixed)
  },
})
const opened = ref(!fixed || tagInputs.has(fixed))
const input = ref<HTMLInputElement>()
const opener = ref<HTMLButtonElement>()
const optionsId = fixed ? 'tag-options-' + fixed : 'tag-options'

function toggleInline(open: boolean) {
  opened.value = open
  if (!open) name.value = ''
  nextTick(() => (open ? input : opener).value?.focus())
}

const namespaces = ref(['artist', 'group', 'cosplayer', 'language', 'character', 'parody', 'male', 'female', 'other', 'tag'])
async function loadNamespaces() {
  try {
    namespaces.value = [...new Set([...namespaces.value, ...await tagNamespaces()])]
  } catch {
    // The namespace can still be typed directly.
  }
}

const list = ref<HTMLElement>()
const index = ref(0)
const focused = ref(false)
const suggestions = ref<TagSuggestion[]>([])

watch([name, namespace, focused], ([raw, ns, active], _, cleanup) => {
  index.value = 0
  suggestions.value = []
  if (!active || !raw.trim()) return
  let cancelled = false
  const timer = setTimeout(async () => {
    try {
      const results = await searchTags(raw.trim(), ns.trim())
      if (!cancelled) suggestions.value = results ?? []
    } catch {
      // Lookup is optional. The user can still add the raw name.
    }
  }, 200)
  cleanup(() => {
    cancelled = true
    clearTimeout(timer)
  })
})

const choices = computed(() => {
  const q = name.value.trim()
  if (!focused.value || !q) return []
  const results = suggestions.value
  if (!namespace.value.trim() || results.some(tag => tag.name.toLowerCase() === q.toLowerCase())) return results
  return [...results, null] // A final option creates the typed name.
})

function choose(choice?: TagSuggestion | null) {
  const tag = choice ?? { namespace: namespace.value.trim(), name: name.value.trim() }
  if (!addTag(tag)) return
  focused.value = false
  if (fixed) toggleInline(false)
  else {
    namespace.value = tag.namespace
    name.value = ''
  }
}

function keydown(event: KeyboardEvent) {
  if (event.isComposing) return
  if (event.key === 'Escape') {
    if (fixed && !choices.value.length) toggleInline(false)
    focused.value = false
  }
  else if (!choices.value.length) return
  else if (event.key === 'Enter') choose(choices.value[index.value])
  else if (event.key === 'ArrowDown') index.value = Math.min(index.value + 1, choices.value.length - 1)
  else if (event.key === 'ArrowUp') index.value = Math.max(index.value - 1, 0)
  else return
  event.preventDefault()
}

watch([index, choices], () => {
  list.value?.children[index.value]?.scrollIntoView?.({ block: 'nearest' })
}, { flush: 'post' })

function label(item: TagSuggestion) {
  const text = tagLabel(item)
  return namespace.value.trim() ? text : `${item.namespace}: ${text}`
}
</script>

<template>
  <button v-if="!opened" ref="opener" class="add border border-dashed border-teal-300 text-teal-800 hover:bg-teal-50"
          :aria-label="'添加' + heading" @click="toggleInline(true)">＋ 添加</button>
  <section v-else :class="fixed ? 'inline-editor min-w-0 basis-full' : 'mt-4'">
    <h3 v-if="!fixed" class="mb-2 text-xs text-slate-600">添加标签</h3>
    <form class="flex gap-2" @submit.prevent="choose()">
      <template v-if="!fixed">
        <input v-model="namespace" placeholder="命名空间" aria-label="命名空间" list="namespaces" class="w-1/3" @focus="loadNamespaces">
        <datalist id="namespaces">
          <option v-for="ns in namespaces" :key="ns" :value="ns"></option>
        </datalist>
      </template>
      <input ref="input" v-model="name" placeholder="原名或译名" :aria-label="fixed ? heading + '名称' : '标签名称'" class="min-w-0 flex-1" autocomplete="off"
             role="combobox" aria-autocomplete="list" :aria-controls="optionsId" :aria-expanded="!!choices.length"
             :aria-activedescendant="choices.length ? optionsId + '-' + index : undefined"
             @focus="focused = true" @input="focused = true" @blur="focused = false" @keydown="keydown">
      <button class="secondary shrink-0" type="submit" :aria-label="fixed ? '确认添加' + heading : undefined">添加</button>
      <button v-if="fixed" type="button" class="shrink-0 text-slate-600" :aria-label="'取消添加' + heading"
              @click="toggleInline(false)">取消</button>
    </form>
    <div v-if="choices.length" :id="optionsId" ref="list" role="listbox" aria-label="候选标签"
         class="mt-1 max-h-48 overflow-auto rounded-lg border border-slate-200 bg-white shadow-sm" @mousedown.prevent>
      <button v-for="(choice, i) in choices" :key="i" :id="optionsId + '-' + i" tabindex="-1"
              type="button" role="option" :aria-selected="i === index" :class="{ 'bg-teal-50': i === index }"
              class="w-full justify-between px-3 py-1.5 text-left" @mousemove="index = i" @click="choose(choice)">
        <span v-if="choice" class="min-w-0 wrap-anywhere">{{ label(choice) }}</span>
        <span v-else class="min-w-0 wrap-anywhere text-teal-800">＋ 添加新标签 “{{ name.trim() }}”</span>
        <span v-if="choice?.usage" class="shrink-0 text-xs text-slate-500">{{ choice.usage }} 本</span>
      </button>
    </div>
  </section>
</template>

<style scoped>
button.add, .inline-editor button {
  font-size: 0.75rem;
  padding: 0.25rem 0.45rem;
}
button.add {
  padding-block: 0.125rem;
  border-radius: 0.375rem;
}
input {
  border: 1px solid var(--color-slate-300);
  border-radius: 0.5rem;
  padding: 0.4rem;
  outline-color: var(--color-teal-700);
}
</style>
