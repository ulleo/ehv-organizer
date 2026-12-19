<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { TreeNode } from './library'
import DirectorySeries from './DirectorySeries.vue'
import SeriesDetection from './SeriesDetection.vue'
import FetchTagsButton from './FetchTagsButton.vue'
import { startBatchPack, startOrganize } from './taskApi'
import { useTasks } from './tasks'
import { useLibraryViews } from './editor'
import { states } from './status'
import { directorySize } from './tree'

const tasks = useTasks()
const { writable } = useLibraryViews()
const props = defineProps<{ node: TreeNode }>()
const grouped = computed(() => props.node.name !== '待整理' && props.node.name !== '_unknown')
const selected = ref<string[]>([])

const summary = computed(() => {
  const counts = { pending: 0, organized: 0, packed: 0, error: 0 }
  const titles = new Map<string, string>()
  directorySize(props.node, (gid, book, parent) => {
    if (book.status) counts[book.status]++
    titles.set(gid, parent === props.node ? book.name : parent.name + ' · ' + book.name)
  })
  return { counts, titles }
})
const works = computed(() => summary.value.titles)
function organize() {
  const gids = selected.value.length ? [...selected.value] : [...works.value.keys()]
  tasks?.start(() => startOrganize(gids))
}

watch(works, current => { selected.value = selected.value.filter(gid => current.has(gid)) })
</script>

<template>
  <section aria-label="目录统计" class="@container mt-3 flex flex-wrap items-center gap-2 text-sm text-slate-600">
    <p class="shrink-0 tabular-nums">共 {{ works.size }} 本</p>
    <dl class="grid grow basis-52 grid-cols-4 gap-1.5 text-center">
      <div v-for="(state, key) in states" :key="key"
           class="flex flex-col items-center justify-center rounded-lg py-1.5 @md:flex-row @md:gap-1.5" :class="state.color">
        <dt class="text-xs">{{ state.label }}</dt>
        <dd class="font-semibold tabular-nums">{{ summary.counts[key] }}</dd>
      </div>
    </dl>
  </section>
  <div v-if="writable" class="mt-4 text-sm">
    <section v-if="tasks" aria-labelledby="directory-actions" aria-describedby="directory-scope"
             class="rounded-lg border border-slate-200 bg-slate-50 p-3">
      <h3 id="directory-actions" class="font-semibold">整个目录</h3>
      <p id="directory-scope" class="mt-1 text-xs leading-5 text-slate-600">
        {{ grouped && works.size ? '刷新与打包' : '刷新标签' }}不受目录树筛选和下方勾选影响。
      </p>
      <div class="mt-2 flex flex-wrap gap-2">
        <FetchTagsButton :gids="[...works.keys()]" :disabled="!works.size">刷新目录标签</FetchTagsButton>
        <button v-if="works.size && grouped" class="secondary" :disabled="tasks.running.value"
                title="按已保存的信息打包目录内全部漫画" @click="tasks.start(() => startBatchPack([...works.keys()]))">
          打包整个目录
        </button>
      </div>
    </section>
    <div class="mt-3 flex flex-wrap items-center gap-2">
      <h3 class="mr-auto font-semibold">目录内漫画</h3>
      <span aria-live="polite" class="tabular-nums" :class="selected.length ? 'text-teal-700' : 'text-slate-600'">
        已选 {{ selected.length }} 本
      </span>
      <button v-if="works.size" class="text-teal-800" @click="selected = selected.length ? [] : [...works.keys()]">
        {{ selected.length ? '清除选择' : '全选' }}
      </button>
    </div>
    <div class="my-2 flex flex-wrap items-center gap-2">
      <button v-if="tasks" :class="selected.length ? 'primary' : 'secondary'" :disabled="!works.size || tasks.running.value" @click="organize">
        {{ selected.length ? '整理所选' : '整理目录' }}
      </button>
      <SeriesDetection v-if="grouped" :gids="selected.length ? selected : [...works.keys()]" :selected="!!selected.length" @done="selected = []" />
      <DirectorySeries v-if="grouped" :folder="node.name" :gids="selected" @done="selected = []" />
    </div>
    <label v-for="[gid, title] in works" :key="gid"
           class="flex cursor-pointer items-center gap-2.5 border-t border-slate-100 px-2 py-2.5 wrap-anywhere hover:bg-slate-50 has-checked:bg-teal-50">
      <input v-model="selected" type="checkbox" :value="gid" :aria-label="'选择' + title" class="size-4 shrink-0 accent-teal-700">
      {{ title }}
    </label>
  </div>
</template>
