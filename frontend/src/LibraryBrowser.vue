<script setup lang="ts">
import { ref, watch } from 'vue'
import { recordView } from './bridge'
import { searchByTag, searchManga, type Page, type Tag, type TagKey } from './library'
import { provideLibraryViews, tagHeading, tagLabel } from './editor'
import { states } from './status'
import MangaTree from './MangaTree.vue'
import MangaDetail from './MangaDetail.vue'
import MangaList from './MangaList.vue'

const props = defineProps<{ initial: Page }>()
const page = ref(props.initial)
const status = ref<keyof typeof states | ''>('')
const title = ref('')
const appliedTitle = ref('')
const tagFilter = ref<{ key: TagKey; label: string }>()
const changingTag = ref(false)
const tree = ref(false)
const treeKeyword = ref('')
const treeStatus = ref<keyof typeof states | ''>('')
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
watch([treeKeyword, treeStatus], (_, __, onCleanup) => {
  const timer = window.setTimeout(() => recordView('TreeFilter'), 300)
  onCleanup(() => window.clearTimeout(timer))
})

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
    appliedTitle.value = keyword
    changingTag.value = false
  } catch (cause) {
    if (current === request) error.value = cause instanceof Error ? cause.message : '无法搜索，请重试。'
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

function clearTreeFilters() {
  treeKeyword.value = ''
  treeStatus.value = ''
}
</script>

<template>
  <section class="browser flex min-h-0 flex-1 flex-col gap-4 px-6 py-5">
    <div class="flex items-center gap-3">
      <nav aria-label="浏览方式" class="flex shrink-0 rounded-lg border border-slate-200 bg-white">
        <button :class="{ primary: !tree }" :aria-pressed="!tree" @click="tree = false">漫画列表</button>
        <button :class="{ primary: tree }" :aria-pressed="tree" @click="showTree()">目录树</button>
      </nav>
      <span v-if="!tree && !changingTag" class="shrink-0 text-sm text-slate-600" aria-live="polite">共 {{ page.total }} 本</span>
      <span v-else-if="!tree && busy" class="shrink-0 text-sm text-slate-600" role="status">正在搜索…</span>
      <div v-if="!tree && tagFilter" role="search" aria-label="标签筛选" class="ml-auto flex min-w-0 items-center gap-2">
        <span class="truncate rounded-lg border border-teal-200 bg-teal-50 px-3 py-2 text-sm font-medium text-teal-900"
              :title="tagFilter.label">{{ tagFilter.label }}</span>
        <button type="button" class="shrink-0 text-teal-800" @click="filterByTag()">清除筛选</button>
      </div>
      <form v-else-if="!tree" role="search" class="ml-auto flex items-center gap-2" @submit.prevent="search()">
        <button v-if="title || status || appliedTitle" type="button" class="text-teal-800" @click="title = ''; filter('total')">清除筛选</button>
        <input v-model="title" type="search" aria-label="搜索标题" placeholder="GID、标题、作者、社团或标签" :title="searchHint"
               class="w-60 rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm focus:outline-teal-700">
        <button class="primary" type="submit">搜索</button>
      </form>
      <div v-else role="search" aria-label="目录树筛选" class="ml-auto flex min-w-0 items-center gap-2">
        <button v-if="treeKeyword || treeStatus" type="button" class="shrink-0 text-teal-800"
                @click="clearTreeFilters">清除筛选</button>
        <input v-model="treeKeyword" type="search" aria-label="搜索目录树" placeholder="目录、系列、GID、标题或标签"
               :title="'目录、系列、子标题、' + searchHint"
               class="min-w-0 w-60 rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm focus:outline-teal-700">
        <select v-model="treeStatus" aria-label="目录树状态"
                class="shrink-0 rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm focus:outline-teal-700">
          <option value="">全部状态</option>
          <option v-for="(state, key) in states" :key="key" :value="key">{{ state.label }}</option>
        </select>
      </div>
    </div>
    <nav v-if="!tree" aria-label="仪表盘" class="grid grid-cols-5 gap-3">
      <button v-for="(item, key) in counters" :key="key" type="button"
              class="counter" :aria-pressed="key === (status || 'total')" @click="filter(key)">
        <span>{{ item.label }}</span>
        <strong class="text-xl tabular-nums" :class="item.color">{{ page.stats[key] }}</strong>
      </button>
    </nav>
    <div v-if="tree" class="flex min-h-0 flex-1">
      <MangaTree :keyword="treeKeyword" :status="treeStatus" :focus-gid="focusGid"
                 @clear-keyword="treeKeyword = ''" @clear-status="treeStatus = ''" @search-tag="filterByTag" />
    </div>
    <p v-if="error" role="alert" class="text-sm text-rose-800">{{ error }}</p>
    <div v-if="!tree && !changingTag" class="flex min-h-0 flex-1 gap-4">
      <MangaList :key="page.page" :data="page" :busy="busy" :selected="selected"
                 @change-page="search($event, appliedTitle)" @select="selected = $event" />
      <MangaDetail v-if="selected" :key="selected" :gid="selected" class="w-[42%]" locate
                   @locate="showTree(selected)" @search-tag="filterByTag" @close="selected = ''" />
    </div>
  </section>
</template>

<style scoped>
.counter {
  justify-content: space-between;
  padding-block: 0.75rem;
  background-color: white;
  border: 1px solid var(--color-slate-200);
}
.counter[aria-pressed="true"], .counter:hover {
  border-color: var(--color-teal-600);
  background-color: var(--color-teal-50);
}
.counter strong {
  background: transparent;
}
@media (max-height: 640px) {
  .browser { padding-block: 0.625rem; gap: 0.625rem; }
  .counter { padding-block: 0.375rem; }
  .counter strong { font-size: 1rem; }
}
</style>
