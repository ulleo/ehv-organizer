<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { configure, currentNetwork, currentPaths, preview, reveal, revealLogs, selectPath, syncTags, type NetworkSettings, type Paths, type Setup, type TagSyncResult } from './settings'
import UiIcon from './UiIcon.vue'
import type { Page } from './library'

const props = defineProps<{ writable: boolean }>()
const emit = defineEmits<{ opened: [page: Page]; saved: []; synced: []; cancel: [] }>()
const actions = { open: '打开工作库', create: '新建工作库', import: '从旧库导入' }
const rows = [
  ['ehviewer_download', '下载源', 'directory', 'EhViewer 下载目录（可选）'],
  ['kavita_library', '书库', 'directory', '存放 CBZ，未设置时无法入库'],
  ['ehviewer_database', '导出库', 'file', 'EhViewer 导出文件（可选）'],
  ['translations', '标签翻译', 'file', '翻译文件（可选）'],
] as const

interface Draft {
  setup: Setup
  network: { cookie: string; proxy: string; delay: number | '' }
  savedNetwork?: NetworkSettings
}

function blank(mode: Setup['mode']): Draft {
  return {
    setup: { mode, legacy_config: '', legacy_database: '', paths: {
      database: '', ehviewer_download: '', ehviewer_database: '', kavita_library: '', translations: '',
    } },
    network: { cookie: '', proxy: '', delay: mode === 'create' ? 1.5 : '' },
  }
}

const currentDraft = blank('save')
const draft = ref(props.writable ? currentDraft : blank('create'))
const setup = computed(() => draft.value.setup)
const network = computed(() => draft.value.network)
const networkFields = [['cookie', 'Cookie'], ['proxy', '代理地址']] as const
const busy = ref(false)
const error = ref('')
const savedTranslations = ref('')
const syncResult = ref<TagSyncResult>()
const syncing = ref(false)
const current = computed(() => props.writable && setup.value.mode === 'save')
const submitLabel = computed(() => {
  const mode = setup.value.mode
  if (mode === 'save') return '保存设置'
  return mode === 'import' ? '备份并导入' : actions[mode]
})
const canSync = computed(() => current.value && !!savedTranslations.value?.trim()
  && setup.value.paths.translations === savedTranslations.value)

async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try { await action() }
  catch (cause) { error.value = cause instanceof Error ? cause.message : '操作失败，请检查路径后重试。' }
  finally { busy.value = false }
}

function change(mode: Setup['mode']) {
  if (mode === setup.value.mode) return
  draft.value = mode === 'save' ? currentDraft : blank(mode)
  error.value = ''
}

const dialog = ref<HTMLDialogElement>()
onBeforeUnmount(() => dialog.value?.close())
onMounted(() => {
  dialog.value?.showModal()
  if (current.value) run(async () => {
    setup.value.paths = await currentPaths()
    savedTranslations.value = setup.value.paths.translations
  })
})

function showNetwork(event: Event) {
  if (!current.value || draft.value.savedNetwork || !(event.target as HTMLDetailsElement).open) return
  run(async () => {
    const values = await currentNetwork()
    draft.value.savedNetwork = values
    draft.value.network = { ...values }
  })
}

function syncTranslations() {
  if (!canSync.value) return
  run(async () => {
    syncing.value = true
    syncResult.value = undefined
    try {
      const result = await syncTags()
      syncResult.value = result
      if (result.imported || result.updated) emit('synced')
    } finally {
      syncing.value = false
    }
  })
}

function choose(field: keyof Paths | 'legacy_database' | 'legacy_config', kind: string) {
  run(async () => {
    const path = await selectPath(kind)
    if (!path) return
    if (field === 'legacy_config') {
      const target = setup.value.paths.database
      draft.value.setup = await preview(path)
      setup.value.paths.database = target
    } else if (field === 'legacy_database') setup.value.legacy_database = path
    else setup.value.paths[field] = path
  })
}

function submit() {
  run(async () => {
    const request: Setup = { ...setup.value }
    const { savedNetwork } = draft.value
    // Sending even an unchanged Cookie would detach a legacy Cookie file.
    for (const [key] of networkFields) {
      const value = network.value[key].trim()
      if (value !== (savedNetwork?.[key] ?? '').trim()) request[key] = value
    }
    const { delay } = network.value
    if (delay !== '' && delay !== savedNetwork?.delay) request.delay = delay
    const page = await configure(request)
    if (setup.value.mode === 'save') emit('saved')
    else emit('opened', page)
  })
}
</script>

