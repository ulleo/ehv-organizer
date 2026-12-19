<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { states } from './status'
import type { TreeNode } from './library'
import { directorySize } from './tree'

const props = defineProps<{
  node: TreeNode
  selected?: TreeNode
  movable: boolean
  matches?: { visible: ReadonlySet<TreeNode>; gidPath: ReadonlySet<TreeNode> }
  revealFolders?: boolean
  peek?: boolean
  expandPath?: TreeNode[]
}>()
const emit = defineEmits<{ select: [node: TreeNode] }>()
const expansion = ref<'manual' | 'gid'>()
const expanded = computed(() => !!expansion.value)
const count = computed(() => directorySize(props.node))
if (!props.node.gid) {
  watch(() => props.expandPath, path => {
    if (path?.includes(props.node)) expansion.value = 'manual'
  }, { immediate: true })
  // Locating a book makes even a temporary GID expansion permanent.
  watch(() => props.matches?.gidPath.has(props.node), show => {
    if (show && !expanded.value) expansion.value = 'gid'
    if (!show && expansion.value === 'gid') expansion.value = undefined
  }, { immediate: true })
}
const visible = computed(() => !props.matches || props.matches.visible.has(props.node))
const folder = computed(() => !props.node.gid && !props.node.series_id && props.node.name !== '待整理' ? props.node.name : undefined)
// Keep directory instances mounted so clearing the filter restores expansion.
const children = computed(() => {
  if (!expanded.value && props.peek) return props.node.children?.filter(child => child.series_id)
  const matches = props.matches?.visible
  return matches ? props.node.children?.filter(child => !child.gid || matches.has(child)) : props.node.children
})

function select() {
  if (!props.node.gid) expansion.value = expanded.value ? undefined : 'manual'
  emit('select', props.node)
}
</script>

<template>
  <li v-show="visible || (revealFolders && (folder || node.series_id))">
    <button class="branch hover:bg-slate-50" :class="{ 'bg-teal-50 text-teal-900': selected === node, 'opacity-60': !visible }"
            :aria-current="selected === node" :aria-expanded="node.children?.length ? expanded : undefined"
            :draggable="movable && !!node.gid" :data-gid="node.gid"
            :data-folder="folder" :data-series="node.series_id"
            :title="node.name" @click="select">
      <svg v-if="!node.gid" :class="{ 'rotate-90': expanded, invisible: !node.children?.length }" width="16" height="16" viewBox="0 0 16 16" aria-hidden="true"
           class="shrink-0 text-slate-500">
        <path d="M6 4l4 4-4 4" stroke="currentColor" fill="none" stroke-width="1.8" />
      </svg>
      <span v-if="node.series_id" class="shrink-0 text-xs text-teal-700">系列</span>
      <span class="truncate" :class="{ 'font-semibold': !node.gid }">
        {{ node.name === '_unknown' && !node.gid ? '未分组' : node.name }}
      </span>
      <span v-if="node.gid && matches?.gidPath.has(node)" class="shrink-0 font-mono text-xs text-teal-700">{{ node.gid }}</span>
      <span v-if="node.ambiguous" class="shrink-0 text-xs text-amber-800">多作者</span>
      <span v-if="node.is_special" class="shrink-0 text-xs text-violet-800">特典</span>
      <span v-if="node.status" class="ml-auto shrink-0 rounded-md px-2 py-1 text-xs" :class="states[node.status]?.color">
        {{ states[node.status]?.label || node.status }}
      </span>
      <span v-if="!node.gid" class="shrink-0 text-xs tabular-nums text-slate-500" :class="{ 'ml-auto': !node.status }">{{ count }} 本</span>
    </button>
    <ul v-if="(expanded || peek) && children?.length" class="ml-4 border-l border-slate-200 pl-2">
      <TreeBranch v-for="child in children" :key="child.gid || child.series_id" :node="child"
                  :expand-path="expandPath" :matches="matches" :reveal-folders="revealFolders"
                  :movable="movable" :selected="selected" @select="emit('select', $event)" />
    </ul>
  </li>
</template>

<style scoped>
button.branch[data-drop-target] {
  opacity: 1;
  background: var(--color-teal-50);
  outline: 2px solid var(--color-teal-600);
}
button.branch {
  justify-content: start;
  width: 100%;
  padding-inline: 0.625rem;
  min-height: 2.5rem;
}
</style>
