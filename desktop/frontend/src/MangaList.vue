<script setup lang="ts">
import { computed } from 'vue'
import { states } from './status'
import type { Page } from './library'

const props = defineProps<{ data: Page; busy: boolean; selected?: string }>()
defineEmits<{ changePage: [page: number]; select: [gid: string] }>()
const pages = computed(() => Math.ceil(props.data.total / props.data.page_size) || 1)

const date = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
})

function formatDate(value?: string) {
  if (!value) return '-'
  const time = Date.parse(value)
  return Number.isNaN(time) ? '-' : date.format(time)
}
</script>

<template>
  <section aria-label="漫画列表" :aria-busy="busy" class="flex min-w-0 flex-1 @container flex-col">
    <div class="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm">
      <div class="flex-1 overflow-auto">
        <table class="w-full table-fixed text-left text-sm">
          <thead class="sticky top-0 bg-slate-50 text-xs text-slate-600">
            <tr>
              <th class="w-28">GID</th>
              <th>标题</th>
              <th class="w-24">分类</th>
              <th class="w-24">语言</th>
              <th class="w-24">状态</th>
              <th class="w-44" aria-sort="descending" title="首次添加到整理库的时间（本地时间）">添加时间 ↓</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="item in data.items" :key="item.gid" class="hover:bg-teal-50/50"
                :class="{ 'bg-teal-50': selected === item.gid, 'cursor-pointer': !busy }"
                @click="!busy && $emit('select', item.gid)">
              <td class="font-mono text-xs" :title="item.gid">{{ item.gid }}</td>
              <td>
                <div class="flex items-center gap-2">
                  <button class="title" :disabled="busy" :title="item.final_title || item.title" :aria-pressed="selected === item.gid">
                    <span class="truncate">{{ item.final_title || item.title || item.gid }}</span>
                  </button>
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
              <td class="tabular-nums">{{ formatDate(item.created_at) }}</td>
            </tr>
          </tbody>
        </table>
        <p v-if="!data.total" class="pt-24 text-center text-sm text-slate-500">{{ data.stats.total ? '没有匹配的漫画' : '整理库中还没有漫画' }}</p>
      </div>
      <footer class="flex items-center justify-end gap-2 border-t border-slate-200 px-4 py-3">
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
button.title {
  color: var(--color-teal-800);
  padding: 0.2rem;
  min-width: 0;
}
button.title:hover { text-decoration: underline; }
@container (width < 760px) {
  :is(th, td):is(:nth-child(3), :nth-child(4), :nth-child(6)) { display: none; }
}
@container (width < 480px) {
  :is(th, td):first-child { display: none; }
}
</style>
