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
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { loadTree, moveToFolder, type Tag } from './library'
import { useTreeNavigation, type TreeFilters } from './tree'
import { addMembers } from './series'
import SeriesPanel from './SeriesPanel.vue'
import DirectoryPanel from './DirectoryPanel.vue'
import MangaDetail from './MangaDetail.vue'
import TreeBranch from './TreeBranch.vue'
import UiIcon from './UiIcon.vue'
import { useLibraryViews } from './editor'
import { states } from './status'

const props = defineProps<{ focusGid?: string }>()
const emit = defineEmits<{ searchTag: [tag: Tag] }>()
const filters = defineModel<TreeFilters>('filters', { required: true })
const { roots, selected, rows, select, locate, replace, folderOf } = useTreeNavigation(filters)
const directoryCount = computed(() => rows.filtered ? roots.value?.filter(rows.visible).length : roots.value?.length)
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

const error = ref('')
let revision = 0

async function showManga(gid: string) {
  if (!locate(gid)) return
  await nextTick()
  tree.value?.querySelector('[aria-current="true"]')?.scrollIntoView?.({ block: 'center' })
}

async function load() {
  const current = ++revision
  error.value = ''
  try {
    const nodes = await loadTree()
    if (current !== revision) return
    const initial = !roots.value
    replace(nodes)
    if (initial && props.focusGid) showManga(props.focusGid)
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
  if (dragging && rows.filtered) revealTimer = setTimeout(() => { revealFolders.value = true }, 0)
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
      const source = folderOf(gid)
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
       class="min-w-0 shrink-0 overflow-auto scroll-pt-12 rounded-xl border border-slate-200 bg-white text-sm">
    <div class="sticky top-0 z-10 border-b border-slate-200 bg-white px-4 py-2.5">
      <div class="flex items-center justify-between gap-2">
        <h2 class="font-semibold">漫画目录</h2>
        <span v-if="roots && !error" class="text-xs tabular-nums text-slate-500">
          {{ rows.filtered ? '匹配' : '共' }} {{ directoryCount }} 个目录
        </span>
      </div>
      <p v-if="moveError || moveNotice" :role="moveError ? 'alert' : 'status'"
         class="mt-2 max-h-15 overflow-auto text-xs leading-5 wrap-anywhere"
         :class="moveError ? 'text-rose-800' : 'text-teal-800'">{{ moveError || moveNotice }}</p>
    </div>
    <p v-if="error" role="alert" class="p-3 text-rose-800 wrap-anywhere">{{ error }} <button class="secondary" @click="load">重试</button></p>
    <p v-else-if="!roots" role="status" class="p-3 text-slate-600">正在读取目录…</p>
    <p v-if="roots && !error && rows.empty" role="status" class="p-3 text-center text-sm text-slate-600">没有匹配的目录或漫画</p>
    <ul v-if="roots && !error" class="p-2" @dragstart="beginDrag" @dragend="endDrag"
        @dragover="dragOver" @dragleave="highlight()" @drop.prevent="drop">
      <TreeBranch v-for="node in roots" :key="node.name" :movable="movable" :node="node" :selected="selected"
                  :rows="rows" :reveal-folders="revealFolders"
                  :peek="peekFolder === node.name" @select="select" />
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
  <section v-else :key="selected?.series_id ?? selected?.name"
           class="min-w-0 flex-1 overflow-auto rounded-xl border border-slate-200 bg-white p-4 wrap-anywhere">
    <template v-if="selected">
      <h2 class="flex items-start gap-2 text-lg font-semibold">
        <span class="mt-1 shrink-0 rounded-md bg-teal-50 px-2 py-0.5 text-xs font-medium text-teal-800">
          {{ selected.series_id ? '系列' : '目录' }}
        </span>
        <span class="wrap-anywhere">{{ selected.name === '_unknown' ? '未分组' : selected.name }}</span>
      </h2>
      <DirectoryPanel v-if="!selected.series_id" :node="selected" />
      <SeriesPanel v-else-if="writable" :node="selected" :id="selected.series_id" @select="showManga" />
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
    <div v-else class="flex min-h-full flex-col items-center justify-center gap-2 text-center text-sm text-slate-600">
      <UiIcon name="folder" class="mb-1 size-12 rounded-xl bg-teal-50 p-2.5 text-teal-700" />
      <h2 class="text-base font-semibold text-slate-800">从左侧选择目录、系列或漫画</h2>
      <p>{{ writable ? '选择目录可批量整理，选择漫画可编辑详情。' : '选择后可在这里查看详情。' }}</p>
    </div>
  </section>
</template>
