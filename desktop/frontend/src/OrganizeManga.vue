<script setup lang="ts">
import { computed, ref } from 'vue'
import { useLibraryViews } from './editor'
import { loadTree, organize, moveToFolder, moveToTag, type Detail, type Tag } from './library'
import { useTasks } from './tasks'

const props = defineProps<{ item: Detail; saving: boolean }>()
const { refresh } = useLibraryViews()
const tasks = useTasks()
const busy = ref(false)
const error = ref('')
const message = ref('')

const mode = ref<'tag' | 'folder'>()
const folders = ref<string[]>([])
const target = ref('')
const names: Record<string, string> = { artist: '作者', group: '社团', cosplayer: '角色扮演者' }
const authors = computed(() => props.item.tags.filter(t => Object.hasOwn(names, t.namespace)))

function label(tag: Tag) {
  return tag.display_name && tag.display_name !== tag.name ? `${tag.display_name} (${tag.name})` : tag.name
}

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
  <fieldset class="mt-4 min-w-0 rounded-lg bg-slate-50 p-3" :disabled="busy || saving || tasks?.running.value">
    <p v-if="item.target_folder && item.target_folder !== '_unknown'">目标分组 · {{ item.target_folder }}</p>
    <p v-else class="text-amber-800">未分组，无法入库</p>
    <div v-if="!mode" class="mt-2 flex flex-wrap items-center gap-2">
      <button class="secondary" title="按已保存的标题和标签整理" @click="submit()">自动整理</button>
      <button v-if="authors.length" class="secondary" @click="choose('tag')">按标签移动</button>
      <button class="secondary" @click="chooseFolder">按目录移动</button>
    </div>
    <div v-else class="mt-2 flex flex-wrap gap-2">
      <template v-if="mode === 'folder'">
        <select v-model="target" aria-label="目标目录" class="min-w-0 flex-1 rounded-lg border border-slate-300 bg-white px-2">
          <option value="" disabled>选择目标目录</option>
          <option v-for="name in folders" :key="name" :value="name">{{ name === '_unknown' ? '未分组' : name }}</option>
        </select>
        <button class="primary" :disabled="!target" @click="submit()">确认移动</button>
      </template>
      <button v-for="tag in authors" v-else :key="tag.id" class="secondary" @click="submit(tag)">
        {{ names[tag.namespace] }} · {{ label(tag) }}
      </button>
      <button class="text-slate-600" @click="choose()">取消</button>
    </div>
    <p v-if="message" role="status" class="mt-1 text-xs text-teal-800">{{ message }}</p>
    <p v-if="error" role="alert" class="mt-1 text-xs text-rose-800">{{ error }}</p>
  </fieldset>
</template>
