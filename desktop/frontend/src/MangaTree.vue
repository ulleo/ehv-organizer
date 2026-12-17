<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { loadTree, moveToFolder, type TreeNode } from './library'
import SeriesPanel from './SeriesPanel.vue'
import DirectoryPanel from './DirectoryPanel.vue'
import MangaDetail from './MangaDetail.vue'
import TreeBranch from './TreeBranch.vue'
import { useLibraryViews } from './editor'
import { useTasks } from './tasks'
import { states } from './status'

const props = defineProps<{ keyword: string; status: TreeNode['status'] }>()
const roots = shallowRef<TreeNode[]>()
const selected = shallowRef<TreeNode>()
const error = ref('')

// Filter the displayed rows only. Directory actions always use the full node.
const matches = computed(() => {
  const query = props.keyword.toLowerCase()
  const status = props.status
  if (!query && !status) return
  const visible = new Set<TreeNode>()
  function visit(node: TreeNode) {
    let titleMatch = !query || node.name.toLowerCase().includes(query)
      || (node.name === '_unknown' && !node.gid && '未分组'.includes(query))
      || !!node.search_titles?.some(title => title.toLowerCase().includes(query))
    let statusMatch = !status || node.status === status
    // As in the legacy tree, different children can satisfy the two filters.
    for (const child of node.children ?? []) {
      const found = visit(child)
      titleMatch ||= found.titleMatch
      statusMatch ||= found.statusMatch
    }
    if (titleMatch && statusMatch) visible.add(node)
    return { titleMatch, statusMatch }
  }
  roots.value?.forEach(visit)
  return visible
})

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

const { writable, registerTree, refresh } = useLibraryViews()
const tasks = useTasks()
const moving = ref(false)
const moveError = ref('')
const movable = computed(() => writable && !moving.value && !tasks?.running.value)
let dragging: string | undefined
const revealFolders = ref(false)
let revealTimer: ReturnType<typeof setTimeout> | undefined

function endDrag() {
  clearTimeout(revealTimer)
  dragging = undefined
  revealFolders.value = false
}

function beginDrag(event: DragEvent) {
  if (!movable.value) return
  dragging = (event.target as Element).closest('button')?.dataset.gid
  if (dragging && event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('application/x-ehv-gid', dragging)
  }
  // Let the WebView capture the drag image before revealing other folders.
  if (dragging && matches.value) revealTimer = setTimeout(() => { revealFolders.value = true }, 0)
}

function destination(event: DragEvent) {
  if (movable.value && dragging) return (event.target as Element).closest('button')?.dataset.folder
}

async function drop(event: DragEvent) {
  const folder = destination(event)
  const gid = dragging
  endDrag()
  if (!folder || !gid) return
  moving.value = true
  moveError.value = ''
  try {
    await moveToFolder(gid, folder)
    await refresh()
  } catch (cause) {
    moveError.value = cause instanceof Error ? cause.message : '移动失败，请重试。'
  } finally {
    moving.value = false
  }
}

registerTree(load)
onMounted(load)
onUnmounted(endDrag)
</script>

<template>
  <nav aria-label="漫画目录树" class="min-w-0 flex-1 overflow-auto rounded-xl border border-slate-200 bg-white p-3 shadow-sm">
    <p v-if="error" role="alert" class="text-sm text-rose-800">{{ error }} <button class="secondary" @click="load">重试</button></p>
    <p v-else-if="!roots" role="status" class="text-sm text-slate-600">正在读取目录…</p>
    <p v-if="moveError" role="alert" class="text-sm text-rose-800">{{ moveError }}</p>
    <p v-if="roots && !error && matches?.size === 0" role="status" class="p-3 text-center text-sm text-slate-600">没有匹配的目录或漫画</p>
    <ul v-if="roots && !error" @dragstart="beginDrag" @dragend="endDrag"
        @dragover="destination($event) && $event.preventDefault()" @drop.prevent="drop">
      <TreeBranch v-for="(node, index) in roots" :key="index" :movable="movable" :node="node" :selected="selected"
                  :matches="matches" :reveal-folders="revealFolders" @select="selected = $event" />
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
