<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { Clipboard } from '@wailsio/runtime'
import { reveal, revealPacked } from './settings'
import { visitGallery, type Tag } from './library'
import { useLibraryViews } from './editor'
import SeriesMembership from './SeriesMembership.vue'
import TagGroups from './TagGroups.vue'
import TagEditor from './TagEditor.vue'
import OrganizeManga from './OrganizeManga.vue'
import PackButton from './PackButton.vue'
import RemoveArchive from './RemoveArchive.vue'
import FetchTagsButton from './FetchTagsButton.vue'
import UiIcon from './UiIcon.vue'
import { states } from './status'

const props = defineProps<{ gid: string; locate?: boolean }>()
defineEmits<{ close: []; locate: []; searchTag: [tag: Tag] }>()
const { writable, editor } = useLibraryViews()
const session = editor(props.gid)
const { item, form, load, error, editing, saving, canSave, save, discard, dirty, hasDraft, feedback, tagInputs } = session
const { hasDraft: hasChapterDraft, saving: savingChapter } = session.chapters
const fields = {
  final_title: '整理后标题', sub_title: '子标题', title: '原标题',
  title_japanese: '日文标题', category: '分类', language: '语言',
}

const content = ref<HTMLElement>()
watch(editing, () => {
  if (content.value) content.value.scrollTop = 0
}, { flush: 'post' })

const actionError = ref('')
const copied = ref('')
async function open(action: 'source' | 'target' | 'gallery') {
  if (!item.value) return
  actionError.value = ''
  try {
    if (action === 'source') await reveal(item.value.source_path)
    else if (action === 'target') await revealPacked(props.gid)
    else await visitGallery(props.gid)
  } catch (cause) {
    actionError.value = cause instanceof Error ? cause.message : '打开失败，请重试。'
  }
}

async function copyName(title: string) {
  try {
    await Clipboard.SetText(title + '.cbz')
    copied.value = '已复制文件名'
  } catch {
    copied.value = '复制失败，请手动复制。'
  }
}

onMounted(load)
</script>

