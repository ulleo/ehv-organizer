<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useLibraryViews } from './editor'
import type { TreeNode } from './library'
import { getSeries, type Series } from './series'
import SeriesDialog, { type SeriesAction } from './SeriesDialog.vue'
import { states } from './status'
import { directorySize } from './tree'
import UiIcon from './UiIcon.vue'

const props = defineProps<{ node: TreeNode; id: number; roots: TreeNode[] }>()
const emit = defineEmits<{ select: [gid: string] }>()
const { writable, canWrite } = useLibraryViews()
const series = ref<Series>()
const managing = ref(false)
const action = ref<SeriesAction>()
const error = ref('')
let request = 0

async function load() {
  const current = ++request
  error.value = ''
  try {
    const result = await getSeries(props.id)
    if (current === request) series.value = result
  } catch (cause) {
    if (current !== request) return
    series.value = undefined
    error.value = cause instanceof Error ? cause.message : '无法读取系列。'
  }
}
if (writable) watch(() => props.node, load, { immediate: true })

type Member = Series['members'][number]

function chapterStart(book: Member) {
  if (book.is_special) return book.sp ? Number(book.sp.slice(2)) : Infinity
  return book.chapter ? Number(book.chapter.split('-', 1)[0]) || 0 : -1
}

function memberRow(book: Member, status?: TreeNode['status']) {
  return {
    gid: book.gid, title: book.title, special: book.is_special, status,
    label: book.is_special ? (book.sp || '特典') : book.chapter ? 'Ch.' + book.chapter : '未编号',
  }
}

const members = computed(() => {
  const children = props.node.children ?? []
  if (!series.value) {
    return children.flatMap(book => book.gid ? [{
      gid: book.gid, title: book.name, label: '', special: book.is_special, status: book.status,
    }] : [])
  }
  const byGid = new Map(series.value.members.map(book => [book.gid, book]))
  const local = children.flatMap(child => {
    const book = child.gid && byGid.get(child.gid)
    return book ? [memberRow(book, child.status)] : []
  })
  if (local.length === byGid.size) return local

  // A branch can omit members in other folders or pending organization. For
  // equal chapters, use the same tree order regardless of the selected folder.
  const statuses = new Map<string, TreeNode['status']>()
  const rank = new Map<string, number>()
  for (const folder of props.roots) {
    directorySize(folder, (gid, book) => statuses.set(gid, book.status))
    const branch = folder.children?.find(node => node.series_id === props.id)
    for (const book of branch?.children ?? []) if (book.gid) rank.set(book.gid, rank.size)
  }
  return series.value.members.map(book => ({
    ...memberRow(book, statuses.get(book.gid)), start: chapterStart(book), rank: rank.get(book.gid) ?? rank.size,
  })).sort((a, b) => Number(a.special) - Number(b.special) || a.start - b.start || a.rank - b.rank)
})
const packed = computed(() => members.value.filter(book => book.status === 'packed').length)
</script>

