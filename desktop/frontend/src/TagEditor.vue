<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { searchTags, tagNamespaces, type TagSuggestion } from './library'
import type { Editor } from './editor'

const props = defineProps<{ session: Editor }>()
const { tags, namespace, name, canSave, save, addTag, editTag } = props.session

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

function choose(choice: TagSuggestion | null) {
  addTag(choice ?? undefined)
  focused.value = false
}

function keydown(event: KeyboardEvent) {
  if (event.isComposing) return
  if (event.key === 'Escape') focused.value = false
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

function translation(tag: Pick<TagSuggestion, 'display_name' | 'name'>) {
  // Keep translation text without requesting remote Markdown icons.
  const label = tag.display_name?.replace(/!\[[^\]]*\]\([^)]*\)/g, '').trim()
  return label === tag.name ? '' : label
}

function label(item: TagSuggestion) {
  const display = translation(item)
  const text = display ? `${display} (${item.name})` : item.name
  return namespace.value.trim() ? text : `${item.namespace}: ${text}`
}
</script>

<template>
  <section class="mt-4">
    <h3 class="text-xs text-slate-600">标签</h3>
    <div class="mt-2 flex flex-wrap gap-1.5">
      <span v-for="tag in tags" :key="JSON.stringify([tag.namespace, tag.name])"
            class="inline-flex max-w-full items-center rounded-md bg-slate-100 pl-2 text-xs">
        <span>{{ tag.namespace }}:{{ tag.name }} {{ translation(tag) }}</span>
        <button :disabled="!canSave || !tag.id" :class="tag.origin === 'manual' ? 'text-amber-800' : 'text-slate-600'"
                :aria-label="(tag.origin === 'manual' ? '取消手动 ' : '标为手动 ') + tag.namespace + ':' + tag.name"
                title="点击切换标签来源，手动标签在拉取时保留" @click="save(tag)">
          {{ tag.origin === 'manual' ? '手动' : '自动' }}
        </button>
        <button class="text-slate-600 hover:text-rose-700" :aria-label="'移除 ' + tag.namespace + ':' + tag.name"
                @click="editTag(tag, true)">×</button>
      </span>
      <span v-if="!tags.length" class="text-xs text-slate-500">暂无标签</span>
    </div>
    <form class="mt-2 flex gap-2" @submit.prevent="addTag()">
      <input v-model="namespace" placeholder="命名空间" aria-label="命名空间" list="namespaces" class="w-1/3" @focus="loadNamespaces">
      <datalist id="namespaces">
        <option v-for="ns in namespaces" :key="ns" :value="ns"></option>
      </datalist>
      <input v-model="name" placeholder="原名或译名" aria-label="标签名称" class="min-w-0 flex-1" autocomplete="off"
             role="combobox" aria-autocomplete="list" aria-controls="tag-options" :aria-expanded="!!choices.length"
             :aria-activedescendant="choices.length ? 'tag-choice-' + index : undefined"
             @focus="focused = true" @input="focused = true" @blur="focused = false" @keydown="keydown">
      <button class="secondary shrink-0" type="submit">添加</button>
    </form>
    <div v-if="choices.length" id="tag-options" ref="list" role="listbox" aria-label="候选标签"
         class="mt-1 max-h-48 overflow-auto rounded-lg border border-slate-200 bg-white shadow-sm" @mousedown.prevent>
      <button v-for="(choice, i) in choices" :key="i" :id="'tag-choice-' + i" tabindex="-1"
              type="button" role="option" :aria-selected="i === index" :class="{ 'bg-teal-50': i === index }"
              class="w-full justify-between px-3 py-1.5 text-left" @mousemove="index = i" @click="choose(choice)">
        <span v-if="choice">{{ label(choice) }}</span>
        <span v-else class="text-teal-800">＋ 添加新标签 “{{ name.trim() }}”</span>
        <span v-if="choice?.usage" class="shrink-0 text-xs text-slate-500">{{ choice.usage }} 本</span>
      </button>
    </div>
  </section>
</template>

<style scoped>
span button {
  padding: 0.4rem;
  font-size: 0.75rem;
  flex-shrink: 0;
}
input {
  border: 1px solid var(--color-slate-300);
  border-radius: 0.5rem;
  padding: 0.4rem;
  outline-color: var(--color-teal-700);
}
</style>
