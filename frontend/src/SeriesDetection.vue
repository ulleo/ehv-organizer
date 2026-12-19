<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { useLibraryViews } from './editor'
import { detectSeries, applyDetectedSeries, type SeriesPreview } from './series'

const props = defineProps<{ gids: string[]; selected: boolean }>()
const emit = defineEmits<{ done: [] }>()
const { refresh, canWrite } = useLibraryViews()
const feedback = ref('')
const choices = ref<{ target: number | ''; name: string }[]>([])
let scope: string[]
const dialog = ref<HTMLDialogElement>()
const preview = ref<SeriesPreview>()
const error = ref('')
const busy = ref(false)

async function detect() {
  busy.value = true
  error.value = feedback.value = ''
  scope = [...props.gids]
  try {
    const data = await detectSeries(scope)
    choices.value = data.groups.map(group => ({
      target: group.candidates.length > 1 ? '' : group.candidates[0]?.id ?? 0,
      name: group.name,
    }))
    preview.value = data
    await nextTick()
    dialog.value?.showModal()
  } catch (cause) {
    preview.value = undefined
    error.value = cause instanceof Error ? cause.message : '无法识别系列，请重试。'
  } finally {
    busy.value = false
  }
}

function cancel() {
  if (busy.value) return
  preview.value = undefined
  error.value = ''
}

async function apply() {
  if (!canWrite.value || busy.value || !preview.value) return
  busy.value = true
  error.value = ''
  try {
    const decisions = preview.value.groups.map((group, i) => {
      const { target, name } = choices.value[i]
      if (target === '') throw new Error('请选择要加入的系列，或改名新建。')
      if (target) return { existing_id: target }
      const clean = name.trim()
      if (!clean || [...clean].length > 256) throw new Error('系列名称须为 1–256 个字符。')
      if (group.candidates.length > 1 && clean === group.name) throw new Error('请选择具体系列或改名新建。')
      return { new_name: clean }
    })
    const { created, linked } = await applyDetectedSeries(scope, preview.value.token, decisions)
    preview.value = undefined
    feedback.value = `已创建 ${created} 个系列，关联 ${linked} 本漫画。`
    emit('done')
    await refresh()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '应用系列失败，请重试。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <button class="secondary" :disabled="!canWrite || busy || !gids.length" @click="detect">
    识别系列 · {{ selected ? '所选' : '本目录' }}
  </button>
  <p v-if="feedback" role="status" class="w-full text-teal-800">{{ feedback }}</p>
  <p v-if="error && !preview" role="alert" class="w-full text-rose-800">{{ error }}</p>
  <dialog v-if="preview" ref="dialog" aria-label="系列识别预览" @cancel.prevent="cancel"
    class="m-auto w-xl max-w-[90vw] rounded-xl bg-white p-5 text-slate-800 shadow-xl backdrop:bg-slate-900/40">
    <h3 class="text-base font-semibold">系列识别预览</h3>
    <div class="my-4 max-h-[56vh] space-y-3 overflow-y-auto wrap-anywhere">
      <p v-if="!preview.groups.length">未识别到系列</p>
      <div v-for="(group, i) in preview.groups" :key="i" class="space-y-2 rounded-lg border border-slate-200 p-3">
        <p class="font-medium">{{ group.name }} · {{ group.target_folder || '未分组' }} · {{ group.members.length }} 本</p>
        <select v-if="group.candidates.length" v-model="choices[i].target" :disabled="busy"
          :aria-label="group.name + '的候选系列'" class="w-full rounded-lg border border-slate-300 p-2">
          <option value="" disabled>请选择同目录的系列</option>
          <option v-for="item in group.candidates" :key="item.id" :value="item.id">
            加入 #{{ item.id }} · {{ item.name }}
          </option>
          <option :value="0">改名新建</option>
        </select>
        <label v-if="choices[i].target === 0" class="block text-slate-600">
          新系列名称
          <input v-model="choices[i].name" :disabled="busy" aria-label="新系列名称"
            class="mt-1 w-full rounded-lg border border-slate-300 p-2 text-slate-800">
        </label>
        <p v-for="book in group.members" :key="book.gid" class="text-slate-600">
          <span v-if="book.chapter" class="mr-2 text-teal-800">Ch.{{ book.chapter }}</span>{{ book.title }}
        </p>
      </div>
      <details v-if="preview.singles.length">
        <summary class="cursor-pointer">独立作品 · {{ preview.singles.length }} 本</summary>
        <p v-for="book in preview.singles" :key="book.gid" class="pl-4 text-slate-600">{{ book.title }}</p>
      </details>
      <details v-if="preview.skipped.length">
        <summary class="cursor-pointer">已在系列中，跳过 {{ preview.skipped.length }} 本</summary>
        <p v-for="book in preview.skipped" :key="book.gid" class="pl-4 text-slate-600">{{ book.title }}</p>
      </details>
    </div>
    <p v-if="error" role="alert" class="mb-3 text-rose-800">{{ error }}</p>
    <div class="flex justify-end gap-2">
      <button class="secondary" :disabled="busy" @click="cancel">取消</button>
      <button v-if="preview.groups.length" class="primary" :disabled="!canWrite || busy" @click="apply">确认应用</button>
    </div>
  </dialog>
</template>