<template>
  <section aria-label="系列详情" class="@container flex min-w-0 flex-1 flex-col overflow-hidden rounded-xl border border-slate-200 bg-white text-sm wrap-anywhere">
    <header class="max-h-[50%] shrink-0 overflow-auto border-b border-slate-200 px-4 py-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="flex min-w-0 flex-1 basis-36 items-start gap-2 text-lg font-semibold">
          <span class="mt-1 shrink-0 rounded-md bg-teal-50 px-2 py-0.5 text-xs font-medium text-teal-800">系列</span>
          {{ node.name }}
        </h2>
        <div v-if="series" class="flex items-center gap-1">
          <template v-if="managing">
            <button class="text-slate-700 hover:bg-slate-100" :disabled="!canWrite" @click="action = 'rename'">改名</button>
            <button class="text-rose-800 hover:bg-rose-50" :disabled="!canWrite" @click="action = 'delete'">删除系列</button>
          </template>
          <button :class="managing ? 'primary' : 'secondary'" :disabled="!managing && !canWrite" @click="managing = !managing">
            <UiIcon v-if="!managing" name="settings" />
            {{ managing ? '完成' : '管理系列' }}
          </button>
        </div>
      </div>
      <div v-if="series || !writable" class="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs tabular-nums text-slate-600">
        <span v-if="series" class="flex min-w-0 items-center gap-1">
          <UiIcon name="folder" class="size-4" />
          {{ series.cross_folder ? '跨目录' : series.target_folder || '未分组' }}
        </span>
        <span class="text-slate-500">#{{ id }}</span>
        <span class="border-l border-slate-200 pl-3">共 {{ members.length }} 本</span>
        <span v-if="packed" class="text-emerald-800">{{ packed }} 本已入库</span>
      </div>
      <p v-if="series?.description" class="mt-2 whitespace-pre-wrap text-slate-600">{{ series.description }}</p>
    </header>
    <p v-if="error" role="alert" class="p-4 text-rose-800">{{ error }} <button class="secondary" @click="load">重试</button></p>
    <p v-else-if="writable && !series" role="status" class="p-4 text-slate-600">正在读取系列…</p>
    <p v-else-if="!members.length" class="m-auto p-4 text-slate-500">暂无成员</p>
    <div v-else class="min-h-0 overflow-auto scroll-pt-9" :class="{ managing, readonly: !writable }">
      <div class="columns sticky top-0 z-10 border-b border-slate-200 bg-slate-50 py-2 text-xs font-medium text-slate-600">
        <span v-if="writable">章节</span><span>{{ writable ? '漫画标题' : '系列成员' }}</span>
        <span class="text-center">状态</span>
        <span v-if="managing" class="text-center">操作</span>
      </div>
      <ul>
        <li v-for="item in members" :key="item.gid" class="flex items-center border-b border-slate-100 last:border-0">
          <button class="columns group min-w-0 flex-1 text-left hover:bg-teal-50 focus-visible:-outline-offset-2"
                  :aria-description="[item.label, item.status && states[item.status]?.label, item.gid].filter(Boolean).join(' · ')"
                  :title="item.title + ' · ' + item.gid" :aria-label="'查看 ' + item.title" @click="emit('select', item.gid)">
            <span v-if="writable" class="text-xs font-semibold tabular-nums" :class="item.special ? 'text-violet-800' : 'text-teal-800'">
              {{ item.label }}
            </span>
            <span class="min-w-0 font-normal group-hover:text-teal-900">{{ item.title }}</span>
            <span v-if="item.status" class="justify-self-center rounded-md px-1.5 py-0.5 text-xs" :class="states[item.status]?.color">
              {{ states[item.status]?.label }}
            </span>
            <span v-else class="text-center text-slate-500">—</span>
            <UiIcon v-if="!managing" name="next" class="size-4 text-slate-400 group-hover:text-teal-700" />
          </button>
          <button v-if="managing" class="remove text-rose-800 hover:bg-rose-50" :disabled="!canWrite"
                  :aria-label="'移出 ' + item.title + ' · ' + item.label + ' · ' + item.gid" @click="action = item">移出</button>
        </li>
      </ul>
    </div>
    <SeriesDialog v-if="series && action" :series="series" :action="action" @close="action = undefined" />
  </section>
</template>

<style scoped>
.columns {
  display: grid;
  grid-template-columns: var(--chapter) minmax(0, 1fr) 3.5rem 1rem;
  gap: var(--spacing-x);
  align-items: center;
  padding-inline: var(--inset);
}
section {
  --chapter: 5.5rem;
  --inset: 1rem;
  --spacing-x: 0.625rem;
  --action: 3rem;
}
button.columns { min-height: 2.25rem; border-radius: 0; }
.readonly .columns { grid-template-columns: minmax(0, 1fr) 3.5rem 1rem; }
.managing .columns { grid-template-columns: var(--chapter) minmax(0, 1fr) 3.5rem var(--action); }
.managing button.columns { grid-template-columns: var(--chapter) minmax(0, 1fr) 3.5rem; padding-right: var(--spacing-x); }
button.remove { width: var(--action); padding-inline: 0; margin-right: var(--inset); font-size: 0.8125rem; }
@container (max-width: 26rem) {
  section > div {
    --chapter: 4rem;
    --inset: 0.625rem;
    --spacing-x: 0.25rem;
    --action: 2.25rem;
  }
  header { padding: 0.625rem; }
  header button { padding-inline: 0.5rem; }
  header h2 { flex-basis: 7rem; }
  button.columns { font-size: 0.8125rem; }
}
</style>
