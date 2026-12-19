<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { useLibraryViews } from './editor'
import { prepareRemoval, removeArchive, type Removal } from './library'

const props = defineProps<{ gid: string; saving: boolean }>()
const { canWrite, refresh, singlePack } = useLibraryViews()
const preview = ref<Removal>()
const dialog = ref<HTMLDialogElement>()
const busy = ref(false)

async function reviewOrRemove() {
  if (!canWrite.value || props.saving || busy.value) return
  const request = preview.value
  const previous = singlePack.gid
  busy.value = singlePack.busy = true
  singlePack.gid = ''
  try {
    const result = request ? await removeArchive(props.gid, request.confirmation) : await prepareRemoval(props.gid)
    if (!result.removed) {
      preview.value = result
      busy.value = false
      await nextTick()
      dialog.value?.showModal()
      return
    }
    preview.value = undefined
    singlePack.failed = false
    singlePack.message = result.permanent ? '已永久删除 CBZ，已释放路径。' : '已移入系统废纸篓或回收站，已释放路径。'
  } catch (cause) {
    preview.value = undefined
    singlePack.failed = true
    singlePack.message = cause instanceof Error ? cause.message : String(cause)
  } finally {
    if (preview.value) {
      singlePack.gid = previous
    } else {
      singlePack.warnings = []
      // A post-commit cleanup error may also have released the path.
      if (request) await refresh().catch(() => singlePack.warnings.push('刷新失败，请重新打开详情核对入库状态。'))
      singlePack.gid = props.gid
    }
    singlePack.busy = busy.value = false
  }
}
</script>

<template>
  <div class="mt-1">
    <button class="border border-rose-200 px-2.5 py-1 text-xs text-rose-800 enabled:hover:bg-rose-50"
            :disabled="busy || saving || !canWrite" aria-haspopup="dialog" @click="reviewOrRemove">
      {{ busy && !preview ? '核对中…' : '移除当前 CBZ' }}
    </button>
  </div>
  <dialog v-if="preview" :key="preview.confirmation" ref="dialog" aria-labelledby="removal-title" aria-describedby="removal-description"
          class="m-auto w-xl max-w-[90vw] rounded-xl bg-white p-6 text-sm text-slate-800 shadow-xl backdrop:bg-slate-950/35"
          @cancel.prevent="!busy && (preview = undefined)">
    <h2 id="removal-title" class="text-lg font-semibold">{{ preview.permanent ? '永久删除这份 CBZ？' : '移除当前 CBZ？' }}</h2>
    <div id="removal-description" class="my-4 max-h-[56vh] space-y-3 overflow-y-auto leading-6 wrap-anywhere">
      <dl class="grid select-text grid-cols-[4rem_1fr] gap-x-3 gap-y-1">
        <dt class="text-slate-500">作品</dt><dd>{{ preview.title }} · {{ preview.gid }}</dd>
        <dt class="text-slate-500">所属书库</dt><dd>{{ preview.root }}</dd>
        <dt class="text-slate-500">实际文件</dt><dd>{{ preview.path }}</dd>
      </dl>
      <p>只移除这一份 CBZ，成功后释放路径并保留整理资料。有原件时，日后仍可重新打包。</p>
      <div v-if="preview.warning" class="rounded-lg bg-amber-50 p-3 text-amber-950">
        <strong>可能是唯一存本</strong>
        <p>{{ preview.warning }}移除后可能无法原样重建。</p>
        <p class="mt-1">后续来源扫描若确认原件和登记包都不存在，可能清理作品记录、备注、标签和系列关联。只扫描目标书库仍会保留记录。</p>
      </div>
      <p v-if="preview.permanent" class="font-medium text-rose-800">目标盘不支持回收，文件尚未删除。永久删除无法撤销。</p>
      <p v-else>将优先移入系统废纸篓或回收站。若目标盘不支持回收，会另行询问。</p>
    </div>
    <div class="flex justify-end gap-3">
      <button autofocus class="secondary" :disabled="busy" @click="preview = undefined">取消</button>
      <button class="bg-rose-700 text-white enabled:hover:bg-rose-800" :class="{ 'order-first': preview.permanent }"
              :disabled="busy || saving || !canWrite" @click="reviewOrRemove">
        {{ busy ? '处理中…' : preview.permanent ? '永久删除' : '确认移除' }}
      </button>
    </div>
  </dialog>
</template>
