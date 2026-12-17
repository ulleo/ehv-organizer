<script setup lang="ts">
import { computed } from 'vue'
import type { Page } from './library'

const props = defineProps<{ data: Page; busy: boolean }>()
defineEmits<{ changePage: [page: number] }>()
const pages = computed(() => Math.ceil(props.data.total / props.data.page_size) || 1)
const states = {
  pending: { label: '待整理', color: 'bg-amber-50 text-amber-800' },
  organized: { label: '已整理', color: 'bg-sky-50 text-sky-800' },
  packed: { label: '已入库', color: 'bg-emerald-50 text-emerald-800' },
  error: { label: '有错误', color: 'bg-rose-50 text-rose-800' },
}
const date = new Intl.DateTimeFormat('zh-CN', {
  month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
})

function formatDate(value: string) {
  const time = Date.parse(value)
  return Number.isNaN(time) ? '-' : date.format(time)
}
</script>

<template>
  <section class="flex min-h-0 flex-1 flex-col px-7 py-5">
    <div class="mb-4 flex items-baseline gap-3">
      <h1 class="text-xl font-semibold">漫画列表</h1>
      <span class="text-sm text-slate-500" aria-live="polite">共 {{ data.total }} 条记录</span>
    </div>
    <div class="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm">
      <div class="flex-1 overflow-auto">
        <table class="w-full table-fixed text-left text-sm">
          <thead class="sticky top-0 bg-slate-50 text-xs text-slate-600">
            <tr>
              <th class="w-34">GID</th>
              <th>标题</th>
              <th class="w-30">分类</th>
              <th class="w-24">语言</th>
              <th class="w-24">状态</th>
              <th class="w-32">更新时间 ↓</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="item in data.items" :key="item.gid" class="hover:bg-teal-50/50">
              <td class="font-mono text-xs" :title="item.gid">{{ item.gid }}</td>
              <td>
                <div class="flex items-center gap-2">
                  <span class="truncate font-medium text-slate-900" :title="item.final_title || item.title">
                    {{ item.final_title || item.title }}
                  </span>
                  <span v-if="!item.has_token" class="shrink-0 text-xs text-orange-700" title="缺少 EhViewer 元数据">无EHV</span>
                </div>
              </td>
              <td :title="item.category">{{ item.category || '-' }}</td>
              <td :title="item.language">{{ item.language || '-' }}</td>
              <td>
                <span class="rounded-md px-2 py-1 text-xs" :class="states[item.status]?.color">
                  {{ states[item.status]?.label || item.status }}
                </span>
              </td>
              <td class="tabular-nums">{{ formatDate(item.updated_at) }}</td>
            </tr>
          </tbody>
        </table>
        <p v-if="!data.total" class="pt-24 text-center text-sm text-slate-500">整理库中还没有漫画</p>
      </div>
      <footer class="flex items-center justify-end gap-4 border-t border-slate-200 px-4 py-3">
        <button class="secondary" :disabled="busy || data.page <= 1" @click="$emit('changePage', data.page - 1)">上一页</button>
        <span class="text-sm tabular-nums" aria-live="polite">{{ data.page }} / {{ pages }}</span>
        <button class="secondary" :disabled="busy || data.page >= pages" @click="$emit('changePage', data.page + 1)">下一页</button>
      </footer>
    </div>
  </section>
</template>

<style scoped>
th, td {
  padding: 0.8rem 1rem;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

td {
  color: var(--color-slate-600);
}
</style>
