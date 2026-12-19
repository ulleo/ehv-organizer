<script setup lang="ts">
import { computed } from 'vue'
import { tagHeadings, tagLabel, type Editor } from './editor'
import type { Tag } from './library'
import TagEditor from './TagEditor.vue'

const props = defineProps<{ session: Editor; primary?: boolean }>()
defineEmits<{ searchTag: [tag: Tag] }>()
const { editing, tags, canSave, save, editTag } = props.session
const groups = computed(() => {
  const all = props.primary
    ? Object.entries(tagHeadings).map(([ns, label]) => ({ ns, label, items: tags.value.filter(t => t.namespace === ns) }))
    : [{ ns: '', label: '其他标签', items: tags.value.filter(t => !Object.hasOwn(tagHeadings, t.namespace)) }]
  return all.filter(group => editing.value || group.items.length)
})
</script>

<template>
  <dl v-if="groups.length" class="mt-3 text-xs leading-5" :class="primary ? 'grid grid-cols-[4rem_minmax(0,1fr)] gap-x-2 gap-y-1.5' : 'space-y-1.5'">
    <template v-for="{ ns, label, items } in groups" :key="label">
      <dt class="pt-0.5 text-slate-500">{{ label }}</dt>
      <dd :aria-label="label" class="flex min-w-0 flex-wrap items-center gap-1.5">
        <template v-for="tag in items" :key="JSON.stringify([tag.namespace, tag.name])">
          <span v-if="editing" class="editing-tag inline-flex max-w-full items-center gap-1 rounded-md bg-slate-100 px-2 py-0.5">
            <span class="tag-text min-w-0 wrap-anywhere" :title="tag.namespace + ':' + tag.name">
              <span v-if="!primary" class="text-slate-500">{{ tag.namespace }}:</span>{{ tagLabel(tag) }}
            </span>
            <button :disabled="!canSave || !tag.id" :class="tag.origin === 'manual' ? 'text-amber-800' : 'text-slate-500'"
                    :aria-label="(tag.origin === 'manual' ? '取消手动 ' : '标为手动 ') + tag.namespace + ':' + tag.name"
                    title="切换来源立即生效，手动标签在拉取时保留" @click="save(tag)">
              {{ tag.origin === 'manual' ? '手动' : '自动' }}
            </button>
            <button class="text-slate-600 hover:text-rose-700" :aria-label="'移除 ' + tag.namespace + ':' + tag.name"
                    @click="editTag(tag, true)">×</button>
          </span>
          <button v-else class="lookup max-w-full gap-1 rounded-md bg-teal-50 text-left text-teal-800 hover:bg-teal-100 hover:underline"
                  :aria-label="'查找 ' + tag.namespace + ':' + tag.name" :title="'查找所有带有「' + tagLabel(tag) + '」的漫画'"
                  @click="$emit('searchTag', tag)">
            <span class="tag-text min-w-0 wrap-anywhere">
              <span v-if="!primary" class="text-slate-500">{{ tag.namespace }}:</span>{{ tagLabel(tag) }}
            </span>
            <span v-if="tag.origin === 'manual'" class="shrink-0 text-amber-800">手动</span>
          </button>
        </template>
        <span v-if="!items.length" class="text-slate-500">{{ primary ? '未设置' : '暂无其他标签' }}</span>
        <TagEditor v-if="editing && ns" :session="session" :fixed-namespace="ns" />
      </dd>
    </template>
  </dl>
</template>

<style scoped>
.lookup {
  padding: 0.125rem 0.5rem;
  font-size: inherit;
  line-height: inherit;
}
.editing-tag button {
  padding: 0.15rem 0.2rem;
  font-size: 0.75rem;
  flex-shrink: 0;
}
</style>