<template>
  <dialog ref="dialog" role="dialog" aria-labelledby="settings-heading" @cancel.prevent="!busy && emit('cancel')"
          class="m-auto w-full max-w-2xl rounded-2xl bg-white text-slate-800 shadow-xl backdrop:bg-slate-950/30">
    <form class="flex max-h-[calc(100dvh-3rem)] flex-col overflow-hidden" @submit.prevent="submit">
      <h2 id="settings-heading" class="flex shrink-0 items-center gap-2 border-b border-slate-200 px-6 py-3 text-lg font-semibold">
        <UiIcon name="settings" class="size-5 text-teal-700" />
        {{ current ? '整理库设置' : writable ? '切换工作库' : '选择工作库' }}
      </h2>
      <div :key="current ? 'settings' : 'choose'" class="min-h-0 overflow-auto">
        <fieldset :disabled="busy" class="min-w-0 space-y-4 px-6 py-5 [@media(max-height:600px)]:space-y-2 [@media(max-height:600px)]:py-3">
          <div v-if="!current" class="flex flex-wrap gap-1 rounded-xl bg-slate-100 p-1">
            <button v-for="(title, mode) in actions" :key="mode" type="button" class="grow"
                    :aria-pressed="setup.mode === mode"
                    :class="setup.mode === mode ? 'bg-white text-teal-800 shadow-sm' : 'text-slate-600'"
                    @click="change(mode)">{{ title }}</button>
          </div>
          <template v-if="setup.mode === 'import'">
            <p class="rounded-lg bg-amber-50 p-3 text-sm leading-6 text-amber-950">
              请先关闭旧版。导入会保留 .backup 备份，校验后只升级副本。
              旧配置仍指向原书库，试用时请另选书库副本。
            </p>
            <div class="field">
              <span>旧版配置</span>
              <span class="min-w-0 grow truncate text-slate-500" :title="setup.legacy_config">
                {{ setup.legacy_config || '可选，可直接选择旧版整理库' }}
              </span>
              <button type="button" class="secondary" @click="choose('legacy_config', 'file')">选择 YAML</button>
            </div>
            <div class="field">
              <span>旧版整理库</span>
              <input v-model="setup.legacy_database" required placeholder="旧版 organizer.db" aria-label="旧版整理库">
              <button type="button" class="secondary" @click="choose('legacy_database', 'file')">选择</button>
            </div>
          </template>
          <div class="field">
            <span>工作库</span>
            <input v-model="setup.paths.database" required aria-label="工作库" :readonly="current" :title="setup.paths.database"
                   :placeholder="setup.mode === 'open' ? '选择桌面版创建或导入的 .db 文件' : '选择未占用的新文件名'">
            <button v-if="current" type="button" class="secondary shrink-0" @click="change('open')">切换工作库</button>
            <button v-else type="button" class="secondary"
                    @click="choose('database', setup.mode === 'open' ? 'file' : 'new')">{{ setup.mode === 'open' ? '选择' : '选择目录' }}</button>
          </div>
          <p v-if="!current" class="text-sm leading-5 text-slate-600">
            应用只保存一套路径和网络设置，切换到其他工作库会替换这套设置。
          </p>
          <component :is="setup.mode === 'open' ? 'details' : 'div'" class="space-y-3">
            <template v-if="setup.mode === 'open'">
              <summary>下载源、书库和其他路径（可选）</summary>
              <p class="text-xs text-slate-600">重新打开上次的工作库时，全部留空可沿用原路径。填写任意一项后，其余留空的路径将被清除。</p>
            </template>
            <div v-for="[key, title, kind, hint] of rows" :key="key" class="field max-sm:flex-wrap max-sm:justify-end">
              <span>{{ title }}</span>
              <input v-model="setup.paths[key]" class="max-sm:basis-[calc(100%_-_5.5rem)]" :title="setup.paths[key]" :aria-label="title" :placeholder="hint">
              <button type="button" class="secondary shrink-0" :aria-label="'选择' + title" @click="choose(key, kind)">选择</button>
              <button v-if="kind === 'directory'" type="button" class="secondary shrink-0" :disabled="!setup.paths[key]"
                      :aria-label="'打开' + title + '目录'" :title="'打开' + title + '目录'" @click="run(() => reveal(setup.paths[key]))">打开</button>
              <button v-if="key === 'translations' && current" type="button" class="secondary shrink-0"
                      :disabled="!canSync || busy" @click="syncTranslations">{{ syncing ? '正在同步…' : '同步标签翻译' }}</button>
            </div>
          </component>
          <div v-if="current" class="text-xs leading-5 text-slate-600">
            <p v-if="!canSync">请先选择翻译文件并保存设置，再回到这里同步。</p>
            <p v-else>同步会立即更新工作库。译名变化影响入库内容时，相关漫画需要重新打包。</p>
            <div v-if="canSync && syncResult" :role="syncResult.errors.length ? 'alert' : 'status'" class="mt-1">
              <p v-if="!syncResult.errors.length" class="text-teal-800">
                翻译同步完成，共 {{ syncResult.total }} 条，新增 {{ syncResult.imported }} 条，更新 {{ syncResult.updated }} 条。
              </p>
              <template v-else>
                <p class="text-rose-800">同步出现 {{ syncResult.errors.length }} 个错误。共 {{ syncResult.total }} 条，尝试新增 {{ syncResult.imported }} 条，尝试更新 {{ syncResult.updated }} 条。</p>
                <ul class="max-h-24 overflow-auto text-rose-800 wrap-anywhere">
                  <li v-for="(message, i) in syncResult.errors" :key="i">{{ message }}</li>
                </ul>
              </template>
            </div>
          </div>
          <details :key="setup.mode" :inert="busy" class="space-y-3" @toggle="showNetwork">
            <summary>ExHentai 网络设置</summary>
            <div v-for="[key, label] in networkFields" :key="key" class="field">
              <span>{{ label }}</span>
              <div class="relative min-w-0 grow">
                <input v-model="network[key]" :aria-label="label" type="text" autocomplete="off" autocapitalize="off"
                       autocorrect="off" spellcheck="false" class="w-full pr-10!" placeholder="可选">
                <button v-if="network[key]" type="button" class="clear-input" :aria-label="'清除 ' + label"
                        :title="'清除' + label + '，保存后生效'" @click="network[key] = ''">×</button>
              </div>
            </div>
            <div class="field">
              <span>延迟（秒）</span>
              <input v-model.number="network.delay" type="number" min="0" step="any" aria-label="请求延迟（秒）" placeholder="沿用原值">
            </div>
          </details>
          <p v-if="setup.mode !== 'open'" class="text-xs text-slate-500">下载源和导出库只读。保存设置不会自动扫描或打包。</p>
        </fieldset>
      </div>
      <p v-if="error" role="alert" class="max-h-24 shrink-0 overflow-auto break-words px-6 pb-3 text-sm text-rose-700">{{ error }}</p>
      <footer class="flex shrink-0 flex-wrap justify-end gap-3 border-t border-slate-200 bg-slate-50 px-6 py-3">
        <button type="button" class="mr-auto text-slate-600 hover:text-teal-700" :disabled="busy"
                title="日志仅保存在本机，记录操作名称、结果和耗时，不记录搜索词、路径、标题或凭据。" @click="run(revealLogs)">打开日志目录</button>
        <button v-if="writable && !current" type="button" class="secondary" :disabled="busy" @click="change('save')">返回设置</button>
        <button v-else type="button" class="secondary" :disabled="busy" @click="emit('cancel')">取消</button>
        <button type="submit" class="primary" :disabled="busy">{{ busy && !syncing ? '处理中…' : submitLabel }}</button>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
@reference "./style.css";
.field { @apply flex items-center gap-2 text-sm; }
.field > span:first-child { @apply w-20 shrink-0 text-slate-600; }
details { @apply rounded-lg border border-slate-200 px-3 py-2 text-sm; }
summary { @apply cursor-pointer font-medium; }
details:not([open]) > summary { margin-bottom: 0; }
.clear-input {
  @apply absolute right-1 top-1/2 size-7 -translate-y-1/2 rounded-full p-0 text-lg leading-none text-slate-500 hover:bg-slate-100 hover:text-slate-800;
}
input:not([type=checkbox]) { @apply min-w-0 grow rounded-lg border border-slate-300 px-3 py-1.5 outline-teal-700 read-only:bg-slate-100; }
</style>
