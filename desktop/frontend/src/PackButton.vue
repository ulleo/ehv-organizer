<script setup lang="ts">
import { computed, toRefs } from 'vue'
import { useLibraryViews } from './editor'
import { packManga, type Detail } from './library'

const props = defineProps<{ item: Detail; saving: boolean }>()
const { refresh, canWrite, singlePack } = useLibraryViews()
const { busy, message, failed, warnings } = toRefs(singlePack)
const current = computed(() => singlePack.gid === props.item.gid)
const grouped = computed(() => props.item.target_folder && props.item.target_folder !== '_unknown')
const canPack = computed(() => canWrite.value && !props.saving && grouped.value)

async function pack() {
  if (!canPack.value) return
  singlePack.gid = props.item.gid
  busy.value = true
  failed.value = false
  warnings.value = []
  message.value = ''
  try {
    const result = await packManga(props.item.gid)
    message.value = `已打包 ${result.path}（${result.pages} 页）`
    warnings.value = result.skipped ?? []
  } catch (cause) {
    failed.value = true
    message.value = '打包失败，' + (cause instanceof Error ? cause.message : String(cause))
  }
  // Even a failed repair can invalidate a previously packed record.
  try {
    await refresh()
  } catch {
    warnings.value.push('刷新失败，请重新打开详情核对入库状态。')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <button class="secondary shrink-0" :disabled="!canPack"
          :title="grouped ? '使用已保存的整理信息打包' : '请先将作品分组'" @click="pack">
    {{ current && busy ? '打包中…' : item.packed_path ? '重新打包' : '打包入库' }}
  </button>
  <div v-if="current && message" class="order-last max-h-24 basis-full overflow-auto text-xs leading-5 wrap-anywhere"
       :role="failed ? 'alert' : 'status'">
    <p :class="failed ? 'text-rose-800' : 'text-teal-800'">{{ message }}</p>
    <p v-if="warnings.length" class="text-amber-800">{{ warnings.join('；') }}</p>
  </div>
</template>
