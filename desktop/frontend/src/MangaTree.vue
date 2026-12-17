<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { loadTree, type TreeNode } from './library'
import SeriesPanel from './SeriesPanel.vue'
import DirectoryPanel from './DirectoryPanel.vue'
import MangaDetail from './MangaDetail.vue'
import TreeBranch from './TreeBranch.vue'
import { useLibraryViews } from './editor'
import { states } from './status'

const roots = ref<TreeNode[]>()
const selected = ref<TreeNode>()
const error = ref('')

let revision = 0

function findCurrent(nodes: TreeNode[], previous: TreeNode): TreeNode | undefined {
  for (const node of nodes) {
    if (previous.gid ? node.gid === previous.gid
      : previous.series_id ? node.series_id === previous.series_id
        : !node.series_id && !node.gid && node.name === previous.name) return node
    const found = findCurrent(node.children ?? [], previous)
    if (found) return found
  }
}

async function load() {
  const current = ++revision
  error.value = ''
  try {
    const nodes = await loadTree()
    if (current !== revision) return
    roots.value = nodes
    if (selected.value) selected.value = findCurrent(nodes, selected.value)
  } catch (cause) {
    if (current === revision) error.value = cause instanceof Error ? cause.message : '无法加载目录树。'
  }
}

const { writable, registerTree } = useLibraryViews()
registerTree(load)
onMounted(load)
</script>

<template>
  <nav aria-label="漫画目录树" class="min-w-0 flex-1 overflow-auto rounded-xl border border-slate-200 bg-white p-3 shadow-sm">
    <p v-if="error" role="alert" class="text-sm text-rose-800">{{ error }} <button class="secondary" @click="load">重试</button></p>
    <p v-else-if="!roots" role="status" class="text-sm text-slate-600">正在读取目录…</p>
    <ul v-else>
      <TreeBranch v-for="(node, index) in roots" :key="index" :node="node" :selected="selected" @select="selected = $event" />
    </ul>
  </nav>
  <MangaDetail v-if="selected?.gid" :key="selected.gid" class="w-[52%]" :gid="selected.gid" @close="selected = undefined" />
  <section v-else class="w-[52%] overflow-auto rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
    <template v-if="selected">
      <span class="text-sm text-slate-600">{{ selected.series_id ? '系列' : '目录' }}</span>
      <h2 class="mt-2 text-xl font-semibold wrap-anywhere">{{ selected.name === '_unknown' ? '未分组' : selected.name }}</h2>
      <SeriesPanel v-if="writable && selected.series_id" :key="selected.series_id" :node="selected" :id="selected.series_id" />
      <p v-else class="mt-3 flex items-center gap-3 text-sm text-slate-600">
        {{ selected.children?.length ? selected.children.length + ' 项' : '暂无成员' }}
        <span v-if="selected.status" class="rounded-md px-2 py-1 text-xs" :class="states[selected.status]?.color">
          {{ states[selected.status]?.label }}
        </span>
      </p>
      <DirectoryPanel v-if="writable && !selected.series_id" :key="selected.name" :node="selected" />
    </template>
    <p v-else class="mt-20 text-center text-sm text-slate-500">在左侧选择目录或漫画，查看详情</p>
  </section>
</template>
