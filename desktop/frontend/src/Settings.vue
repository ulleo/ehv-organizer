<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { configure, currentNetwork, currentPaths, preview, reveal, revealLogs, selectPath, syncTags, type NetworkSettings, type Paths, type Setup, type TagSyncResult } from './settings'
import type { Page } from './library'

const props = defineProps<{ writable: boolean }>()
const emit = defineEmits<{ opened: [page: Page]; saved: []; synced: []; cancel: [] }>()
const actions = { save: '保存设置', create: '新建工作库', import: '从旧库导入', open: '打开工作库' }
const rows = [
  ['ehviewer_download', '下载源', 'directory'],
  ['ehviewer_database', '导出库', 'file'],
  ['kavita_library', '书库', 'directory'],
  ['translations', '标签翻译', 'file'],
] as const

function blank(mode: Setup['mode']): Setup {
  return { mode, legacy_config: '', legacy_database: '', paths: {
    database: '', ehviewer_download: '', ehviewer_database: '', kavita_library: '', translations: '',
  } }
}

const setup = ref(blank(props.writable ? 'save' : 'create'))
const networkFields = [['cookie', 'Cookie'], ['proxy', '代理地址']] as const
const network = ref({ cookie: '', proxy: '' })
const savedNetwork = ref<NetworkSettings>()
const delay = ref<number | ''>('')
const busy = ref(false)
const error = ref('')
const savedTranslations = ref('')
const syncResult = ref<TagSyncResult>()
const syncing = ref(false)
const current = computed(() => props.writable && setup.value.mode === 'save')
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
  setup.value = blank(mode)
  savedNetwork.value = undefined
  network.value = { cookie: '', proxy: '' }
  delay.value = mode === 'create' ? 1.5 : ''
  error.value = ''
  savedTranslations.value = ''
  syncResult.value = undefined
  if (mode === 'save') run(async () => {
    setup.value.paths = await currentPaths()
    savedTranslations.value = setup.value.paths.translations
  })
}

onMounted(() => change(setup.value.mode))

function showNetwork(event: Event) {
  if (!current.value || savedNetwork.value || !(event.target as HTMLDetailsElement).open) return
  run(async () => {
    const values = await currentNetwork()
    savedNetwork.value = values
    network.value.cookie = values.cookie
    network.value.proxy = values.proxy
    delay.value = values.delay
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
      setup.value = await preview(path)
      setup.value.paths.database = target
    } else if (field === 'legacy_database') setup.value.legacy_database = path
    else setup.value.paths[field] = path
  })
}

function submit() {
  run(async () => {
    const request: Setup = { ...setup.value }
    // Sending even an unchanged Cookie would detach a legacy Cookie file.
    for (const [key] of networkFields) {
      const value = network.value[key].trim()
      if (value !== (savedNetwork.value?.[key] ?? '').trim()) request[key] = value
    }
    if (delay.value !== '' && delay.value !== savedNetwork.value?.delay) request.delay = delay.value
    const page = await configure(request)
    if (setup.value.mode === 'save') emit('saved')
    else emit('opened', page)
  })
}
</script>

