import { computed, inject, onUnmounted, provide, reactive, ref, type ComputedRef, type InjectionKey } from 'vue'
import { getDetail, saveManga, setTagManual, type Detail, type Editable, type MangaEdit, type Tag, type TagKey, type TagSuggestion } from './library'
import * as series from './series'
import { createSinglePack, useTasks } from './tasks'

const keys = ['is_special', 'title', 'title_japanese', 'final_title', 'sub_title', 'category', 'language', 'notes', 'status'] as const

export const tagHeadings: Record<string, string> = { artist: '作者', group: '社团', cosplayer: 'Cosplayer', language: '语言标签' }

export function tagHeading(namespace: string) {
  return Object.hasOwn(tagHeadings, namespace) ? tagHeadings[namespace] : namespace
}

export function tagLabel(tag: Pick<TagSuggestion, 'display_name' | 'name'>) {
  // Use translation text without requesting remote Markdown icons.
  const label = tag.display_name?.replace(/!\[[^\]]*\]\([^)]*\)/g, '').trim()
  return label && label !== tag.name ? `${label} (${tag.name})` : tag.name
}

interface Submission {
  original: Detail
  patch: MangaEdit
  saved?: Detail
}

// Compare ISO timestamps directly to retain the legacy microseconds.
function reconcile(original: Detail, saved: Detail, read: Detail) {
  if (saved.updated_at && read.updated_at && saved.updated_at !== read.updated_at) {
    return saved.updated_at > read.updated_at ? saved : read
  }
  if (read === original) return saved
  const merged = { ...read }
  // A background fetch retains manual tags. A snapshot without a newly
  // confirmed manual tag therefore predates this save even if timestamps tie.
  const old = new Map(original.tags.map(t => [keyOf(t), t]))
  const incoming = new Map(read.tags.map(t => [keyOf(t), t]))
  const confirmed = new Map(saved.tags.map(t => [keyOf(t), t]))
  if (saved.tags.some(t => t.origin === 'manual' && !old.has(keyOf(t)) && !incoming.has(keyOf(t)))) {
    merged.tags = saved.tags
  } else {
    merged.tags = read.tags.filter(t => !old.has(keyOf(t)) || confirmed.has(keyOf(t))).map(t => {
      const result = confirmed.get(keyOf(t))
      if (result?.origin === 'manual' && !old.has(keyOf(t))) return result
      return result && old.get(keyOf(t))?.origin === t.origin ? result : t
    })
  }
  for (const key of keys) {
    if (read[key] === original[key]) Object.assign(merged, { [key]: saved[key] })
  }
  return merged
}

function tagKey({ namespace, name }: Tag) {
  return { namespace, name }
}

function keyOf(tag: Tag) {
  return JSON.stringify([tag.namespace, tag.name])
}

type TagChanges = Map<string, Tag | null>

function applyTags(original: Tag[], edits: TagChanges) {
  const result = new Map(original.map(t => [keyOf(t), t]))
  for (const [key, tag] of edits) {
    if (!tag) result.delete(key)
    else result.set(key, tag)
  }
  return [...result.values()]
}

function createChapterDrafts(gid: string) {
  const drafts = reactive(new Map<number, { value: string; saving: boolean }>())

  function input(membership: () => Detail['series'][number]) {
    const saving = computed(() => drafts.get(membership().id)?.saving ?? false)
    const chapter = computed({
      get() {
        const { id, chapter } = membership()
        return drafts.get(id)?.value ?? chapter
      },
      set(value: string) {
        const { id, chapter } = membership()
        const draft = drafts.get(id)
        // While saving, even returning to the old chapter is a new edit.
        if (draft?.saving) draft.value = value
        else if (value === chapter) drafts.delete(id)
        else drafts.set(id, { value, saving: false })
      },
    })
    return { chapter, saving }
  }

  function receive(memberships: Detail['series']) {
    for (const [id, draft] of drafts) {
      const current = memberships.find(s => s.id === id)
      if (!current || (!draft.saving && current.chapter === draft.value)) drafts.delete(id)
    }
  }

  async function save(id: number, refresh: () => Promise<void>) {
    const draft = drafts.get(id)
    if (!draft || draft.saving) return
    const submitted = draft.value
    draft.saving = true
    try {
      await series.setChapter(id, gid, submitted)
      await refresh()
      if (drafts.get(id) === draft && draft.value === submitted) drafts.delete(id)
    } finally {
      draft.saving = false
    }
  }

  function discard(id?: number) {
    if (id === undefined) drafts.clear()
    else drafts.delete(id)
  }

  const saving = computed(() => Array.from(drafts.values()).some(draft => draft.saving))
  return { input, receive, save, discard, saving, hasDraft: computed(() => drafts.size > 0) }
}

