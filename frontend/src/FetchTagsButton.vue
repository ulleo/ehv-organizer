<script setup lang="ts">
import { useTasks } from './tasks'
import { startFetchTags } from './taskApi'

const props = defineProps<{ disabled?: boolean; gids?: string[] }>()
const tasks = useTasks()

function fetchTags() {
  tasks?.start(() => startFetchTags(props.gids ?? null))
}
</script>

<template>
  <button v-if="tasks" class="secondary shrink-0" :disabled="disabled || tasks.running.value"
          :title="gids ? '联网刷新标题和标签，保留手动标签' : '联网补全全库无标签作品的标题和标签'"
          @click="fetchTags">
    <slot>{{ gids ? '刷新标签' : '补全标签' }}</slot>
  </button>
</template>
