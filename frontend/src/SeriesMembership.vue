<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Detail } from './library'
import { useLibraryViews, type Editor } from './editor'
import { removeMember, setChapter } from './series'

const props = defineProps<{ gid: string; series: Detail['series'][number]; special: boolean; session: Editor }>()
const { refresh, canWrite } = useLibraryViews()
const { chapterDrafts } = props.session
const chapter = computed({
  get: () => chapterDrafts.get(props.series.id) ?? props.series.chapter,
  set(value: string) {
    if (value === props.series.chapter) chapterDrafts.delete(props.series.id)
    else chapterDrafts.set(props.series.id, value)
  },
})
const error = ref('')
const leaving = ref(false)
const busy = ref(false)

function onEnter(event: KeyboardEvent) {
  if (event.isComposing || event.keyCode === 229 || event.repeat) return
  event.preventDefault()
  submit()
}

async function submit() {
  const { id } = props.series
  const submitted = chapter.value
  if (!canWrite.value || busy.value || (!leaving.value && submitted === props.series.chapter)) return
  busy.value = true
  error.value = ''
  try {
    if (leaving.value) await removeMember(id, props.gid)
    else await setChapter(id, props.gid, submitted)
    await refresh()
    if (leaving.value || chapterDrafts.get(id) === submitted) chapterDrafts.delete(id)
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '修改系列失败，请重试。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <fieldset class="mb-2 min-w-0" :disabled="busy || !canWrite">
    <legend class="mb-1">{{ series.name }}</legend>
    <div class="flex flex-wrap items-center gap-1 text-xs">
      <template v-if="!leaving">
        <span v-if="special" class="font-medium text-violet-800">SP</span>
        <input v-model="chapter" @keydown.enter="onEnter" :aria-label="series.name + (special ? '特典编号' : '章节')"
               :placeholder="special ? '特典编号' : '如 1、2-3'" class="w-24 flex-1 rounded-lg border border-slate-300 px-2 py-1.5">
        <button class="secondary px-2! text-xs!" :disabled="chapter === series.chapter" @click="submit">
          {{ special ? '更新编号' : '更新章节' }}
        </button>
        <button class="px-2! text-xs! text-rose-800" @click="leaving = true">退出系列</button>
      </template>
      <template v-else>
        <button class="secondary" @click="leaving = false; error = ''">取消</button>
        <button class="text-rose-800" @click="submit">确认退出</button>
      </template>
    </div>
    <p v-if="special && !leaving" class="mt-1 text-xs text-slate-600">特典归入 Kavita 的 Specials，编号 1 对应 SP01。</p>
    <p v-if="!leaving && chapter !== series.chapter" class="mt-1 text-xs text-amber-800">
      {{ special ? '特典编号' : '章节' }}需单独更新，可按 Enter 提交。
    </p>
    <p v-if="error" role="alert" class="text-rose-800">{{ error }}</p>
  </fieldset>
</template>