<template>
  <section role="dialog" aria-modal="true" aria-labelledby="settings-heading"
           class="fixed inset-0 z-40 grid place-items-center bg-slate-950/30 p-5">
    <form class="max-h-full w-full max-w-2xl overflow-auto rounded-2xl bg-white shadow-xl" @submit.prevent="submit">
      <fieldset class="min-w-0 space-y-4 p-6" :disabled="busy">
        <h2 id="settings-heading" class="text-xl font-semibold">整理库设置</h2>
        <div class="flex flex-wrap gap-1 rounded-xl bg-slate-100 p-1">
          <template v-for="(title, mode) in actions" :key="mode">
            <button v-if="writable || mode !== 'save'" type="button" class="grow"
                    :aria-pressed="setup.mode === mode"
                    :class="setup.mode === mode ? 'bg-white text-teal-800 shadow-sm' : 'text-slate-600'"
                    @click="mode !== setup.mode && change(mode)">{{ mode === 'save' ? '当前设置' : title }}</button>
          </template>
        </div>
        <template v-if="setup.mode === 'import'">
          <p class="rounded-lg bg-amber-50 p-3 text-sm leading-6 text-amber-950">
            请先关闭旧版。导入会在新工作库旁保留 .backup 备份，校验恢复后只升级副本。
            旧配置中的书库仍指向原目录，试用时请改选独立的书库副本。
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
          <input v-model="setup.paths.database" required aria-label="工作库" :readonly="setup.mode === 'save'"
                 :placeholder="setup.mode === 'open' ? '已创建的桌面工作库' : '选择未占用的新文件名'">
          <button v-if="setup.mode !== 'save'" type="button" class="secondary"
                  @click="choose('database', setup.mode === 'open' ? 'file' : 'new')">{{ setup.mode === 'open' ? '选择' : '选择目录' }}</button>
        </div>
        <div v-for="[key, title, kind] of rows" :key="key" class="field max-sm:flex-wrap max-sm:justify-end">
          <span>{{ title }}</span>
          <input v-model="setup.paths[key]" class="max-sm:basis-[calc(100%_-_5.5rem)]" :aria-label="title"
                 :placeholder="key === 'kavita_library' ? '未设置时无法入库' : '可选'">
          <button type="button" class="secondary shrink-0" :aria-label="'选择' + title" @click="choose(key, kind)">选择</button>
          <button v-if="kind === 'directory'" type="button" class="secondary shrink-0" :disabled="!setup.paths[key]"
                  :aria-label="'打开' + title + '目录'" @click="run(() => reveal(setup.paths[key]))">打开{{ title }}</button>
          <button v-if="key === 'translations' && current" type="button" class="secondary shrink-0"
                  :disabled="!canSync || busy" @click="syncTranslations">{{ syncing ? '正在同步…' : '同步标签翻译' }}</button>
        </div>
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
        <details :key="setup.mode" :inert="busy" class="space-y-3 rounded-lg border border-slate-200 px-3 py-2 text-sm"
                 @toggle="showNetwork">
          <summary class="cursor-pointer font-medium">ExHentai 网络设置</summary>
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
            <input v-model.number="delay" type="number" min="0" step="any" aria-label="请求延迟（秒）" placeholder="沿用原值">
          </div>
        </details>
        <div class="flex items-center justify-between gap-3">
          <div class="text-xs leading-5 text-slate-600">
            <p>日志仅保存在本机，记录操作名称、结果和耗时，不会自动上传。</p>
            <p>不记录搜索词、路径、标题或凭据。</p>
          </div>
          <button type="button" class="secondary shrink-0" @click="run(revealLogs)">打开日志目录</button>
        </div>
        <p class="text-sm text-slate-500">下载源和导出库只读。保存设置不会自动扫描或打包。</p>
        <p v-if="error" role="alert" class="break-words text-sm text-rose-700">{{ error }}</p>
        <footer class="sticky bottom-0 -mx-6 -mb-6 flex justify-end gap-3 border-t border-slate-100 bg-white px-6 py-3">
          <button type="button" class="secondary" @click="emit('cancel')">取消</button>
          <button type="submit" class="primary">{{ busy && !syncing ? '处理中…' : setup.mode === 'import' ? '备份并导入' : actions[setup.mode] }}</button>
        </footer>
      </fieldset>
    </form>
  </section>
</template>

<style scoped>
@reference "./style.css";
.field { @apply flex items-center gap-2 text-sm; }
.field > span:first-child { @apply w-20 shrink-0 text-slate-600; }
.clear-input {
  @apply absolute right-1 top-1/2 size-7 -translate-y-1/2 rounded-full p-0 text-lg leading-none text-slate-500 hover:bg-slate-100 hover:text-slate-800;
}
input:not([type=checkbox]) { @apply min-w-0 grow rounded-lg border border-slate-300 px-3 py-2 outline-teal-700 read-only:bg-slate-100; }
</style>
