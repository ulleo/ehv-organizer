<script lang="ts">
// Keep the last width across view switches even when storage is unavailable.
const widthKey = 'ehv-tree-percent'
const defaultWidth = 46
let lastWidth = defaultWidth
try {
  const saved = Number(window.localStorage.getItem(widthKey))
  if (saved >= 34 && saved <= 56) lastWidth = saved
} catch { /* Storage is optional. */ }
</script>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { loadTree, moveToFolder, type Tag, type TreeNode } from './library'
import { addMembers } from './series'
import SeriesPanel from './SeriesPanel.vue'
import DirectoryPanel from './DirectoryPanel.vue'
import MangaDetail from './MangaDetail.vue'
import TreeBranch from './TreeBranch.vue'
import { useLibraryViews } from './editor'
import { states } from './status'

const props = defineProps<{ keyword: string; status: TreeNode['status']; focusGid?: string }>()
const emit = defineEmits<{ clearKeyword: []; clearStatus: []; searchTag: [tag: Tag] }>()
const roots = shallowRef<TreeNode[]>()
const selected = shallowRef<TreeNode>()
const tree = ref<HTMLElement>()
const width = ref(lastWidth)

function resize(event: PointerEvent) {
  const handle = event.currentTarget as HTMLElement
  if (!handle.hasPointerCapture(event.pointerId)) return
  const { left, width: total } = handle.parentElement!.getBoundingClientRect()
  width.value = Math.min(56, Math.max(34, Math.round(100 * (event.clientX - left - handle.offsetWidth / 2) / total)))
}

function rememberWidth(value: number) {
  lastWidth = width.value = Math.min(56, Math.max(34, value))
  try { window.localStorage.setItem(widthKey, String(width.value)) } catch { /* Keep the session value. */ }
}

const expandPath = shallowRef<TreeNode[]>()
const error = ref('')

// Normalize once per book across all its series. Keep tag boundaries intact.
const tagText = computed(() => {
  const tags = new Map<string, string>()
  function index(node: TreeNode) {
    if (node.gid && node.search_tags?.length && !tags.has(node.gid)) {
      tags.set(node.gid, node.search_tags.join('\0').toLowerCase())
    }
    node.children?.forEach(index)
  }
  roots.value?.forEach(index)
  return tags
})

// Filter the displayed rows only. Directory actions always use the full node.
const matches = computed(() => {
  const query = props.keyword.toLowerCase()
  const status = props.status
  if (!query && !status) return
  const gid = 'ehv:' + query.trim().replace(/^ehv:/, '')
  const visible = new Set<TreeNode>()
  const gidPath = new Set<TreeNode>()
  function matchesKeyword(node: TreeNode, statusMatch = true) {
    return !query || node.name.toLowerCase().includes(query)
      || (node.name === '_unknown' && !node.gid && '未分组'.includes(query))
      || !!node.search_titles?.some(title => title.toLowerCase().includes(query))
      || (statusMatch && !!node.gid && (node.gid === gid || !!tagText.value.get(node.gid)?.includes(query)))
  }
  function visit(node: TreeNode) {
    let statusMatch = !status || node.status === status
    if (node.gid === gid && statusMatch) gidPath.add(node)
    let keywordMatch = matchesKeyword(node, statusMatch)
    // Retain the legacy title and directory behavior. GID and tags match individual books.
    for (const child of node.children ?? []) {
      const found = visit(child)
      keywordMatch ||= found.keywordMatch
      statusMatch ||= found.statusMatch
      if (gidPath.has(child)) gidPath.add(node)
    }
    if (keywordMatch && statusMatch) visible.add(node)
    return { keywordMatch, statusMatch }
  }
  roots.value?.forEach(visit)
  return { visible, gidPath, matchesKeyword }
})

let revision = 0

function findPath(
  nodes: TreeNode[], match: (node: TreeNode, parent?: TreeNode) => boolean, parent?: TreeNode,
): TreeNode[] | undefined {
  for (const node of nodes) {
    if (match(node, parent)) return [node]
    if (!node.children) continue
    const found = findPath(node.children, match, node)
    if (found) return [node, ...found]
  }
}

function sameNode(node: TreeNode, target: TreeNode) {
  if (target.gid) return node.gid === target.gid
  if (target.series_id) return node.series_id === target.series_id
  return !node.gid && !node.series_id && node.name === target.name
}

