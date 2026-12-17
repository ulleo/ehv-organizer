<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { TreeNode } from './library'
import DirectorySeries from './DirectorySeries.vue'
import SeriesDetection from './SeriesDetection.vue'
import FetchTagsButton from './FetchTagsButton.vue'
import { startBatchPack, startOrganize } from './taskApi'
import { useTasks } from './tasks'

const tasks = useTasks()
const props = defineProps<{ node: TreeNode }>()
const grouped = computed(() => props.node.status !== 'pending' && props.node.name !== '_unknown')
const selected = ref<string[]>([])

// Series can share a manga. Present each GID once, in tree order.
const works = computed(() => {
  const result = new Map<string, string>()
  for (const entry of props.node.children ?? []) {
    if (entry.gid) result.set(entry.gid, entry.name)
    for (const child of entry.children ?? []) {
      if (child.gid && !result.has(child.gid)) result.set(child.gid, entry.name + ' · ' + child.name)
    }
  }
  return result
})
function organize() {
  const gids = selected.value.length ? [...selected.value] : [...works.value.keys()]
  tasks?.start(() => startOrganize(gids))
}

watch(works, current => { selected.value = selected.value.filter(gid => current.has(gid)) })
</script>

<template>
  <div class="mt-4 border-t border-slate-100 pt-4 text-sm">
    <div class="mb-3 flex flex-wrap gap-2">
      <FetchTagsButton :gids="[...works.keys()]" :disabled="!works.size">刷新目录标签</FetchTagsButton>
      <button v-if="tasks && works.size && grouped"
              class="secondary" :disabled="tasks.running.value"
              title="按已保存的信息打包目录内全部漫画" @click="tasks.start(() => startBatchPack([...works.keys()]))">
        打包整个目录
      </button>
    </div>
    <div class="flex flex-wrap items-center gap-2">
      <span class="mr-auto text-slate-600">已选 {{ selected.length }} 本</span>
      <button v-if="tasks" class="secondary" :disabled="!works.size || tasks.running.value" @click="organize">
        {{ selected.length ? '整理所选' : '整理目录' }}
      </button>
      <SeriesDetection v-if="grouped" :gids="selected.length ? selected : [...works.keys()]" :selected="!!selected.length" @done="selected = []" />
      <button v-if="works.size" class="text-teal-800" @click="selected = selected.length ? [] : [...works.keys()]">
        {{ selected.length ? '清除选择' : '全选' }}
      </button>
    </div>
    <DirectorySeries v-if="grouped" :folder="node.name" :gids="selected" @done="selected = []" />
    <label v-for="[gid, title] in works" :key="gid" class="flex cursor-pointer items-center gap-2 border-t border-slate-100 py-3 wrap-anywhere">
      <input v-model="selected" type="checkbox" :value="gid" :aria-label="'选择' + title" class="accent-teal-700">
      {{ title }}
    </label>
  </div>
</template>
