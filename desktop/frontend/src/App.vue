<script setup lang="ts">
import { ref } from 'vue'
import { listManga, openLibrary, type Page } from './library'
import MangaList from './MangaList.vue'

const page = ref<Page>()
const busy = ref(false)
const error = ref('')

async function load(number?: number) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const result = await (number === undefined ? openLibrary() : listManga(number))
    if (result) page.value = result
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法读取整理库，请重新选择。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main class="flex h-screen flex-col" :aria-busy="busy">
    <header class="flex items-center gap-3 border-b border-slate-200 bg-white px-7 py-4">
      <svg class="size-8 shrink-0 rounded-lg bg-teal-700 p-1.5 text-white" viewBox="0 0 24 24"
           fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" aria-hidden="true">
        <path d="M4 4v16M9 4v16M14 5l6 14M3 15h7" />
      </svg>
      <span class="shrink-0 text-lg font-semibold tracking-tight">EHV Organizer</span>
      <span v-if="page" class="ml-2 truncate border-l border-slate-200 pl-5 text-sm text-slate-500" :title="page.name">
        {{ page.name }}
      </span>
      <span class="ml-auto shrink-0 rounded-md bg-teal-50 px-2 py-1 text-xs font-medium text-teal-800">只读模式</span>
      <button v-if="page" class="secondary shrink-0" :disabled="busy" @click="load()">切换整理库</button>
    </header>

    <p v-if="error" role="alert" class="bg-rose-50 px-7 py-3 text-center text-sm text-rose-800">{{ error }}</p>
    <MangaList v-if="page" :key="page.page" :data="page" :busy="busy" @change-page="load" />

    <section v-else class="m-auto flex flex-col items-center pb-12 text-center">
      <svg aria-hidden="true" width="208" height="128" viewBox="0 0 208 128">
        <circle cx="104" cy="63" r="62" fill="#ddf2ee" />
        <g stroke="#134e4a" stroke-width="2.5" stroke-linejoin="round">
          <rect x="48" y="37" width="22" height="62" rx="3" fill="#5bc7b4" />
          <rect x="70" y="20" width="27" height="79" rx="3" fill="#fff" />
          <rect x="97" y="32" width="19" height="67" rx="3" fill="#0f766e" />
          <g transform="rotate(-19 118 38)">
            <rect x="118" y="38" width="23" height="64" rx="3" fill="#ffc572" />
            <path d="M118 48h23m-23 44h23" />
          </g>
          <path d="M48 48h22M48 86h22M70 32h27M70 86h27M84 42v22M24 99h160" />
          <path stroke="white" d="M107 43v17M107 80v7" />
        </g>
      </svg>
      <h1 class="mt-5 text-2xl font-semibold">打开整理库</h1>
      <p class="mt-3 text-sm leading-6 text-slate-600">
        选择旧版使用的 SQLite 数据库（如 organizer.db）。<br>
        浏览时不会修改数据库、扫描下载目录或写入书库。
      </p>
      <button class="primary mt-7 px-6 py-3" :disabled="busy" @click="load()">
        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
          <path d="M3 18V5a1 1 0 0 1 1-1h6l3 3h7a1 1 0 0 1 1 1v3M3 19l3-8h16l-3 8z" stroke-linejoin="round" />
        </svg>
        {{ busy ? '正在打开…' : '选择整理库' }}
      </button>
    </section>
  </main>
</template>
