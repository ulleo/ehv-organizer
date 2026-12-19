<script setup lang="ts">
import { nextTick, onMounted, ref, shallowRef } from 'vue'
import { openLibrary, type Page } from './library'
import LibraryBrowser from './LibraryBrowser.vue'
import TaskBar from './TaskBar.vue'
import LibraryTools from './LibraryTools.vue'
import UiIcon from './UiIcon.vue'
import { provideTasks } from './tasks'
import { startDeepScan, startPackAll, startScan, startTargetScan } from './taskApi'
import Settings from './Settings.vue'
import { resume } from './settings'

const browser = ref<InstanceType<typeof LibraryBrowser>>()
const { start, running, restoreTasks } = provideTasks(() => browser.value?.refresh())
const generation = ref(0)
const settings = ref(false)
const confirmations = {
  pack: {
    title: '全库打包',
    label: '开始打包',
    details: ['按已保存的整理信息打包全部已分组漫画，不受当前筛选影响。已入库且路径和元数据核验通过的作品会自动跳过。'],
    launch: () => startPackAll(),
  },
  verify: {
    title: '深度校验',
    label: '开始校验',
    details: [
      '本次会执行离线扫描，同步下载记录并核对 CBZ，还会逐页校验图片的 CRC。耗时较长，期间可继续浏览。',
      '发现损坏的 CBZ 时，会在工作库中将对应作品标记为待重打，不会修改下载源或 CBZ 文件。',
    ],
    launch: () => startDeepScan(),
  },
}
const confirmTask = shallowRef<typeof confirmations[keyof typeof confirmations]>()
const taskDialog = ref<HTMLDialogElement>()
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

async function askToStart(task: keyof typeof confirmations) {
  confirmTask.value = confirmations[task]
  await nextTick()
  taskDialog.value?.showModal()
}

function startConfirmedTask() {
  if (!confirmTask.value || busy.value || running.value) return
  const { launch } = confirmTask.value
  taskDialog.value?.close()
  start(launch)
}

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
  <main class="flex h-screen flex-col" :aria-busy="busy">
    <header class="app-bar flex shrink-0 items-center gap-3 border-b border-slate-200 bg-white">
      <div class="flex min-w-0 items-center gap-3">
        <div class="grid size-9 shrink-0 place-items-center rounded-[10px] bg-teal-800 shadow-xs">
          <svg class="size-7" viewBox="0 0 28 28" fill="none" aria-hidden="true">
            <rect x="4" y="6" width="5" height="16" rx="1.3" fill="#99f6e4"/>
            <rect x="10.5" y="4" width="5" height="18" rx="1.3" fill="white"/>
            <path d="M12 8h2m-2 10h2M5.5 17h2" stroke="#115e59" stroke-linecap="round"/>
            <rect x="16" y="7" width="5" height="16" rx="1.3" transform="rotate(-15 16 7)" fill="#fcd18b"/>
          </svg>
        </div>
        <span class="shrink-0 text-lg font-semibold tracking-tight" :class="{ 'max-[1030px]:hidden': page }">EHV Organizer</span>
        <div v-if="page" class="min-w-0 min-[1031px]:ml-1 min-[1031px]:border-l min-[1031px]:border-slate-200 min-[1031px]:pl-4">
          <div class="truncate text-sm font-semibold" :title="page.name">{{ page.name }}</div>
          <div class="flex items-center gap-1.5 whitespace-nowrap text-xs text-slate-600">
            <span class="size-1.5 rounded-full" :class="!page.writable ? 'bg-slate-400' : running ? 'bg-amber-500' : 'bg-emerald-600'"></span>
            {{ !page.writable ? '只读模式' : running ? '工作库 · 暂停写入' : '工作库 · 可写' }}
          </div>
        </div>
      </div>
      <div class="ml-auto flex shrink-0 items-center gap-2">
        <template v-if="page?.writable">
          <div role="group" aria-label="扫描" class="flex items-center rounded-lg border border-slate-200">
            <button :disabled="busy || running" class="hover:bg-slate-50"
                    title="扫描 EhViewer 下载源，同步下载记录，核对路径和元数据" @click="start(startScan)">
              <UiIcon name="scan" />离线扫描
            </button>
            <span class="h-4 border-l border-slate-200"></span>
            <button :disabled="busy || running" class="hover:bg-slate-50"
                    title="从书库中的 CBZ 恢复或补录作品，只更新工作库，无需下载源或导出库" @click="start(startTargetScan)">
              <UiIcon name="library" />扫描目标书库
            </button>
          </div>
          <LibraryTools :disabled="busy || running" @verify="askToStart('verify')" @open="load()" />
          <button class="primary" :disabled="busy || running" aria-haspopup="dialog" @click="askToStart('pack')">
            <UiIcon name="box" />全库打包
          </button>
        </template>
        <button v-else-if="page" class="secondary" :disabled="busy || running" @click="load()"><UiIcon name="folder" />只读打开…</button>
        <span v-if="page" class="mx-1 h-5 border-l border-slate-200"></span>
        <button class="hover:bg-slate-100" aria-haspopup="dialog" :disabled="busy || running" @click="settings = true">
          <UiIcon name="settings" />设置
        </button>
      </div>
    </header>

    <TaskBar @connected="browser?.refresh()" />
    <p v-if="error" role="alert" class="max-h-20 overflow-auto bg-rose-50 px-6 py-2 text-center text-sm wrap-anywhere text-rose-800">{{ error }}</p>
    <LibraryBrowser v-if="page" ref="browser" :key="generation" :initial="page" />

    <section v-else class="m-auto flex min-h-0 flex-col items-center overflow-auto px-6 py-6 text-center">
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
        打开或新建工作库，整理 EhViewer 下载的漫画，<br>也可以从已有 CBZ 恢复书库记录。
      </p>
      <div class="mt-7 flex gap-3">
        <button class="secondary px-5! py-2.5!" :disabled="busy || running" @click="load()">
          <UiIcon name="folder" />
          {{ busy ? '正在打开…' : '只读打开…' }}
        </button>
        <button class="primary px-5! py-2.5!" :disabled="busy || running" @click="settings = true">打开、新建或导入工作库</button>
      </div>
    </section>
  </main>
  <Settings v-if="settings" :writable="!!page?.writable" @opened="opened" @synced="browser?.refresh()"
            @saved="settings = false; browser?.refresh()" @cancel="settings = false" />
  <dialog v-if="confirmTask" ref="taskDialog" role="dialog" aria-labelledby="task-heading" aria-describedby="task-description"
          class="m-auto w-full max-w-md rounded-2xl bg-white p-6 text-slate-800 shadow-xl backdrop:bg-slate-950/30"
          @close="confirmTask = undefined">
    <h2 id="task-heading" class="text-xl font-semibold">{{ confirmTask.title }}</h2>
    <div id="task-description" class="my-4 space-y-2 text-sm leading-6 text-slate-600">
      <p v-for="line in confirmTask.details" :key="line">{{ line }}</p>
    </div>
    <div class="flex justify-end gap-3">
      <button class="secondary" autofocus @click="taskDialog?.close()">取消</button>
      <button class="primary" :disabled="busy || running" @click="startConfirmedTask">
        {{ confirmTask.label }}
      </button>
    </div>
  </dialog>
</template>

<style scoped>
.app-bar { padding: 0.8rem var(--gutter); }
@media (max-height: 640px) {
  .app-bar { padding-block: 0.5rem; }
}
@media (max-width: 960px) {
  .app-bar :deep(button) { padding-inline: 0.55rem; font-size: 0.8125rem; }
}
</style>