function createEditor(gid: string, canWrite: ComputedRef<boolean>, changed: () => void) {
  const item = ref<Detail>()
  const form = ref<Editable>()
  const editing = ref(false)
  const error = ref('')
  const saving = ref(false)
  const canSave = computed(() => canWrite.value && !saving.value)
  const feedback = ref('')
  const namespace = ref('')
  // The general tag field uses the empty key. Inline fields keep independent drafts.
  const tagInputs = reactive(new Map<string, string>())
  const chapters = createChapterDrafts(gid)
  const submitting = ref<TagChanges>(new Map())
  const edits = ref<TagChanges>(new Map())
  const baselineTags = computed(() => applyTags(item.value?.tags ?? [], submitting.value))
  const tags = computed(() => applyTags(baselineTags.value, edits.value))
  let revision = 0
  let pending: Submission | undefined

  // Keep input relative to what the user saw, including the submitted
  // value if they edited it back to the previous value during a save.
  function receive(next: Detail, confirmed?: Submission) {
    const baseline = { ...item.value, ...confirmed?.patch }
    const fields: Editable = { ...next }
    for (const key of keys) {
      if (form.value && (pending?.patch[key] !== undefined || form.value[key] !== baseline[key])) {
        Object.assign(fields, { [key]: form.value[key] })
      }
    }
    // A membership change can invalidate even an unsaved special flag.
    if (!next.series.length) fields.is_special = false
    chapters.receive(next.series)
    form.value = fields
    item.value = next
  }

  async function load() {
    const current = ++revision
    const submission = pending
    error.value = ''
    try {
      const detail = await getDetail(gid)
      if (current !== revision) return
      receive(submission?.saved ? reconcile(submission.original, submission.saved, detail) : detail)
    } catch (cause) {
      if (current === revision) error.value = cause instanceof Error ? cause.message : '无法加载详情。'
    }
  }

  function editTag(tag: Tag, remove: boolean) {
    const key = keyOf(tag)
    const existed = baselineTags.value.some(t => keyOf(t) === key)
    if (existed === remove) edits.value.set(key, remove ? null : tag)
    else edits.value.delete(key)
    feedback.value = ''
  }

  function addTag(choice: TagKey & { display_name?: string | null }) {
    const tag = {
      namespace: choice.namespace, name: choice.name,
      id: 0, display_name: choice.display_name ?? '', origin: 'manual',
    }
    if (!tag.namespace || !tag.name) {
      feedback.value = '请输入标签命名空间和名称。'
      return false
    }
    if (tags.value.some(t => keyOf(t) === keyOf(tag))) {
      feedback.value = '标签已存在。'
      return false
    }
    editTag(tag, false)
    return true
  }

  const changes = computed(() => Object.fromEntries(
    keys.filter(k => item.value?.[k] !== form.value?.[k]).map(k => [k, form.value![k]]),
  ))
  const dirty = computed(() => edits.value.size > 0 || Object.keys(changes.value).length > 0)
  // The tag input and chapter numbers are drafts too, but are not part of saveManga.
  const hasDraft = computed(() => dirty.value || tagInputs.size > 0 || chapters.hasDraft.value)

  function discard() {
    if (saving.value || !item.value) return
    // Start from the latest confirmed state, including background and separate updates.
    form.value = { ...item.value }
    edits.value.clear()
    chapters.discard()
    tagInputs.clear()
    namespace.value = feedback.value = ''
    editing.value = false
  }

  async function save(toggle?: Tag) {
    if (!canSave.value || !item.value) return
    const patch: MangaEdit = toggle ? {} : { ...changes.value }
    if (!toggle && edits.value.size) {
      patch.tags = tags.value.map(tagKey)
      // A concurrently fetched tag may share a key with a manual addition.
      patch.original_tags = item.value.tags.filter(t => !edits.value.get(keyOf(t))).map(tagKey)
      submitting.value = edits.value
      edits.value = new Map()
    }
    const submission: Submission = { original: item.value, patch }
    pending = submission
    ++revision
    saving.value = true
    feedback.value = ''
    try {
      submission.saved = toggle
        ? await setTagManual(gid, tagKey(toggle), toggle.origin !== 'manual')
        : await saveManga(gid, submission.patch)
      pending = undefined
      receive(reconcile(submission.original, submission.saved, item.value), submission)
      feedback.value = toggle ? '已更新标签来源' : '已保存'
      if (!toggle && !hasDraft.value) editing.value = false
      changed()
    } catch (cause) {
      edits.value = new Map([...submitting.value, ...edits.value])
      feedback.value = '保存失败，请重试。' + (cause instanceof Error ? cause.message : '')
    } finally {
      pending = undefined
      submitting.value = new Map()
      saving.value = false
    }
  }

  return { item, form, load, error, editing, saving, canSave, save, discard, dirty, hasDraft, feedback, tags, editTag, addTag, namespace, tagInputs, chapters }
}

