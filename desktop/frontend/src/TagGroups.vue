<script setup lang="ts">
import { computed } from 'vue'
import { tagLabel, useLibraryViews, type Editor } from './editor'

const props = defineProps<{ session: Editor; primary?: boolean }>()
const { writable } = useLibraryViews()
const { tags, canSave, save, editTag } = props.session
const headings = { artist: '作者', group: '社团', cosplayer: 'Cosplayer', language: '语言标签' }
const groups = computed(() => props.primary
  ? Object.entries(headings).map(([ns, label]) => ({ label, items: tags.value.filter(t => t.namespace === ns) }))
  : [{ label: '其他标签', items: tags.value.filter(t => !Object.hasOwn(headings, t.namespace)) }])
</script>

<template>
  <dl class="mt-3 text-xs leading-5" :class="primary ? 'grid grid-cols-[4rem_minmax(0,1fr)] gap-1.5' : 'space-y-1.5'">
    <template v-for="{ label, items } in groups" :key="label">
      <dt class="pt-0.5 text-slate-500">{{ label }}</dt>
      <dd :aria-label="label" class="flex min-w-0 flex-wrap items-center gap-1.5">
        <span v-for="tag in items" :key="JSON.stringify([tag.namespace, tag.name])"
              class="inline-flex max-w-full items-center gap-1 rounded-md bg-slate-100 px-2 py-0.5">
          <span class="min-w-0 wrap-anywhere" :title="tag.namespace + ':' + tag.name">
            <span v-if="!primary" class="text-slate-500">{{ tag.namespace }}:</span>{{ tagLabel(tag) }}
          </span>
          <template v-if="writable">
            <button :disabled="!canSave || !tag.id" :class="tag.origin === 'manual' ? 'text-amber-800' : 'text-slate-500'"
                    :aria-label="(tag.origin === 'manual' ? '取消手动 ' : '标为手动 ') + tag.namespace + ':' + tag.name"
                    title="点击切换标签来源，手动标签在拉取时保留" @click="save(tag)">
              {{ tag.origin === 'manual' ? '手动' : '自动' }}
            </button>
            <button class="text-slate-600 hover:text-rose-700" :aria-label="'移除 ' + tag.namespace + ':' + tag.name"
                    @click="editTag(tag, true)">×</button>
          </template>
          <span v-else-if="tag.origin === 'manual'" class="shrink-0 text-amber-800">手动</span>
        </span>
        <span v-if="!items.length" class="text-slate-500">{{ primary ? '未设置' : '暂无其他标签' }}</span>
      </dd>
    </template>
  </dl>
</template>

<style scoped>
button {
  padding: 0.15rem 0.2rem;
  font-size: 0.75rem;
  flex-shrink: 0;
}
</style>
