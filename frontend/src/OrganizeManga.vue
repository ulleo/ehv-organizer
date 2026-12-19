<script setup lang="ts">
import { computed, ref } from 'vue'
import { tagLabel, useLibraryViews } from './editor'
import { loadTree, organize, moveToFolder, moveToTag, type Detail, type Tag } from './library'

const props = defineProps<{ item: Detail; saving: boolean }>()
const { refresh, canWrite } = useLibraryViews()
const busy = ref(false)
const error = ref('')
const message = ref('')

const mode = ref<'tag' | 'folder'>()
const folders = ref<string[]>([])
const target = ref('')
const names: Record<string, string> = { artist: '作者', group: '社团', cosplayer: '角色扮演者' }
const authors = computed(() => props.item.tags.filter(t => Object.hasOwn(names, t.namespace)))

function choose(next?: 'tag') {
  error.value = message.value = ''
  mode.value = next
}

async function chooseFolder() {
  choose()
  busy.value = true
  target.value = ''
  try {
    folders.value = (await loadTree()).map(node => node.name)
      .filter(name => name !== '待整理' && name !== props.item.target_folder)
    if (folders.value.length) mode.value = 'folder'
    else message.value = '暂无其他目录。'
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法读取目录。'
  } finally {
    busy.value = false
  }
}

async function submit(tag?: Tag) {
  if (!canWrite.value || busy.value || props.saving) return
  const moving = !!mode.value
  busy.value = true
  error.value = message.value = ''
  try {
    if (tag) await moveToTag(props.item.gid, tag)
    else if (mode.value === 'folder') await moveToFolder(props.item.gid, target.value)
    else await organize(props.item.gid)
    mode.value = undefined
    await refresh()
    message.value = moving ? '已移动' : '整理完成'
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '整理失败，请重试。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <fieldset class="mt-3 min-w-0 rounded-lg border border-slate-200 bg-slate-50 p-2.5" aria-label="目标分组" :disabled="busy || saving || !canWrite">
    <div class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
      <p>
        <span class="text-xs text-slate-600">目标分组 · </span>
        <span v-if="item.target_folder && item.target_folder !== '_unknown'" class="font-medium">{{ item.target_folder }}</span>
        <span v-else class="text-amber-800">未分组，无法入库</span>
      </p>
      <span v-if="authors.length > 1 && !mode" class="text-xs text-slate-600" title="可用「按标签移动」选择">多个候选分组</span>
    </div>
    <div v-if="!mode" class="actions mt-2 flex flex-wrap items-center gap-1.5">
      <button class="secondary" title="按已保存的标题和标签整理" @click="submit()">自动整理</button>
      <button v-if="authors.length" class="secondary" @click="choose('tag')">按标签移动</button>
      <button class="secondary" @click="chooseFolder">按目录移动</button>
    </div>
    <div v-else class="mt-2 flex flex-wrap gap-1.5">
      <template v-if="mode === 'folder'">
        <select v-model="target" aria-label="目标目录" class="min-w-0 flex-1 rounded-lg border border-slate-300 bg-white px-2">
          <option value="" disabled>选择目标目录</option>
          <option v-for="name in folders" :key="name" :value="name">{{ name === '_unknown' ? '未分组' : name }}</option>
        </select>
        <button class="primary" :disabled="!target" @click="submit()">确认移动</button>
      </template>
      <button v-for="tag in authors" v-else :key="tag.id" class="secondary max-w-full text-left wrap-anywhere" @click="submit(tag)">
        {{ names[tag.namespace] }} · {{ tagLabel(tag) }}
      </button>
      <button class="text-slate-600" @click="choose()">取消</button>
    </div>
    <p v-if="message" role="status" class="mt-1 text-xs text-teal-800">{{ message }}</p>
    <p v-if="error" role="alert" class="mt-1 text-xs text-rose-800">{{ error }}</p>
  </fieldset>
</template>

<style scoped>
button {
  padding-inline: 0.625rem;
  font-size: 0.8125rem;
}
@container (width < 420px) {
  button { padding-inline: 0.375rem; }
  .actions button { flex: auto; white-space: nowrap; }
}
</style>
