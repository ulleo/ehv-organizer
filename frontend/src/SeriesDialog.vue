<script lang="ts">
export type SeriesAction = 'rename' | 'delete' | { gid: string; title: string; label: string }
</script>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useLibraryViews } from './editor'
import { updateSeries, type Series } from './series'

const props = defineProps<{ series: Series; action: SeriesAction }>()
const emit = defineEmits<{ close: [] }>()
const { canWrite, refresh, removeMember, deleteSeries } = useLibraryViews()
const dialog = ref<HTMLDialogElement>()
const name = ref(props.series.name)
const busy = ref(false)
const error = ref('')
onMounted(() => dialog.value?.showModal())
onBeforeUnmount(() => dialog.value?.close())

function renameOnEnter(event: KeyboardEvent) {
  if (event.isComposing || event.keyCode === 229 || event.repeat || !name.value) return
  event.preventDefault()
  confirm()
}

async function confirm() {
  if (!canWrite.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const { id } = props.series
    if (props.action === 'rename') {
      await updateSeries(id, name.value)
      await refresh()
    } else if (props.action === 'delete') {
      await deleteSeries(id)
    } else {
      await removeMember(id, props.action.gid)
    }
    emit('close')
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '修改系列失败，请重试。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <dialog ref="dialog" aria-labelledby="series-action-title" aria-describedby="series-action-description"
          class="m-auto w-md max-w-[90vw] rounded-xl bg-white p-6 text-sm text-slate-800 shadow-xl backdrop:bg-slate-950/35"
          @cancel.prevent="!busy && emit('close')">
    <h2 id="series-action-title" class="text-lg font-semibold">
      {{ action === 'rename' ? '修改系列名称' : action === 'delete' ? '删除系列？' : '移出系列？' }}
    </h2>
    <div id="series-action-description" class="my-4 max-h-[56vh] space-y-3 overflow-auto leading-6 wrap-anywhere">
      <template v-if="action === 'rename'">
        <input v-model.trim="name" autofocus aria-label="系列名称" class="w-full rounded-lg border border-slate-300 px-3 py-2"
               :disabled="busy" @keydown.enter="renameOnEnter">
        <p class="text-slate-600">改名后，系列中已入库的作品需要重新打包。</p>
      </template>
      <template v-else>
        <p v-if="action === 'delete'">将删除《{{ series.name }}》及其与 {{ series.members.length }} 本漫画的关联。</p>
        <p v-else>将《{{ action.title }}》（{{ action.label }} · {{ action.gid }}）从《{{ series.name }}》移出。</p>
        <p class="text-slate-600">漫画和现有 CBZ 会保留，受影响的已入库作品需要重新打包。</p>
      </template>
      <p v-if="error" role="alert" class="text-rose-800">{{ error }}</p>
    </div>
    <div class="flex justify-end gap-3">
      <button class="secondary" :autofocus="action !== 'rename'" :disabled="busy" @click="emit('close')">取消</button>
      <button :class="action === 'rename' ? 'primary' : 'bg-rose-700 text-white enabled:hover:bg-rose-800'"
              :disabled="busy || !canWrite || (action === 'rename' && !name)" @click="confirm">
        {{ action === 'rename' ? '保存名称' : action === 'delete' ? '确认删除' : '确认移出' }}
      </button>
    </div>
  </dialog>
</template>
