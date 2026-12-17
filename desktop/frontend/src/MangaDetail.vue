<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getDetail, type Detail } from './library'
import { states } from './status'

const props = defineProps<{ gid: string }>()
defineEmits<{ close: [] }>()
const item = ref<Detail>()
const error = ref('')

async function load() {
  error.value = ''
  try {
    item.value = await getDetail(props.gid)
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法加载详情。'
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
    <p v-else-if="!item" class="p-5 text-slate-500" role="status">正在加载详情…</p>
    <div v-else class="overflow-auto p-5 leading-6 wrap-anywhere">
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
      <dl>
        <dt>原标题</dt><dd>{{ item.title }}</dd>
        <template v-if="item.title_japanese"><dt>日文标题</dt><dd>{{ item.title_japanese }}</dd></template>
        <template v-if="item.sub_title"><dt>子标题</dt><dd>{{ item.sub_title }}</dd></template>
        <dt>系列</dt>
        <dd>
          <div v-for="series in item.series" :key="series.id">
            {{ series.name }} <span v-if="series.chapter" class="text-slate-600">{{ item.is_special ? 'SP' : 'Ch.' }}{{ series.chapter }}</span>
          </div>
          <span v-if="!item.series.length">未加入系列</span>
        </dd>
        <dt>标签</dt>
        <dd class="flex flex-wrap gap-1.5">
          <span v-for="tag in item.tags" :key="tag.id" class="rounded-md bg-slate-100 px-2 py-1 text-xs">
            {{ tag.namespace }}:{{ tag.name }} <span v-if="tag.display_name">{{ tag.display_name }}</span>
            <span v-if="tag.origin === 'manual'" class="ml-1 text-amber-800">手动</span>
          </span>
          <span v-if="!item.tags.length">暂无标签</span>
        </dd>
        <dt>备注</dt><dd class="whitespace-pre-wrap">{{ item.notes || '暂无备注' }}</dd>
      </dl>
      <dl class="border-t border-slate-100 pt-4">
        <dt>源目录</dt><dd>{{ item.source_path || '未记录' }}</dd>
        <dt>目标分组</dt><dd>{{ item.target_folder && item.target_folder !== '_unknown' ? item.target_folder : '未分组' }}</dd>
        <dt>入库路径</dt>
        <dd>
          <p v-if="item.packed_path && item.status !== 'packed'" class="text-amber-800">上次打包位置，待重打</p>
          {{ item.packed_path || '尚未入库' }}
        </dd>
      </dl>
    </div>
  </aside>
</template>

<style scoped>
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
