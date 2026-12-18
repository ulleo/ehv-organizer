<script setup lang="ts">
import { ref, watch } from 'vue'
import { useLibraryViews } from './editor'
import type { TreeNode } from './library'
import { getSeries, updateSeries, removeMember, deleteSeries, type Series } from './series'

const props = defineProps<{ node: TreeNode; id: number }>()
const emit = defineEmits<{ select: [gid: string] }>()
const { refresh, canWrite, discardChapterDrafts } = useLibraryViews()
const series = ref<Series>()
const mode = ref<'rename' | 'delete' | 'remove'>()
const member = ref<Series['members'][number]>()
const name = ref('')
const busy = ref(false)
const error = ref('')
let request = 0

async function load() {
  const current = ++request
  error.value = ''
  try {
    const result = await getSeries(props.id)
    if (current === request) series.value = result
  } catch (cause) {
    if (current === request) error.value = cause instanceof Error ? cause.message : '无法读取系列。'
  }
}
watch(() => props.node, load, { immediate: true })

async function confirm() {
  if (!canWrite.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    if (mode.value === 'rename') await updateSeries(props.id, name.value)
    if (mode.value === 'remove' && member.value) {
      await removeMember(props.id, member.value.gid)
      discardChapterDrafts(props.id, member.value.gid)
    }
    if (mode.value === 'delete') {
      await deleteSeries(props.id)
      discardChapterDrafts(props.id)
    }
    mode.value = undefined
    await refresh()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '修改系列失败，请重试。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <fieldset v-if="series" :disabled="busy" class="mt-3 min-w-0 text-sm">
    <p class="text-slate-600">#{{ id }} · {{ series.cross_folder ? '跨目录' : series.target_folder || '未分组' }} · {{ series.members.length }} 本</p>
    <p v-if="series.description" class="mt-2 whitespace-pre-wrap wrap-anywhere">{{ series.description }}</p>
    <div class="my-4 flex flex-wrap items-center gap-2">
      <template v-if="!mode">
        <button class="secondary" :disabled="!canWrite" @click="name = series.name; mode = 'rename'">改名</button>
        <button class="text-rose-800 hover:bg-rose-50" :disabled="!canWrite" @click="mode = 'delete'">删除系列</button>
      </template>
      <template v-else>
        <input v-if="mode === 'rename'" v-model.trim="name" aria-label="系列名称"
               class="w-full rounded-lg border border-slate-300 px-3 py-2" @keyup.esc="mode = undefined">
        <p v-if="mode === 'rename'" class="text-xs text-amber-800">改名后，系列中已入库的作品需要重新打包。</p>
        <p v-else class="w-full wrap-anywhere">
          {{ mode === 'remove' ? '将《' + member?.title + '》移出系列？' : '删除整个系列？漫画和旧包会保留。' }}
        </p>
        <button class="secondary" @click="mode = undefined; error = ''">取消</button>
        <button class="primary" :disabled="!canWrite || (mode === 'rename' && !name)" @click="confirm">
          {{ mode === 'rename' ? '保存名称' : mode === 'delete' ? '确认删除' : '确认移出' }}
        </button>
      </template>
    </div>
    <p v-if="!series.members.length" class="text-slate-500">暂无成员</p>
    <ul>
      <li v-for="item in series.members" :key="item.gid" class="flex items-center gap-3 border-t border-slate-100 py-2">
        <span class="shrink-0 text-xs" :class="item.is_special ? 'text-violet-800' : 'text-slate-600'">
          {{ item.is_special ? (item.sp || '特典') : item.chapter ? 'Ch.' + item.chapter : '未编号' }}
        </span>
        <span class="flex-1 wrap-anywhere">{{ item.title }}</span>
        <button class="shrink-0 text-teal-800" :disabled="!!mode" :aria-label="'查看 ' + item.title"
                @click="emit('select', item.gid)">查看</button>
        <button class="shrink-0 text-rose-800" :disabled="!canWrite || !!mode" @click="member = item; mode = 'remove'">移出</button>
      </li>
    </ul>
  </fieldset>
  <p v-if="error" role="alert" class="text-sm text-rose-800">
    {{ error }} <button v-if="!series" class="secondary" @click="load">重试</button>
  </p>
</template>