<template>
  <aside aria-label="漫画详情" class="flex min-h-0 min-w-0 flex-col overflow-hidden rounded-xl border border-slate-200 bg-white text-sm shadow-sm">
    <header class="max-h-[42%] shrink-0 overflow-auto border-b border-slate-200 px-3 py-1.5">
      <div class="flex flex-wrap items-center gap-x-1 gap-y-0.5">
        <span class="min-w-0 flex-1 truncate pl-1 font-mono text-xs text-slate-600" :title="gid">{{ gid }}</span>
        <button v-if="item?.has_token && /^ehv:\d+$/.test(gid)" class="link" title="在默认浏览器中打开原站"
                @click="open('gallery')">
          原站
          <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">
            <path d="M6 3H3v10h10v-3M8 2h6v6M14 2 7 9" />
          </svg>
        </button>
        <div v-if="item" class="shortcuts flex items-center gap-1">
          <button class="secondary" aria-label="打开源目录"
                  :title="item.source_exists ? item.source_path : '源目录不存在或无法访问'"
                  :disabled="!item.source_path || !item.source_exists" @click="open('source')">
            <UiIcon name="folder" />源目录
          </button>
          <button class="secondary" aria-label="打开目标目录" :disabled="!item.packed_path"
                  :title="item.packed_path ? '打开上次打包所在目录 · ' + item.packed_path : '尚未打包，暂无目标目录'"
                  @click="open('target')">
            <UiIcon name="folder" />目标目录
          </button>
          <button v-if="locate" class="link ml-auto" @click="$emit('locate')"><UiIcon name="tree" />在树中定位</button>
        </div>
        <button class="close" @click="$emit('close')"><UiIcon name="close" />关闭详情</button>
      </div>
      <p v-if="actionError" role="alert" class="mt-1 text-xs text-rose-800 wrap-anywhere">{{ actionError }}</p>
      <p v-if="error" role="alert" class="mt-1 text-rose-800 wrap-anywhere">{{ error }} <button class="secondary" @click="load">重试</button></p>
    </header>
    <p v-if="!item && !error" class="p-4 text-slate-500" role="status">正在加载详情…</p>
    <div v-if="item && form" ref="content" class="min-h-0 flex-1 overflow-auto px-4 py-3 leading-5 wrap-anywhere">
      <h2 class="text-lg leading-6 font-semibold text-slate-900" :class="{ truncate: editing }" :title="item.final_title || item.title">{{ item.final_title || item.title }}</h2>
      <div class="mt-2 flex flex-wrap items-center gap-1.5 text-xs">
        <span class="rounded-md px-2 py-1" :class="states[item.status]?.color">
          {{ states[item.status]?.label || item.status }}
        </span>
        <span v-if="item.packed_path && item.status !== 'packed'" class="rounded-md bg-amber-50 px-2 py-1 text-amber-800"
              :title="item.packed_path">待重打</span>
        <span v-if="item.is_special" class="rounded-md bg-violet-50 px-2 py-1 text-violet-800">特典</span>
        <span class="text-slate-600">{{ [item.category, item.language].filter(Boolean).join(' · ') }}</span>
      </div>
      <div v-if="!item.source_exists || (!item.has_token && item.source_path)" class="mt-2 rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-900">
        <p v-if="!item.source_path && item.packed_path">未关联下载源。请保留原 CBZ，核实归属后可用它重新打包。</p>
        <p v-else-if="!item.source_exists">源目录不存在或无法访问。<template v-if="item.packed_path">请保留上次打包的 CBZ。</template></p>
        <p v-if="!item.has_token && item.source_path">缺少 EhViewer 元数据。请在设置中选择含本书下载记录的导出库，再离线扫描。</p>
      </div>
      <div v-if="editing" class="mt-3 grid grid-cols-3 gap-2 text-xs text-slate-600">
        <label v-for="(label, key) in fields" :key="key" :class="{ 'col-span-3': key !== 'category' && key !== 'language' }">
          {{ label }}
          <input v-model="form[key]" :aria-label="label" class="field">
        </label>
        <label>整理状态
          <select v-model="form.status" aria-label="整理状态" class="field">
            <option v-for="(state, key) in states" :key="key" :value="key" :disabled="key === 'packed'">{{ state.label }}</option>
          </select>
        </label>
        <label class="col-span-3">备注
          <textarea v-model="form.notes" aria-label="备注" rows="2" class="field"></textarea>
        </label>
      </div>
      <OrganizeManga v-if="writable" :item="item" :saving="saving" />
      <dl v-else class="metadata">
        <dt>目标分组</dt>
        <dd>{{ item.target_folder && item.target_folder !== '_unknown' ? item.target_folder : '未分组' }}</dd>
      </dl>
      <TagGroups :session="session" primary @search-tag="$emit('searchTag', $event)" />
      <dl class="metadata">
        <template v-if="!editing">
          <template v-if="item.title && item.final_title && item.final_title !== item.title"><dt>原标题</dt><dd>{{ item.title }}</dd></template>
          <template v-if="item.title_japanese"><dt>日文标题</dt><dd>{{ item.title_japanese }}</dd></template>
          <template v-if="item.sub_title"><dt>子标题</dt><dd>{{ item.sub_title }}</dd></template>
        </template>
        <dt>系列</dt>
        <dd>
          <template v-for="series in item.series" :key="series.id">
            <SeriesMembership v-if="editing" :session="session" :gid="gid" :series="series" :special="form.is_special" />
            <div v-else>
              {{ series.name }} <span v-if="series.label ?? series.chapter" class="text-slate-600">{{ item.is_special ? '' : 'Ch.' }}{{ series.label ?? series.chapter }}</span>
            </div>
          </template>
          <label v-if="editing && item.series.length" class="mt-2 flex items-center gap-2">
            <input v-model="form.is_special" type="checkbox" aria-label="标记为特典" class="accent-teal-700">
            标记为特典（SP）
          </label>
          <span v-if="!item.series.length" class="text-slate-500">未加入系列</span>
        </dd>
        <template v-if="!editing">
          <dt>备注</dt><dd class="whitespace-pre-wrap" :class="{ 'text-slate-500': !item.notes }">{{ item.notes || '暂无备注' }}</dd>
        </template>
      </dl>
      <TagGroups :session="session" @search-tag="$emit('searchTag', $event)" />
      <TagEditor v-if="editing" :session="session" />
      <dl class="metadata border-t border-slate-200 pt-3 text-xs leading-5">
        <dt>源目录</dt>
        <dd class="select-text">{{ item.source_path || '未记录' }}</dd>
        <dt>入库路径</dt>
        <dd class="select-text">
          <p v-if="item.packed_path && item.status !== 'packed'" class="text-amber-800">上次打包位置，待重打</p>
          {{ item.packed_path || '尚未入库' }}
          <RemoveArchive v-if="writable && item.packed_path" :gid="gid" :saving="saving || savingChapter" />
          <template v-if="!item.packed_path && item.final_title">
            <p>按标题复制 · {{ item.final_title }}.cbz</p>
            <button class="link" title="仅复制标题加扩展名，实际打包按系列和章节命名" @click="copyName(item.final_title)">复制文件名</button>
            <span class="text-xs text-slate-600" role="status">{{ copied }}</span>
          </template>
        </dd>
      </dl>
    </div>
    <footer v-if="item && writable" class="flex max-h-[36%] shrink-0 flex-wrap items-center justify-end gap-2 overflow-auto border-t border-slate-200 px-3 py-2">
      <span v-if="feedback || (hasDraft && !saving)" role="status"
            class="mr-auto text-xs text-slate-600 wrap-anywhere">{{ feedback }} {{ dirty && !saving ? '有未保存修改' : '' }}
        <span v-if="hasChapterDraft" class="text-amber-800">章节编号待更新</span>
        <span v-if="tagInputs.size" class="text-amber-800">标签尚未添加</span>
      </span>
      <FetchTagsButton :gids="[gid]" :disabled="saving" />
      <PackButton :item="item" :saving="saving" />
      <button v-if="!editing" class="primary shrink-0" :disabled="!canSave"
              :title="!canSave ? '写入已暂停，任务结束后可编辑' : undefined"
              @click="feedback = ''; editing = true">
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true">
          <path d="M15 5l4 4M4 20l4.5-1L21 6.5a2.83 2.83 0 0 0-4-4L5 15z"/>
        </svg>
        编辑
      </button>
      <template v-else>
        <button class="shrink-0 text-slate-600 hover:bg-slate-50" :disabled="saving"
                :title="hasDraft ? '仅放弃未保存的修改，已更新的章节和标签来源会保留' : undefined"
                @click="discard">{{ hasDraft ? '放弃修改' : '返回浏览' }}</button>
        <button class="primary shrink-0" :disabled="!canSave || !dirty" @click="save()">{{ saving ? '保存中…' : '保存修改' }}</button>
      </template>
    </footer>
  </aside>
