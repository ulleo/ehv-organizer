<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import type { PackProgress } from './taskApi'

const props = defineProps<{ pack: PackProgress; total: number }>()
const stages = {
  checking: '核对已有文件',
  writing: '写入临时包',
  syncing: '同步到磁盘',
  publishing: '提交入库',
}

const numbers = new Intl.NumberFormat('zh-CN')
const processed = computed(() => props.pack.success + props.pack.skipped + props.pack.failed)
const percent = computed(() => Math.min(99.9, props.pack.fraction * 100))

// Keep the elapsed clock running during a long disk flush without polling Go.
let received = performance.now()
const silent = ref(0)
watch(() => props.pack.elapsed_ms, () => {
  received = performance.now()
  silent.value = 0
})
const clock = setInterval(() => { silent.value = performance.now() - received }, 1000)
onUnmounted(() => clearInterval(clock))
const seconds = computed(() => Math.floor((props.pack.elapsed_ms + silent.value) / 1000))
const speed = computed(() => {
  const rate = props.pack.rate
  if (rate <= 0 || silent.value > 5000) return '—'
  return rate >= 1e6 ? (rate / 1e6).toFixed(1) + ' MB/s' : Math.round(rate / 1000) + ' KB/s'
})
const remaining = computed(() => {
  const { fraction, elapsed_ms } = props.pack
  if (fraction <= 0 || elapsed_ms < 3000 || processed.value === 0) return '估算中'
  const estimate = elapsed_ms * (1 - fraction) / fraction
  return duration(Math.max(1, Math.ceil((estimate - silent.value) / 1000)))
})

function duration(seconds: number) {
  const parts = [Math.floor(seconds / 60) % 60, seconds % 60]
  if (seconds >= 3600) parts.unshift(Math.floor(seconds / 3600))
  return parts.map(x => String(x).padStart(2, '0')).join(':')
}
</script>

<template>
  <div class="space-y-2 py-0.5 tabular-nums">
    <div class="flex items-center gap-3">
      <span class="font-semibold text-slate-800">{{ pack.all ? '全库打包' : '批量打包' }}</span>
      <span class="font-semibold text-teal-700">{{ percent.toFixed(1) }}%</span>
      <span class="flex items-center gap-1.5 border-l border-slate-200 pl-3 text-sm text-teal-800">
        <svg aria-hidden="true" viewBox="0 0 20 20" class="size-3.5 motion-safe:animate-spin" fill="none" stroke="currentColor" stroke-width="2.5">
          <circle cx="10" cy="10" r="8" opacity=".18" />
          <path d="M10 2a8 8 0 0 1 8 8" stroke-linecap="round" />
        </svg>
        <span role="status">{{ stages[pack.stage] }}</span>
        <span v-if="pack.group_size > 1" class="text-xs">本组 {{ pack.group_done }} / {{ pack.group_size }}</span>
      </span>
      <span class="ml-auto text-slate-600">已处理 {{ numbers.format(processed) }} / {{ numbers.format(total) }} 本</span>
    </div>
    <div role="progressbar" aria-label="打包进度" aria-valuemin="0" aria-valuemax="100" :aria-valuenow="Number(percent.toFixed(1))"
         class="h-1.5 overflow-hidden rounded-full bg-slate-100">
      <div class="h-full origin-left rounded-full bg-teal-600 motion-safe:transition-transform motion-safe:duration-150 motion-safe:ease-linear"
           :style="{ transform: `scaleX(${percent / 100})` }"></div>
    </div>
    <div class="flex items-center justify-between gap-3 text-xs text-slate-500">
      <div class="flex gap-3">
        <span>已入库 <b class="font-medium text-teal-700">{{ numbers.format(pack.success) }}</b></span>
        <span v-if="pack.skipped">跳过 {{ numbers.format(pack.skipped) }}</span>
        <span v-if="pack.failed" class="text-rose-700">失败 {{ numbers.format(pack.failed) }}</span>
      </div>
      <div class="flex gap-4">
        <span>写入 {{ speed }}</span>
        <span>已用 {{ duration(seconds) }}</span>
        <span>预计剩余 {{ remaining }}</span>
        <span class="hidden border-l border-slate-200 pl-4 min-[1040px]:inline">退出前会等待任务完成</span>
      </div>
    </div>
  </div>
</template>
