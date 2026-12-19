<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { openLibrary, type Page } from './library'
import LibraryBrowser from './LibraryBrowser.vue'
import TaskBar from './TaskBar.vue'
import FetchTagsButton from './FetchTagsButton.vue'
import { provideTasks } from './tasks'
import { startDeepScan, startPackAll, startScan, startTargetScan } from './taskApi'
import Settings from './Settings.vue'
import { resume } from './settings'

const browser = ref<InstanceType<typeof LibraryBrowser>>()
const { start, running, restoreTasks } = provideTasks(() => browser.value?.refresh())
const generation = ref(0)
const settings = ref(false)
const confirmPack = ref(false)
const deepScanDialog = ref<HTMLDialogElement>()
const page = ref<Page>()
const busy = ref(false)
const error = ref('')

function opened(result: Page) {
  generation.value++
  restoreTasks(!!result.writable)
  page.value = result
  settings.value = false
  error.value = ''
}

onMounted(() => load(true))

async function load(restore = false) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const result = await (restore ? resume() : openLibrary())
    if (result) opened(result)
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法读取整理库，请重新选择。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main :inert="settings || confirmPack" class="flex h-screen flex-col" :aria-busy="busy">
    <header class="flex items-center gap-2 min-[960px]:gap-3 border-b border-slate-200 bg-white px-7 py-4 [@media(max-height:640px)]:py-2"
            :class="{ 'max-[1160px]:[&_button]:px-2! max-[880px]:[&_button]:text-[13px]!': page?.writable }">
      <svg class="size-8 shrink-0 rounded-lg bg-teal-700 p-1.5 text-white" viewBox="0 0 24 24"
           fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" aria-hidden="true">
        <path d="M4 4v16M9 4v16M14 5l6 14M3 15h7" />
      </svg>
      <span :class="{ 'max-[1080px]:hidden': page?.writable }" class="shrink-0 text-lg font-semibold tracking-tight">EHV Organizer</span>
      <span v-if="page" class="ml-2 truncate border-l border-slate-200 pl-5 text-sm text-slate-500" :title="page.name">
        {{ page.name }}
      </span>
      <span v-if="page" class="ml-auto shrink-0 rounded-md bg-teal-50 px-2 py-1 text-xs font-medium text-teal-800">
        {{ !page.writable ? '只读模式' : running ? '工作库 · 暂停写入' : '工作库 · 可写' }}
      </span>
      <button v-if="page?.writable" class="primary shrink-0" :disabled="busy || running"
              title="同步下载记录，核对路径和元数据。同一书库中已入库的作品跳过逐页校验。" @click="start(startScan)">离线扫描</button>
      <button v-if="page?.writable" class="secondary shrink-0" :disabled="busy || running" aria-haspopup="dialog"
              title="执行离线扫描并逐页校验 CBZ 图片，耗时较长" @click="deepScanDialog?.showModal()">深度校验</button>
      <button v-if="page?.writable" class="secondary shrink-0" :disabled="busy || running"
              title="从书库中的 CBZ 恢复或补录作品，只更新工作库，无需下载源或导出库" @click="start(startTargetScan)">扫描目标书库</button>
      <FetchTagsButton v-if="page?.writable" :disabled="busy" />
      <button v-if="page?.writable" class="secondary shrink-0" :disabled="busy || running" @click="confirmPack = true">全库打包</button>
      <button v-if="page" class="secondary shrink-0" :disabled="busy || running" @click="load()">只读打开…</button>
      <button class="secondary shrink-0" :class="{ 'ml-auto': !page }" :disabled="busy || running" @click="settings = true">设置</button>
    </header>

    <TaskBar @connected="browser?.refresh()" />
    <p v-if="error" role="alert" class="bg-rose-50 px-7 py-3 text-center text-sm text-rose-800">{{ error }}</p>
    <LibraryBrowser v-if="page" ref="browser" :key="generation" :initial="page" />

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
        只读查看旧版整理库，或在设置中创建可写工作库。<br>
        浏览时不会修改数据库、扫描下载目录或写入书库。
      </p>
      <div class="mt-7 flex gap-3">
        <button class="secondary px-6 py-3" :disabled="busy || running" @click="load()">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
            <path d="M3 18V5a1 1 0 0 1 1-1h6l3 3h7a1 1 0 0 1 1 1v3M3 19l3-8h16l-3 8z" stroke-linejoin="round" />
          </svg>
          {{ busy ? '正在打开…' : '只读打开…' }}
        </button>
        <button class="primary px-6 py-3" :disabled="busy || running" @click="settings = true">新建或导入工作库</button>
      </div>
    </section>
  </main>
  <section v-if="confirmPack" role="dialog" aria-modal="true" aria-labelledby="pack-heading"
           class="fixed inset-0 z-40 grid place-items-center bg-slate-950/30 p-5" @keydown.esc="confirmPack = false">
    <div class="w-full max-w-md rounded-2xl bg-white p-6 shadow-xl">
      <h2 id="pack-heading" class="text-xl font-semibold">全库打包</h2>
      <p class="my-4 text-sm leading-6 text-slate-600">
        按已保存的整理信息打包全部已分组漫画。已入库且路径和元数据核验通过的作品会自动跳过。
      </p>
      <div class="flex justify-end gap-3">
        <button class="secondary" @click="confirmPack = false">取消</button>
        <button class="primary" :disabled="running" @click="confirmPack = false; start(startPackAll)">开始打包</button>
      </div>
    </div>
  </section>
  <Settings v-if="settings" :writable="!!page?.writable" @opened="opened" @synced="browser?.refresh()"
            @saved="settings = false; browser?.refresh()" @cancel="settings = false" />
  <dialog v-if="page?.writable" ref="deepScanDialog" aria-labelledby="deep-scan-heading" aria-describedby="deep-scan-description"
          class="m-auto w-full max-w-md rounded-2xl bg-white p-6 text-slate-800 shadow-xl backdrop:bg-slate-950/30">
    <h2 id="deep-scan-heading" class="text-xl font-semibold">深度校验</h2>
    <div id="deep-scan-description" class="my-4 space-y-2 text-sm leading-6 text-slate-600">
      <p>本次会执行离线扫描，同步下载记录并核对 CBZ，还会逐页校验图片的 CRC。耗时较长，期间可继续浏览。</p>
      <p>发现损坏的 CBZ 时，会在工作库中将对应作品标记为待重打，不会修改下载源或 CBZ 文件。</p>
    </div>
    <div class="flex justify-end gap-3">
      <button class="secondary" autofocus @click="deepScanDialog?.close()">取消</button>
      <button class="primary" :disabled="busy || running" @click="deepScanDialog?.close(); start(startDeepScan)">开始校验</button>
    </div>
  </dialog>
</template>