</template>

<style scoped>
header button, button.link {
  flex-shrink: 0;
  gap: 0.25rem;
  padding: 0.3rem 0.45rem;
  font-size: 0.8125rem;
  color: var(--color-slate-600);
}
button.link {
  color: var(--color-teal-800);
}
button.close:hover { background: var(--color-slate-100); }
button.link:hover { background: var(--color-teal-50); }
aside { container-type: inline-size; }
@container (width < 530px) {
  .shortcuts { order: 1; flex-basis: 100%; }
}
@container (width < 445px) {
  footer :deep(button) { padding-inline: 0.55rem; font-size: 0.8125rem; }
  footer > span { order: 1; flex-basis: 100%; }
}
@container (width < 350px) {
  footer { padding-inline: 0.5rem; gap: 0.25rem; }
  footer :deep(button) { padding-inline: 0.375rem; }
}
.field {
  display: block;
  width: 100%;
  margin-top: 0.25rem;
  border: 1px solid var(--color-slate-300);
  border-radius: 0.5rem;
  padding: 0.35rem 0.5rem;
  color: var(--color-slate-800);
  font-size: 0.875rem;
  line-height: 1.25rem;
  outline-color: var(--color-teal-700);
}
.metadata {
  margin-top: 0.875rem;
  display: grid;
  grid-template-columns: 4rem minmax(0, 1fr);
  gap: 0.5rem;
}
.metadata dt {
  font-size: 0.75rem;
  color: var(--color-slate-500);
}
</style>
