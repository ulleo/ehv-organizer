<script setup lang="ts">
import { ref, watch } from 'vue'
import type { Detail } from './library'
import { useLibraryViews } from './editor'
import { removeMember, setChapter } from './series'

const props = defineProps<{ gid: string; series: Detail['series'][number]; special: boolean }>()
const { refresh } = useLibraryViews()
const chapter = ref(props.series.chapter)
const error = ref('')
const leaving = ref(false)
const busy = ref(false)

watch(() => props.series.chapter, (value, old) => {
  if (chapter.value === old) chapter.value = value
})

async function submit() {
  busy.value = true
  error.value = ''
  try {
    if (leaving.value) await removeMember(props.series.id, props.gid)
    else await setChapter(props.series.id, props.gid, chapter.value)
    await refresh()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '修改系列失败，请重试。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <fieldset class="mb-2 min-w-0" :disabled="busy">
    <legend class="mb-1">{{ series.name }}</legend>
    <div class="flex flex-wrap items-center gap-1 text-xs">
      <template v-if="!leaving">
        <input v-model="chapter" :aria-label="series.name + (special ? '特典编号' : '章节')"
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
    <p v-if="error" role="alert" class="text-rose-800">{{ error }}</p>
  </fieldset>
</template>