// A series can span folders, and one book can appear in several series.
function preferredPath(nodes: TreeNode[], match: (node: TreeNode) => boolean, within?: TreeNode) {
  const local = within && findPath(nodes, (node, parent) => match(node) && !!parent && sameNode(parent, within))
  return local ?? findPath(nodes, match)
}

function showManga(gid: string) {
  const nodes = roots.value ?? []
  const current = selected.value
  const path = current?.gid === gid
    ? findPath(nodes, node => node === current)
    : preferredPath(nodes, node => node.gid === gid, current)
  const book = path?.at(-1)
  if (!book) return
  if (matches.value && !matches.value.matchesKeyword(book)) emit('clearKeyword')
  if (props.status && book.status !== props.status) emit('clearStatus')
  expandPath.value = path
  selected.value = book
  nextTick(() => {
    tree.value?.querySelector('[aria-current="true"]')?.scrollIntoView?.({ block: 'center' })
    expandPath.value = undefined
  })
}

async function load() {
  const current = ++revision
  error.value = ''
  try {
    const nodes = await loadTree()
    if (current !== revision) return
    const oldRoots = roots.value
    roots.value = nodes
    const previous = selected.value
    if (!oldRoots && props.focusGid) showManga(props.focusGid)
    else if (oldRoots && previous) {
      const parent = findPath(oldRoots, node => node === previous)?.at(-2)
      selected.value = preferredPath(nodes, node => sameNode(node, previous), parent)?.at(-1)
    }
  } catch (cause) {
    if (current === revision) error.value = cause instanceof Error ? cause.message : '无法加载目录树。'
  }
}

const { writable, canWrite, registerTree, refresh } = useLibraryViews()
const moving = ref(false)
const moveError = ref('')
const moveNotice = ref('')
const movable = computed(() => canWrite.value && !moving.value)
let dragging: string | undefined
let hovered: HTMLButtonElement | undefined
const peekFolder = ref('')
let peekTimer: ReturnType<typeof setTimeout> | undefined
const revealFolders = ref(false)
let revealTimer: ReturnType<typeof setTimeout> | undefined

function endDrag() {
  clearTimeout(revealTimer)
  highlight(undefined)
  peekFolder.value = ''
  dragging = undefined
  revealFolders.value = false
}

function beginDrag(event: DragEvent) {
  if (!movable.value) return
  dragging = (event.target as Element).closest('button')?.dataset.gid
  moveError.value = ''
  moveNotice.value = ''
  if (dragging && event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('application/x-ehv-gid', dragging)
  }
  // Let the WebView capture the drag image before revealing other folders.
  if (dragging && matches.value) revealTimer = setTimeout(() => { revealFolders.value = true }, 0)
}

function destination(event: DragEvent) {
  if (!movable.value || !dragging) return
  const button = (event.target as Element).closest('button')
  if (button?.dataset.folder || button?.dataset.series) return button
}

function highlight(button?: HTMLButtonElement) {
  if (button === hovered) return
  clearTimeout(peekTimer)
  hovered?.removeAttribute('data-drop-target')
  hovered = button
  hovered?.setAttribute('data-drop-target', '')
  const folder = button?.dataset.folder
  if (folder && button.getAttribute('aria-expanded') === 'false') {
    peekTimer = setTimeout(() => { peekFolder.value = folder }, 450)
  }
}

function dragOver(event: DragEvent) {
  const target = destination(event)
  highlight(target)
  if (target) event.preventDefault()
}

async function drop(event: DragEvent) {
  const target = destination(event)
  const gid = dragging
  endDrag()
  if (!target || !gid) return
  const { folder, series } = target.dataset
  moving.value = true
  moveError.value = ''
  try {
    if (series) {
      const source = findPath(roots.value ?? [], node => node.gid === gid)?.[0]
      if (!source || source.name === '待整理' || source.name === '_unknown') {
        moveError.value = '请先把漫画整理到作者或社团目录，再加入系列。'
        return
      }
      await addMembers(Number(series), [gid])
      moveNotice.value = '已加入系列「' + target.title + '」，原分组保留'
    } else if (folder) await moveToFolder(gid, folder)
    await refresh()
  } catch (cause) {
    moveError.value = cause instanceof Error ? cause.message : (series ? '加入系列失败，请重试。' : '移动失败，请重试。')
  } finally {
    moving.value = false
  }
}

