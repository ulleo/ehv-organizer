<script setup lang="ts">
import { computed } from 'vue'
import { states } from './status'
import type { TreeNode } from './library'
import { directorySize, type TreeRows } from './tree'
import UiIcon from './UiIcon.vue'

const props = defineProps<{
  node: TreeNode
  selected?: TreeNode
  movable: boolean
  rows: TreeRows
  revealFolders?: boolean
  peek?: boolean
}>()
const emit = defineEmits<{ select: [node: TreeNode] }>()
const expanded = computed(() => props.rows.expanded(props.node))
const visible = computed(() => props.rows.visible(props.node))
const count = computed(() => directorySize(props.node))
const folder = computed(() => !props.node.gid && !props.node.series_id && props.node.name !== '待整理' ? props.node.name : undefined)
const children = computed(() => props.rows.children(props.node, !!props.peek))
</script>

<template>
  <li v-show="visible || (revealFolders && (folder || node.series_id))">
    <button class="branch hover:bg-slate-50" :class="{ 'opacity-60': !visible }"
            :aria-current="selected === node" :aria-expanded="node.children?.length ? expanded : undefined"
            :draggable="movable && !!node.gid" :data-gid="node.gid"
            :data-folder="folder" :data-series="node.series_id"
            :title="node.name" @click="emit('select', node)">
      <UiIcon v-if="!node.gid" name="next" class="size-4 text-slate-500"
              :class="{ 'rotate-90': expanded, invisible: !node.children?.length }" />
      <span v-if="node.series_id" class="shrink-0 text-xs font-medium text-teal-700">系列</span>
      <UiIcon v-else-if="!node.gid" name="folder" class="size-4"
              :class="expanded || selected === node ? 'text-teal-700' : 'text-slate-500'" />
      <span class="min-w-0 truncate text-left" :class="node.gid ? 'grow basis-16' : 'font-semibold'">
        {{ node.name === '_unknown' && !node.gid ? '未分组' : node.name }}
      </span>
      <span v-if="node.gid && rows.matchesGid(node)" class="max-w-full font-mono text-xs text-teal-700 wrap-anywhere">{{ node.gid }}</span>
      <span v-if="node.ambiguous" class="shrink-0 text-xs text-amber-800">多作者</span>
      <span v-if="node.is_special" class="shrink-0 text-xs text-violet-800">特典</span>
      <span v-if="node.status" class="ml-auto shrink-0 rounded-md px-1.5 py-0.5 text-xs" :class="states[node.status]?.color">
        {{ states[node.status]?.label || node.status }}
      </span>
      <span v-if="!node.gid" class="min-w-9 shrink-0 text-right text-xs tabular-nums text-slate-500" :class="{ 'ml-auto': !node.status }">{{ count }} 本</span>
    </button>
    <ul v-if="children?.length" class="ml-3.5 border-l border-slate-200 pl-1">
      <TreeBranch v-for="child in children" :key="child.gid || child.series_id" :node="child"
                  :rows="rows" :reveal-folders="revealFolders"
                  :movable="movable" :selected="selected" @select="emit('select', $event)" />
    </ul>
  </li>
</template>

<style scoped>
button.branch {
  display: flex;
  justify-content: start;
  width: 100%;
  min-height: 2.25rem;
  padding: 0.375rem;
  gap: 0.125rem 0.375rem;
}
button.branch[data-gid] {
  flex-wrap: wrap;
}
button.branch[aria-current="true"] {
  background: var(--color-teal-50);
  color: var(--color-teal-900);
  box-shadow: inset 3px 0 var(--color-teal-700);
}
button.branch[data-drop-target] {
  opacity: 1;
  background: var(--color-teal-50);
  outline: 2px solid var(--color-teal-600);
}
</style>
