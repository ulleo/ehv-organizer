<script setup lang="ts">
import { ref } from 'vue'
import { useLibraryViews } from './editor'
import { createSeries, addMembers, listSeries, type SeriesSummary } from './series'

const props = defineProps<{ folder: string; gids: string[] }>()
const emit = defineEmits<{ done: [] }>()
const { refresh, canWrite } = useLibraryViews()
const mode = ref<'create' | 'join'>()
const options = ref<SeriesSummary[]>([])
const target = ref<number>()
const name = ref('')
const description = ref('')
const error = ref('')
const busy = ref(false)

function reset() {
  mode.value = undefined
  target.value = undefined
  name.value = description.value = error.value = ''
}

async function choose() {
  busy.value = true
  error.value = ''
  try {
    options.value = await listSeries()
    if (options.value.length) mode.value = 'join'
    else error.value = '暂无可加入的系列，请先新建系列。'
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法读取系列，请重试。'
  } finally {
    busy.value = false
  }
}

async function submit() {
  if (!canWrite.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    if (mode.value === 'join' && target.value) await addMembers(target.value, props.gids)
    else await createSeries({ name: name.value, description: description.value, target_folder: props.folder, gids: props.gids })
    reset()
    emit('done')
    await refresh()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '更新系列失败，请重试。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <fieldset :disabled="busy || !canWrite" class="flex min-w-0 flex-wrap items-center gap-2" :class="{ 'w-full': mode }">
    <template v-if="!mode">
      <button class="secondary" @click="reset(); mode = 'create'">新建系列</button>
      <button class="secondary" :disabled="!gids.length" @click="choose">加入系列</button>
    </template>
    <template v-else-if="mode === 'join'">
      <select v-model="target" aria-label="选择系列" class="w-full rounded-lg border border-slate-300 px-3 py-2">
        <option :value="undefined" disabled>选择要加入的系列</option>
        <option v-for="item in options" :key="item.id" :value="item.id">
          {{ item.name }} · {{ item.cross_folder ? '跨目录' : (item.target_folder || '未分组') }} · #{{ item.id }}
        </option>
      </select>
      <button class="secondary" @click="reset">取消</button>
      <button class="primary" :disabled="!target || !gids.length" @click="submit">确认加入</button>
    </template>
    <template v-else>
      <input v-model.trim="name" aria-label="系列名称" placeholder="系列名称" class="w-full rounded-lg border border-slate-300 px-3 py-2">
      <input v-model="description" aria-label="系列描述" placeholder="描述（可选）" class="w-full rounded-lg border border-slate-300 px-3 py-2">
      <p class="mr-auto text-xs text-slate-600">{{ gids.length ? '将加入所选漫画' : '将创建空系列' }}</p>
      <button class="secondary" @click="reset">取消</button>
      <button class="primary" :disabled="!name" @click="submit">确认创建</button>
    </template>
    <p v-if="error" role="alert" class="w-full text-rose-800">{{ error }}</p>
  </fieldset>
</template>
