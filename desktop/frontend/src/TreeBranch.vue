<script setup lang="ts">
import { ref } from 'vue'
import { states } from './status'
import type { TreeNode } from './library'

const props = defineProps<{ node: TreeNode; selected?: TreeNode; movable: boolean }>()
const emit = defineEmits<{ select: [node: TreeNode] }>()
const expanded = ref(false)

function select() {
  if (!props.node.gid) expanded.value = !expanded.value
  emit('select', props.node)
}
</script>

<template>
  <li>
    <button class="branch hover:bg-slate-50" :class="{ 'bg-teal-50 text-teal-900': selected === node }"
            :aria-current="selected === node" :aria-expanded="node.children?.length ? expanded : undefined"
            :draggable="movable && !!node.gid" :data-gid="node.gid"
            :data-folder="!node.gid && !node.series_id && node.name !== '待整理' ? node.name : undefined"
            :title="node.name" @click="select">
      <svg v-if="!node.gid" :class="{ 'rotate-90': expanded, invisible: !node.children?.length }" width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"
           class="shrink-0 text-slate-500">
        <path d="M6 4l4 4-4 4" stroke="currentColor" fill="none" stroke-width="1.8" />
      </svg>
      <span v-if="node.series_id" class="shrink-0 text-xs text-teal-700">系列</span>
      <span class="truncate" :class="{ 'font-semibold': !node.gid }">
        {{ node.name === '_unknown' && !node.gid ? '未分组' : node.name }}
      </span>
      <span v-if="node.ambiguous" class="shrink-0 text-xs text-amber-800">多作者</span>
      <span v-if="node.is_special" class="shrink-0 text-xs text-violet-800">特典</span>
      <span v-if="node.status" class="ml-auto shrink-0 rounded-md px-2 py-1 text-xs" :class="states[node.status]?.color">
        {{ states[node.status]?.label || node.status }}
      </span>
    </button>
    <ul v-if="expanded && node.children?.length" class="ml-4 border-l border-slate-200 pl-2">
      <TreeBranch v-for="child in node.children" :key="child.gid || child.series_id" :node="child"
                  :movable="movable" :selected="selected" @select="emit('select', $event)" />
    </ul>
  </li>
</template>

<style scoped>
button.branch {
  justify-content: start;
  width: 100%;
  padding-inline: 0.625rem;
  min-height: 2.5rem;
}
</style>
