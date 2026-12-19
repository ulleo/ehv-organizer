<script setup lang="ts">
import { ref, watch } from 'vue'
import { recordView } from './bridge'
import { searchByTag, searchManga, type Page, type Tag, type TagKey } from './library'
import { provideLibraryViews, tagHeading, tagLabel } from './editor'
import { states } from './status'
import type { TreeFilters } from './tree'
import MangaTree from './MangaTree.vue'
import MangaDetail from './MangaDetail.vue'
import MangaList from './MangaList.vue'
import UiIcon from './UiIcon.vue'

const props = defineProps<{ initial: Page }>()
const page = ref(props.initial)
const status = ref<keyof typeof states | ''>('')
const appliedStatus = ref(status.value)
const title = ref('')
const appliedTitle = ref('')
const tagFilter = ref<{ key: TagKey; label: string }>()
const changingTag = ref(false)
const tree = ref(false)
const treeFilters = ref<TreeFilters>({ keyword: '', status: '' })
const focusGid = ref('')
const selected = ref('')
const busy = ref(false)
const error = ref('')
const counters = {
  total: { label: '全部漫画', color: 'text-slate-800' },
  ...states,
}
const searchHint = '完整 GID、原标题、日文标题、整理后标题，或作者、社团、Cosplayer 等标签的原名或译名'
let request = 0

let query = { number: page.value.page, keyword: '', keepDetail: true }
const views = provideLibraryViews(!!props.initial.writable, () => search(query.number, query.keyword, query.keepDetail))

defineExpose({ refresh: views.refresh })

watch(tree, active => recordView(active ? 'TreeView' : 'ListView'))
watch(treeFilters, (_, __, onCleanup) => {
  const timer = window.setTimeout(() => recordView('TreeFilter'), 300)
  onCleanup(() => window.clearTimeout(timer))
}, { deep: true })

async function search(number = 1, keyword = title.value, keepDetail = false) {
  query = { number, keyword, keepDetail }
  const current = ++request
  busy.value = true
  error.value = ''
  try {
    const result = tagFilter.value
      ? await searchByTag(number, tagFilter.value.key, status.value)
      : await searchManga(number, keyword, status.value)
    if (current !== request) return
    if (!keepDetail) selected.value = ''
    query = { number: result.page, keyword, keepDetail: true }
    page.value = result
    appliedStatus.value = status.value
    appliedTitle.value = keyword
    changingTag.value = false
  } catch (cause) {
    if (current !== request) return
    if (!changingTag.value) {
      status.value = appliedStatus.value
      if (!keyword && !title.value) title.value = appliedTitle.value
      query = { number: page.value.page, keyword: appliedTitle.value, keepDetail: true }
    }
    error.value = cause instanceof Error ? cause.message : '无法搜索，请重试。'
  } finally {
    if (current === request) busy.value = false
  }
}

function filter(key: keyof typeof counters) {
  tree.value = false
  status.value = key === 'total' ? '' : key
  search()
}

function filterByTag(tag?: Tag) {
  // Don't show an earlier result under the new tag if the request is slow or fails.
  changingTag.value = true
  selected.value = ''
  title.value = appliedTitle.value = ''
  tagFilter.value = tag && {
    key: { namespace: tag.namespace, name: tag.name },
    label: tagHeading(tag.namespace) + ' · ' + tagLabel(tag),
  }
  filter('total')
}

function showTree(gid = '') {
  if (tree.value) return
  focusGid.value = gid
  tree.value = true
}
</script>

