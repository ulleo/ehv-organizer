<script setup lang="ts">
import type { Editor } from './editor'

const props = defineProps<{ session: Editor }>()
const { tags, namespace, name, saving, save, addTag, editTag } = props.session
</script>

<template>
  <section class="mt-4">
    <h3 class="text-xs text-slate-600">标签</h3>
    <div class="mt-2 flex flex-wrap gap-1.5">
      <span v-for="tag in tags" :key="JSON.stringify([tag.namespace, tag.name])"
            class="inline-flex max-w-full items-center rounded-md bg-slate-100 pl-2 text-xs">
        <span>{{ tag.namespace }}:{{ tag.name }} {{ tag.display_name }}</span>
        <button :disabled="saving || !tag.id" :class="tag.origin === 'manual' ? 'text-amber-800' : 'text-slate-600'"
                :aria-label="(tag.origin === 'manual' ? '取消手动 ' : '标为手动 ') + tag.namespace + ':' + tag.name"
                title="点击切换标签来源，手动标签在拉取时保留" @click="save(tag)">
          {{ tag.origin === 'manual' ? '手动' : '自动' }}
        </button>
        <button class="text-slate-600 hover:text-rose-700" :aria-label="'移除 ' + tag.namespace + ':' + tag.name"
                @click="editTag(tag, true)">×</button>
      </span>
      <span v-if="!tags.length" class="text-xs text-slate-500">暂无标签</span>
    </div>
    <form class="mt-2 flex gap-2" @submit.prevent="addTag">
      <input v-model="namespace" placeholder="命名空间" aria-label="命名空间" list="namespaces" class="w-1/3">
      <datalist id="namespaces">
        <option v-for="ns in ['artist','group','cosplayer','language','character','parody','male','female','other','tag']"
                :key="ns" :value="ns"></option>
      </datalist>
      <input v-model="name" placeholder="标签名称" aria-label="标签名称" class="min-w-0 flex-1">
      <button class="secondary shrink-0" type="submit">添加</button>
    </form>
  </section>
</template>

<style scoped>
span button {
  padding: 0.4rem;
  font-size: 0.75rem;
  flex-shrink: 0;
}
input {
  border: 1px solid var(--color-slate-300);
  border-radius: 0.5rem;
  padding: 0.4rem;
  outline-color: var(--color-teal-700);
}
</style>