export type Editor = ReturnType<typeof createEditor>
const viewsKey: InjectionKey<{
  writable: boolean
  canWrite: ComputedRef<boolean>
  singlePack: ReturnType<typeof createSinglePack>
  editor: (gid: string) => Editor
  saveChapter: (id: number, gid: string) => Promise<void>
  removeMember: typeof series.removeMember
  deleteSeries: typeof series.deleteSeries
  refresh: () => Promise<void>
  registerTree: (load: () => Promise<void>) => void
}> = Symbol('library')

export function provideLibraryViews(writable: boolean, reloadPage: () => Promise<void>) {
  // Keep the working-copy views and local drafts mounted while writes are paused.
  const tasks = useTasks()
  const singlePack = tasks?.singlePack ?? createSinglePack()
  const canWrite = computed(() => writable && !(tasks?.running.value ?? singlePack.busy))
  // App remounts LibraryBrowser when switching databases.
  const drafts = new Map<string, Editor>()
  let active: { session: Editor } | undefined
  let reloadTree: (() => Promise<void>) | undefined

  async function refresh(detail = true) {
    await Promise.all([reloadPage(), reloadTree?.(), detail && active?.session.load()])
  }

  function registerTree(load: () => Promise<void>) {
    reloadTree = load
    onUnmounted(() => { reloadTree = undefined })
  }

  function releaseIfClean(gid: string, session: Editor) {
    if (drafts.get(gid) !== session || session === active?.session || session.saving.value || session.hasDraft.value) return
    drafts.delete(gid)
  }

  async function saveChapter(id: number, gid: string) {
    const session = drafts.get(gid)
    if (!session) return
    await session.chapters.save(id, refresh)
    releaseIfClean(gid, session)
  }

  async function removeMember(id: number, gid: string) {
    await series.removeMember(id, gid)
    const session = drafts.get(gid)
    if (session) {
      session.chapters.discard(id)
      releaseIfClean(gid, session)
    }
    await refresh()
  }

  async function deleteSeries(id: number) {
    await series.deleteSeries(id)
    for (const [gid, session] of drafts) {
      session.chapters.discard(id)
      releaseIfClean(gid, session)
    }
    await refresh()
  }

  function editor(gid: string) {
    // A save already returns the confirmed detail inside its transaction.
    const session = drafts.get(gid) ?? createEditor(gid, canWrite, () => refresh(false))
    // A background save can finish after the old detail has been closed.
    session.editing.value = writable && (session.hasDraft.value || session.saving.value)
    drafts.set(gid, session)
    // The tree and list can mount the same editor before the old view unmounts.
    const view = { session }
    active = view
    onUnmounted(() => {
      if (active === view) active = undefined
      releaseIfClean(gid, session)
    })
    return session
  }

  const views = { writable, canWrite, singlePack, editor, saveChapter, removeMember, deleteSeries, registerTree, refresh: () => refresh() }
  provide(viewsKey, views)
  return views
}

export function useLibraryViews() {
  return inject(viewsKey)!
}