<template>
  <section class="browser flex min-h-0 flex-1 flex-col">
    <div class="controls">
      <nav aria-label="浏览方式" class="view-switch flex shrink-0 items-center gap-0.5 rounded-[10px] p-0.5">
        <button :aria-pressed="!tree" @click="tree = false"><UiIcon name="list" />漫画列表</button>
        <button :aria-pressed="tree" @click="showTree()"><UiIcon name="tree" />目录树</button>
      </nav>
      <nav v-if="!tree" aria-label="仪表盘" title="全库统计，点击按状态筛选" class="counters flex items-center">
        <button v-for="(item, key) in counters" :key="key" type="button"
                class="counter" :aria-pressed="key === (status || 'total')" @click="filter(key)">
          <span>{{ item.label }}</span>
          <strong class="tabular-nums" :class="item.color">{{ page.stats[key] }}</strong>
        </button>
      </nav>
      <div v-if="!tree && tagFilter" role="search" aria-label="标签筛选" class="ml-auto flex min-w-0 items-center gap-2">
        <span class="truncate rounded-lg border border-teal-200 bg-teal-50 px-3 py-1.5 text-sm font-medium text-teal-900"
              :title="tagFilter.label">{{ tagFilter.label }}</span>
        <button type="button" class="reset" @click="filterByTag()"><UiIcon name="close" />清除筛选</button>
      </div>
      <form v-else-if="!tree" role="search" class="ml-auto flex min-w-0 flex-1 items-center justify-end gap-2" @submit.prevent="search()">
        <button v-if="title || status || appliedTitle" type="button" class="reset" @click="title = ''; filter('total')">清除筛选</button>
        <div class="search-box">
          <UiIcon name="search" />
          <input v-model="title" type="search" aria-label="搜索标题" placeholder="GID、标题、作者、社团或标签" :title="searchHint">
          <button type="submit" class="shrink-0 text-teal-800 hover:bg-teal-50">搜索</button>
        </div>
      </form>
      <div v-else role="search" aria-label="目录树筛选" class="ml-auto flex min-w-0 flex-1 items-center justify-end gap-2">
        <button v-if="treeFilters.keyword || treeFilters.status" type="button" class="reset"
                @click="treeFilters = { keyword: '', status: '' }">清除筛选</button>
        <div class="search-box">
          <UiIcon name="search" />
          <input v-model="treeFilters.keyword" type="search" aria-label="搜索目录树" placeholder="即时筛选目录、系列、GID 或标题"
                 :title="'目录、系列、子标题、' + searchHint">
        </div>
        <select v-model="treeFilters.status" aria-label="目录树状态"
                class="h-9 shrink-0 rounded-lg border border-slate-200 bg-white px-2 text-sm">
          <option value="">全部状态</option>
          <option v-for="(state, key) in states" :key="key" :value="key">{{ state.label }}</option>
        </select>
      </div>
    </div>
    <div v-if="tree" class="flex min-h-0 flex-1">
      <MangaTree v-model:filters="treeFilters" :focus-gid="focusGid" @search-tag="filterByTag" />
    </div>
    <p v-if="error" role="alert" class="max-h-16 overflow-auto text-sm text-rose-800 wrap-anywhere">{{ error }}</p>
    <p v-if="!tree && changingTag && busy" class="m-auto text-sm text-slate-600" role="status">正在搜索…</p>
    <div v-if="!tree && !changingTag" class="flex min-h-0 flex-1 gap-3">
      <MangaList :key="page.page" :data="page" :busy="busy" :selected="selected"
                 :filtered="!!(tagFilter || appliedStatus || appliedTitle)"
                 @change-page="search($event, appliedTitle)" @select="selected = $event" />
      <MangaDetail v-if="selected" :key="selected" :gid="selected" class="w-[clamp(350px,42%,640px)]" locate
                   @locate="showTree(selected)" @search-tag="filterByTag" @close="selected = ''" />
    </div>
  </section>
</template>

<style scoped>
.browser {
  gap: 0.875rem;
  padding: 0.875rem var(--gutter) 1rem;
}
.controls { display: flex; gap: 1rem; align-items: center; }
.view-switch { background: #e6ebf0; }
.view-switch button {
  color: var(--color-slate-600);
  padding-inline: 0.65rem;
  white-space: nowrap;
}
.view-switch button[aria-pressed="true"] {
  color: var(--color-teal-800);
  font-weight: 600;
  background: white;
  box-shadow: 0 1px 3px #142d451f;
}
.view-switch button:hover { color: var(--color-teal-800); }
.counters {
  gap: 0.1rem;
  padding-left: 0.875rem;
  border-left: 1px solid var(--color-slate-300);
}
.counter {
  color: var(--color-slate-600);
  padding-inline: 0.5rem;
  font-size: 0.8125rem;
  white-space: nowrap;
}
.counter[aria-pressed="true"] {
  background: #d8eee9;
  color: var(--color-teal-900);
  font-weight: 600;
}
.counter:hover { background: #e1ebe9; }
.counter strong { background: transparent; font-weight: 600; }
button.reset { flex-shrink: 0; padding-inline: 0.25rem; color: var(--color-teal-800); font-size: 0.8125rem; }
button.reset:hover { text-decoration: underline; }
.search-box {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  min-width: 0;
  width: 21rem;
  height: 2.25rem;
  padding-left: 0.65rem;
  border: 1px solid var(--color-slate-200);
  border-radius: 0.55rem;
  background: white;
  color: var(--color-slate-500);
}
.search-box:focus-within { border-color: var(--color-teal-600); box-shadow: 0 0 0 2px #0d94881a; }
.search-box input {
  width: 100%;
  min-width: 0;
  height: 100%;
  outline: none;
  color: var(--color-slate-800);
  font-size: 0.875rem;
}
.search-box input::placeholder { color: var(--color-slate-500); }
.search-box button { border-left: 1px solid var(--color-slate-200); border-radius: 0 0.5rem 0.5rem 0; }
@media (max-width: 1050px) {
  .controls { flex-wrap: wrap; gap: 0.5rem; }
  .counters { order: 1; width: 100%; padding: 0; border: 0; gap: 0.75rem; }
  .counter { padding-block: 0.25rem; }
}
@media (max-height: 640px) {
  .browser { padding-block: 0.5rem; gap: 0.5rem; }
}
</style>
