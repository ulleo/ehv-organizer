<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { reveal, revealPacked } from './settings'
import { useLibraryViews } from './editor'
import SeriesMembership from './SeriesMembership.vue'
import TagEditor from './TagEditor.vue'
import OrganizeManga from './OrganizeManga.vue'
import PackButton from './PackButton.vue'
import FetchTagsButton from './FetchTagsButton.vue'
import { states } from './status'

const props = defineProps<{ gid: string }>()
defineEmits<{ close: [] }>()
const { writable, editor } = useLibraryViews()
const session = editor(props.gid)
const { item, form, load, error, saving, save, dirty, feedback } = session
const fields = {
  title: '原标题', title_japanese: '日文标题', final_title: '整理后标题',
  sub_title: '子标题', category: '分类', language: '语言',
}

const directoryError = ref('')
async function openDirectory(source?: string) {
  directoryError.value = ''
  try {
    if (source !== undefined) await reveal(source)
    else await revealPacked(props.gid)
  } catch (cause) {
    directoryError.value = cause instanceof Error ? cause.message : '无法打开目录，请核对路径。'
  }
}

onMounted(load)
</script>

<template>
  <aside aria-label="漫画详情" class="flex min-w-0 flex-col overflow-hidden rounded-xl border border-slate-200 bg-white text-sm shadow-sm">
    <header class="flex items-center justify-between border-b border-slate-100 px-5 py-2">
      <span class="font-mono text-xs text-slate-600">{{ gid }}</span>
      <button class="text-teal-800 hover:bg-teal-50" @click="$emit('close')">关闭详情</button>
    </header>
    <div v-if="error" role="alert" class="p-5 text-rose-800">{{ error }} <button class="secondary" @click="load">重试</button></div>
    <p v-if="!item && !error" class="p-5 text-slate-500" role="status">正在加载详情…</p>
    <div v-if="item && form" class="overflow-auto p-5 leading-6 wrap-anywhere">
      <h2 class="text-lg font-semibold">{{ item.final_title || item.title }}</h2>
      <div class="mt-2 flex flex-wrap items-center gap-2 text-xs">
        <span class="rounded-md px-2 py-1" :class="states[item.status]?.color">
          {{ states[item.status]?.label || item.status }}
        </span>
        <span v-if="item.is_special" class="rounded-md bg-violet-50 px-2 py-1 text-violet-800">特典</span>
        <span class="text-slate-600">{{ [item.category, item.language].filter(Boolean).join(' · ') }}</span>
      </div>
      <div v-if="!item.source_exists || !item.has_token" class="mt-4 rounded-lg bg-amber-50 px-3 py-2 text-xs leading-5 text-amber-900">
        <p v-if="!item.source_exists">源目录不存在或无法访问</p>
        <p v-if="!item.has_token">缺少 EhViewer 元数据</p>
      </div>
      <OrganizeManga v-if="writable" :item="item" :saving="saving" />
      <div v-if="writable" class="mt-4 grid grid-cols-2 gap-x-3 gap-y-2 text-xs text-slate-600">
        <label v-for="(label, key) in fields" :key="key" :class="{ 'col-span-2': key !== 'category' && key !== 'language' }">
          {{ label }}
          <input v-model="form[key]" :aria-label="label" class="field">
        </label>
        <label>整理状态
          <select v-model="form.status" aria-label="整理状态" class="field">
            <option v-for="(state, key) in states" :key="key" :value="key" :disabled="key === 'packed'">{{ state.label }}</option>
          </select>
        </label>
        <label class="col-span-2">备注
          <textarea v-model="form.notes" aria-label="备注" rows="2" class="field"></textarea>
        </label>
      </div>
      <dl>
        <template v-if="!writable">
        <dt>原标题</dt><dd>{{ item.title }}</dd>
        <template v-if="item.title_japanese"><dt>日文标题</dt><dd>{{ item.title_japanese }}</dd></template>
        <template v-if="item.sub_title"><dt>子标题</dt><dd>{{ item.sub_title }}</dd></template>
        </template>
        <dt>系列</dt>
        <dd>
          <template v-for="series in item.series" :key="series.id">
            <SeriesMembership v-if="writable" :gid="gid" :series="series" :special="form.is_special" />
            <div v-else>
              {{ series.name }} <span v-if="series.label ?? series.chapter" class="text-slate-600">{{ item.is_special ? '' : 'Ch.' }}{{ series.label ?? series.chapter }}</span>
            </div>
          </template>
          <label v-if="writable && item.series.length" class="mt-2 flex items-center gap-2">
            <input v-model="form.is_special" type="checkbox" aria-label="标记为特典" class="accent-teal-700">
            标记为特典
          </label>
          <span v-if="!item.series.length">未加入系列</span>
        </dd>
        <template v-if="!writable">
        <dt>标签</dt>
        <dd class="flex flex-wrap gap-1.5">
          <span v-for="tag in item.tags" :key="tag.id" class="rounded-md bg-slate-100 px-2 py-1 text-xs">
            {{ tag.namespace }}:{{ tag.name }} <span v-if="tag.display_name">{{ tag.display_name }}</span>
            <span v-if="tag.origin === 'manual'" class="ml-1 text-amber-800">手动</span>
          </span>
          <span v-if="!item.tags.length">暂无标签</span>
        </dd>
        <dt>备注</dt><dd class="whitespace-pre-wrap">{{ item.notes || '暂无备注' }}</dd>
        </template>
      </dl>
      <TagEditor v-if="writable" :session="session" />
      <dl class="border-t border-slate-100 pt-4">
        <dt>源目录</dt>
        <dd>
          {{ item.source_path || '未记录' }}
          <button v-if="item.source_path" class="text-teal-800" aria-label="打开源目录"
                  :disabled="!item.source_exists" @click="openDirectory(item.source_path)">打开</button>
        </dd>
        <template v-if="!writable"><dt>目标分组</dt><dd>{{ item.target_folder && item.target_folder !== '_unknown' ? item.target_folder : '未分组' }}</dd></template>
        <dt>入库路径</dt>
        <dd>
          <p v-if="item.packed_path && item.status !== 'packed'" class="text-amber-800">上次打包位置，待重打</p>
          {{ item.packed_path || '尚未入库' }}
          <button v-if="item.packed_path" class="text-teal-800" aria-label="打开目标目录"
                  @click="openDirectory()">打开</button>
        </dd>
      </dl>
      <p v-if="directoryError" role="alert" class="text-rose-800">{{ directoryError }}</p>
    </div>
    <footer v-if="item && writable" class="flex flex-wrap items-center gap-2 border-t border-slate-100 px-5 py-3">
      <span role="status" class="mr-auto text-xs text-slate-600">{{ feedback }} {{ dirty && !saving ? '有未保存修改' : '' }}</span>
      <FetchTagsButton :gids="[gid]" :disabled="saving" />
      <PackButton :item="item" :saving="saving" />
      <button class="primary shrink-0" :disabled="saving || !dirty" @click="save()">{{ saving ? '保存中…' : '保存修改' }}</button>
    </footer>
  </aside>
</template>

<style scoped>
.field {
  display: block;
  width: 100%;
  border: 1px solid var(--color-slate-300);
  border-radius: 0.5rem;
  padding: 0.4rem 0.6rem;
  color: var(--color-slate-800);
  font-size: 0.875rem;
  outline-color: var(--color-teal-700);
}
dl {
  margin-top: 1rem;
  display: grid;
  grid-template-columns: 4rem minmax(0, 1fr);
  gap: 0.65rem;
}
dt {
  color: var(--color-slate-500);
}
</style>