registerTree(load)
onMounted(load)
onUnmounted(endDrag)
</script>

<template>
  <nav ref="tree" id="library-tree" aria-label="漫画目录树" :style="{ width: width + '%' }"
       class="min-w-0 shrink-0 overflow-auto rounded-xl border border-slate-200 bg-white p-3 shadow-sm">
    <p v-if="error" role="alert" class="text-sm text-rose-800">{{ error }} <button class="secondary" @click="load">重试</button></p>
    <p v-else-if="!roots" role="status" class="text-sm text-slate-600">正在读取目录…</p>
    <p v-if="moveError" role="alert" class="sticky top-0 z-10 bg-white p-2 text-sm text-rose-800">{{ moveError }}</p>
    <p v-if="moveNotice" role="status" class="sticky top-0 z-10 bg-white p-2 text-sm text-teal-800 wrap-anywhere">{{ moveNotice }}</p>
    <p v-if="roots && !error && matches?.visible.size === 0" role="status" class="p-3 text-center text-sm text-slate-600">没有匹配的目录或漫画</p>
    <ul v-if="roots && !error" @dragstart="beginDrag" @dragend="endDrag"
        @dragover="dragOver" @dragleave="highlight()" @drop.prevent="drop">
      <TreeBranch v-for="node in roots" :key="node.name" :movable="movable" :node="node" :selected="selected"
                  :expand-path="expandPath" :matches="matches" :reveal-folders="revealFolders"
                  :peek="peekFolder === node.name" @select="selected = $event" />
    </ul>
  </nav>
  <div role="separator" tabindex="0" aria-label="目录树宽度" aria-orientation="vertical" aria-controls="library-tree"
       :aria-valuenow="width" aria-valuemin="34" aria-valuemax="56" :aria-valuetext="width + '%'"
       class="group grid w-4 shrink-0 cursor-col-resize touch-none place-items-center select-none focus-visible:outline-teal-600"
       title="拖动调节目录树宽度，双击还原"
       @pointerdown="($event.currentTarget as HTMLElement).setPointerCapture($event.pointerId)"
       @pointermove="resize" @lostpointercapture="rememberWidth(width)" @dblclick="rememberWidth(defaultWidth)"
       @keydown.left.prevent="rememberWidth(width - 2)" @keydown.right.prevent="rememberWidth(width + 2)"
       @keydown.enter.prevent="rememberWidth(defaultWidth)">
    <span class="h-10 w-1 rounded-full bg-slate-300 group-hover:bg-teal-600 group-focus:bg-teal-600"></span>
  </div>
  <MangaDetail v-if="selected?.gid" :key="selected.gid" class="flex-1" :gid="selected.gid" locate
               @locate="showManga(selected.gid)" @search-tag="emit('searchTag', $event)" @close="selected = undefined" />
  <section v-else class="min-w-0 flex-1 overflow-auto rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
    <template v-if="selected">
      <span class="text-sm text-slate-600">{{ selected.series_id ? '系列' : '目录' }}</span>
      <h2 class="mt-2 text-xl font-semibold wrap-anywhere">{{ selected.name === '_unknown' ? '未分组' : selected.name }}</h2>
      <DirectoryPanel v-if="!selected.series_id" :key="selected.name" :node="selected" />
      <SeriesPanel v-else-if="writable" :key="selected.series_id" :node="selected" :id="selected.series_id" @select="showManga" />
      <template v-else>
        <p class="mt-3 flex items-center gap-3 text-sm text-slate-600">
          {{ selected.children?.length ? selected.children.length + ' 本' : '暂无成员' }}
          <span v-if="selected.status" class="rounded-md px-2 py-1 text-xs" :class="states[selected.status]?.color">
            {{ states[selected.status]?.label }}
          </span>
        </p>
        <button v-for="member in selected.children" :key="member.gid" :aria-label="'查看 ' + member.name"
                class="mt-2 w-full justify-start! text-left wrap-anywhere text-teal-800 hover:bg-teal-50"
                @click="member.gid && showManga(member.gid)">{{ member.name }}</button>
      </template>
    </template>
    <p v-else class="mt-20 text-center text-sm text-slate-500">在左侧选择目录或漫画，查看详情</p>
  </section>
</template>
