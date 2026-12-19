import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, test, vi } from 'vitest'
import * as library from './library'
import { reveal, revealPacked } from './settings'
import { Clipboard } from '@wailsio/runtime'
import LibraryBrowser from './LibraryBrowser.vue'

vi.mock('./library', () => ({
  searchManga: vi.fn(), getDetail: vi.fn(), loadTree: vi.fn(),
  tagNamespaces: vi.fn(async () => []), searchTags: vi.fn(async () => []),
  saveManga: vi.fn(), setTagManual: vi.fn(), packManga: vi.fn(), visitGallery: vi.fn(),
  prepareRemoval: vi.fn(), removeArchive: vi.fn(),
}))
vi.mock('./settings', () => ({ reveal: vi.fn(), revealPacked: vi.fn() }))
vi.mock('@wailsio/runtime', () => ({ Clipboard: { SetText: vi.fn() } }))

enableAutoUnmount(afterEach)
afterEach(() => { vi.resetAllMocks() })

const book: library.Detail = {
  gid: 'ehv:1', status: 'packed', title: '原题', final_title: '', has_token: true,
  category: '漫画', language: '中文', updated_at: '2026-01-01T12:30:00',
  title_japanese: '原題', sub_title: '', notes: '旧备注', target_folder: '作者',
  source_path: '源目录', source_exists: true, packed_path: '作者/原题.cbz', is_special: false,
  tags: [], series: [],
}
const other = { ...book, gid: 'ehv:2', title: '另一册' }

async function click(wrapper: VueWrapper, label: string) {
  const button = wrapper.findAll('button').find(el => el.text().includes(label))
  expect(button, label).toBeDefined()
  await button!.trigger('click')
  await flushPromises()
}

function value(wrapper: VueWrapper, label: string) {
  return wrapper.get<HTMLInputElement>('[aria-label="' + label + '"]')
}

async function open(writable = true, detail = book) {
  const initial: library.Page = {
    name: 'work.db', writable, total: 2, page: 1, page_size: 20, items: [book, other],
    stats: { total: 2, pending: 0, organized: 0, packed: 2, error: 0 },
  }
  vi.mocked(library.searchManga).mockResolvedValue(initial)
  vi.mocked(library.getDetail).mockImplementation(async gid => gid === book.gid ? detail : other)
  const wrapper = mount(LibraryBrowser, { props: { initial } })
  await click(wrapper, '原题')
  return wrapper
}

async function openEditor(detail = book) {
  const view = await open(true, detail)
  await click(view, '编辑')
  return view
}

test('工作库默认浏览，保存后回到浏览并更新列表、统计和当前详情，保留旧路径', async () => {
  const readonly = await open(false)
  expect(readonly.find('textarea').exists()).toBe(false)
  expect(readonly.get('aside').text()).not.toContain('编辑')
  const view = await open()
  const detail = view.get('aside')
  expect(detail.find('input, textarea, select').exists()).toBe(false)
  expect(detail.text()).toContain('旧备注')
  expect(detail.text()).toContain('重新打包')
  await click(view, '编辑')
  const saved: library.Detail = { ...book, status: 'organized', notes: '', final_title: '整理名' }
  vi.mocked(library.saveManga).mockResolvedValue(saved)
  vi.mocked(library.searchManga).mockResolvedValue({
    name: 'work.db', writable: true, total: 2, page: 1, page_size: 20, items: [saved, other],
    stats: { total: 2, pending: 0, organized: 1, packed: 1, error: 0 },
  })
  await value(view, '整理后标题').setValue('整理名')
  await value(view, '备注').setValue('')
  await click(view, '保存')
  expect(view.find('[aria-label="漫画列表"]').text()).toContain('整理名')
  expect(view.find('[aria-label="仪表盘"]').text()).toMatch(/已整理\s*1/)
  expect(view.get('aside').text()).toContain('待重打')
  expect(view.get('aside').text()).toContain('作者/原题.cbz')
  expect(detail.find('textarea').exists()).toBe(false)
  expect(detail.text()).toContain('暂无备注')
  await click(view, '编辑')
  expect(value(view, '备注').element.value).toBe('')
})

function deferred<T>() {
  let resolve!: (data: T) => void
  let reject!: (error: Error) => void
  const promise = new Promise<T>((done, fail) => { resolve = done; reject = fail })
  return { promise, resolve, reject }
}

test.each([true, false])('保存中改回原值并切换、重开，保留两本的草稿和最新状态，保存先返回 %s', async saveFirst => {
  const view = await openEditor()
  const pending = deferred<library.Detail>()
  const refresh = deferred<library.Detail>()
  const saved = { ...book, notes: '确认', status: 'organized' as const }
  vi.mocked(library.saveManga).mockReturnValueOnce(pending.promise)
  await value(view, '备注').setValue('确认')
  await click(view, '保存')
  await value(view, '备注').setValue('旧备注')
  await click(view, '另一册')
  await click(view, '编辑')
  await value(view, '子标题').setValue('别册草稿')
  vi.mocked(library.getDetail).mockReturnValueOnce(refresh.promise)
  await click(view, '原题')
  if (saveFirst) pending.resolve(saved)
  else refresh.resolve(saved)
  await flushPromises()
  if (saveFirst) refresh.resolve(book)
  else pending.resolve(saved)
  await flushPromises()
  expect(value(view, '备注').element.value).toBe('旧备注')
  expect(value(view, '整理状态').element.value).toBe('organized')
  expect(view.text()).toContain('有未保存修改')
  await click(view, '另一册')
  expect(value(view, '子标题').element.value).toBe('别册草稿')
})

const manual = { id: 8, namespace: 'artist', name: '手动', display_name: '', origin: 'manual' }
const automatic = { ...manual, id: 9, name: '自动', origin: 'exhentai' }

test.each([false, true])('详情分组展示作者、社团、Cosplayer、语言和其他标签，可写 %s', async writable => {
  const view = await open(writable, { ...book, target_folder: '目录', tags: [
    { ...manual, id: 1, namespace: 'group', name: 'circle', display_name: '小组' },
    { ...manual, id: 2, namespace: 'artist', name: 'alpha', display_name: '![](https://example.invalid/a)甲' },
    { ...automatic, id: 3, namespace: 'artist', name: 'beta', display_name: 'beta' },
    { ...automatic, id: 4, namespace: 'cosplayer', name: 'alex' },
    { ...automatic, id: 5, namespace: 'language', name: 'translated', display_name: '已翻译' },
    { ...manual, id: 6, namespace: 'character', name: 'lin', display_name: '林' },
  ] })
  const detail = view.get('aside')
  const authors = detail.get('[aria-label="作者"]')
  expect(authors.text()).toContain('甲 (alpha)')
  expect(authors.text()).toContain('beta')
  expect(authors.text()).not.toMatch(/beta \(beta\)|circle|目录|https:/)
  expect(authors.find('img').exists()).toBe(false)
  expect(detail.get('[aria-label="社团"]').text()).toContain('小组 (circle)')
  expect(detail.get('[aria-label="Cosplayer"]').text()).toContain('alex')
  expect(detail.get('[aria-label="语言标签"]').text()).toContain('已翻译 (translated)')
  const rest = detail.get('[aria-label="其他标签"]')
  expect(rest.text()).toContain('character:林 (lin)')
  expect(rest.text()).not.toMatch(/alpha|beta|circle|alex|translated/)
  expect(authors.findAll('button[aria-label^="查找 "]')).toHaveLength(2)
  expect(detail.findAll('button[aria-label^="查找 "]')).toHaveLength(6)
  expect(authors.find('[aria-label="添加作者"]').exists()).toBe(false)
  expect(authors.text()).toContain('手动')
  if (writable) {
    await click(view, '编辑')
    expect(detail.find('[aria-label^="查找 "]').exists()).toBe(false)
    expect(authors.findAll('button[aria-label^="移除 "]')).toHaveLength(2)
    expect(authors.find('[aria-label="添加作者"]').exists()).toBe(true)
    await click(view, '返回浏览')
    expect(authors.findAll('button[aria-label^="查找 "]')).toHaveLength(2)
  }
})

test('浏览时隐藏空标签组，编辑时不从目录名或作品语言推断，增删作者立刻反映在草稿里', async () => {
  const view = await open()
  expect(view.get('aside').text()).not.toMatch(/未设置|暂无其他标签/)
  await click(view, '编辑')
  for (const group of ['作者', '社团', 'Cosplayer', '语言标签']) {
    expect(view.get('[aria-label="' + group + '"]').text()).toContain('未设置')
  }
  expect(view.get('[aria-label="其他标签"]').text()).toBe('暂无其他标签')
  await addTag(view, '图南')
  expect(view.get('[aria-label="作者"]').text()).toContain('图南')
  await view.get('[aria-label="移除 artist:图南"]').trigger('click')
  expect(view.get('[aria-label="作者"]').text()).toContain('未设置')
  expect(library.saveManga).not.toHaveBeenCalled()
})

function artistNames(view: VueWrapper) {
  return view.get('[aria-label="作者"]').findAll('.tag-text').map(el => el.text())
}

async function addTag(view: VueWrapper, name: string, namespace = 'artist') {
  await value(view, '命名空间').setValue(namespace)
  await value(view, '标签名称').setValue(name)
  await view.get('aside form').trigger('submit')
}

test('在四组内直接添加，原有标签保留，只有点保存后才写入', async () => {
  const view = await openEditor({ ...book, tags: [automatic] })
  const keys = [{ namespace: 'artist', name: automatic.name }]
  for (const [label, ns, name] of [
    ['作者', 'artist', 'beta'], ['社团', 'group', 'new group'],
    ['Cosplayer', 'cosplayer', 'alice'], ['语言标签', 'language', 'chinese'],
  ]) {
    await value(view, '添加' + label).trigger('click')
    await value(view, label + '名称').setValue(' ' + name + ' ')
    await view.get('[aria-label="' + label + '"] form').trigger('submit')
    expect(view.get('[aria-label="' + label + '"]').text()).toContain(name)
    expect(view.find('[aria-label="' + label + '名称"]').exists()).toBe(false)
    keys.push({ namespace: ns, name })
  }
  expect(value(view, '命名空间').element.value).toBe('')
  expect(library.saveManga).not.toHaveBeenCalled()
  vi.mocked(library.saveManga).mockResolvedValueOnce({ ...book, tags: keys.map((k, i) => ({ ...manual, ...k, id: i + 1 })) })
  await click(view, '保存修改')
  expect(library.saveManga).toHaveBeenCalledWith(book.gid, { tags: keys, original_tags: keys.slice(0, 1) })
  expect(view.find('[aria-label="查找 group:new group"]').exists()).toBe(true)
})

test('按组联想译名，选择时用原名，重复添加不覆盖其他输入框的草稿', async ({ onTestFinished }) => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  onTestFinished(() => { vi.useRealTimers() })
  const view = await openEditor()
  await value(view, '标签名称').setValue('通用输入')
  await value(view, '添加社团').trigger('click')
  await value(view, '社团名称').setValue('社团草稿')
  await value(view, '添加作者').trigger('click')
  vi.mocked(library.searchTags).mockImplementation(async (_, ns) => ns === 'artist' ? [suggestion] : [])
  const field = value(view, '作者名称')
  await field.trigger('focus')
  await field.setValue('小暑')
  await vi.advanceTimersByTimeAsync(220)
  expect(library.searchTags).toHaveBeenCalledWith('小暑', 'artist')
  expect(view.get('[aria-label="作者"] [role="option"]').text()).toContain('小暑 (homura)')
  await field.trigger('keydown', { key: 'Enter' })
  expect(artistNames(view)).toEqual(['小暑 (homura)'])
  await value(view, '添加作者').trigger('click')
  await value(view, '作者名称').setValue('homura')
  await view.get('[aria-label="作者"] form').trigger('submit')
  expect(view.text()).toContain('标签已存在')
  expect(artistNames(view)).toEqual(['小暑 (homura)'])
  await value(view, '取消添加作者').trigger('click')
  expect(value(view, '社团名称').element.value).toBe('社团草稿')
  expect(value(view, '标签名称').element.value).toBe('通用输入')
})

test('行内未添加的标签在切书和保存其他字段后仍可继续，放弃修改会清空', async () => {
  const view = await openEditor()
  await value(view, '添加作者').trigger('click')
  await value(view, '作者名称').setValue('作者草稿')
  await click(view, '另一册')
  await click(view, '原题')
  expect(value(view, '作者名称').element.value).toBe('作者草稿')
  await value(view, '备注').setValue('保存备注')
  vi.mocked(library.saveManga).mockResolvedValueOnce({ ...book, notes: '保存备注' })
  await click(view, '保存修改')
  expect(view.text()).toContain('标签尚未添加')
  expect(value(view, '作者名称').element.value).toBe('作者草稿')
  await click(view, '放弃修改')
  await click(view, '编辑')
  await value(view, '添加作者').trigger('click')
  expect(value(view, '作者名称').element.value).toBe('')
})

test('放弃只清除当前作品的本地草稿，恢复最新内容并保留已更新的标签来源', async () => {
  const original = { ...book, tags: [automatic], series: [{ id: 4, name: '四季', chapter: '1' }] }
  const view = await openEditor(original)
  await value(view, '备注').setValue('草稿')
  await value(view, '四季章节').setValue('9')
  await addTag(view, '未保存的作者')
  await value(view, '标签名称').setValue('未添加')
  vi.mocked(library.setTagManual).mockResolvedValueOnce({
    ...original, notes: '最新备注', tags: [{ ...automatic, origin: 'manual' }],
  })
  await view.get('[aria-label="标为手动 artist:自动"]').trigger('click')
  await flushPromises()
  expect(value(view, '备注').element.value).toBe('草稿')
  await click(view, '放弃修改')
  expect(view.get('aside').text()).toContain('最新备注')
  expect(view.get('aside').text()).not.toContain('未保存的作者')
  expect(view.find('textarea').exists()).toBe(false)
  await click(view, '编辑')
  expect(view.find('[aria-label="取消手动 artist:自动"]').exists()).toBe(true)
  expect(value(view, '四季章节').element.value).toBe('1')
  expect(value(view, '标签名称').element.value).toBe('')
  expect(value(view, '命名空间').element.value).toBe('')
  expect(library.saveManga).not.toHaveBeenCalled()
})

test('切到另一册后标签来源更新成功，回到没有草稿的漫画时仍是浏览模式', async () => {
  const view = await openEditor({ ...book, tags: [automatic] })
  const pending = deferred<library.Detail>()
  vi.mocked(library.setTagManual).mockReturnValueOnce(pending.promise)
  await view.get('[aria-label="标为手动 artist:自动"]').trigger('click')
  await click(view, '另一册')
  const saved = { ...book, tags: [{ ...automatic, origin: 'manual' }] }
  pending.resolve(saved)
  await flushPromises()
  vi.mocked(library.getDetail).mockResolvedValueOnce(saved)
  await click(view, '原题')
  expect(view.get('[aria-label="作者"]').text()).toContain('手动')
  expect(view.find('textarea').exists()).toBe(false)
})

test('保存期间不能放弃，单独的章节草稿在保存和切书后仍能继续编辑', async () => {
  const original = { ...book, series: [{ id: 4, name: '四季', chapter: '1' }] }
  const view = await openEditor(original)
  await value(view, '四季章节').setValue('3')
  await value(view, '备注').setValue('新备注')
  const saving = deferred<library.Detail>()
  vi.mocked(library.saveManga).mockReturnValueOnce(saving.promise)
  await click(view, '保存修改')
  await click(view, '放弃修改')
  expect(value(view, '备注').element.value).toBe('新备注')
  const saved = { ...original, notes: '新备注' }
  saving.resolve(saved)
  await flushPromises()
  expect(view.text()).toContain('章节编号待更新')
  await click(view, '另一册')
  expect(view.find('textarea').exists()).toBe(false)
  vi.mocked(library.getDetail).mockResolvedValueOnce(saved)
  await click(view, '原题')
  expect(value(view, '四季章节').element.value).toBe('3')
  await click(view, '放弃修改')
  expect(view.get('aside').text()).toContain('新备注')
})

test('标签按命名空间去重，新增手动标签，切换来源不会丢失未提交备注或降级', async () => {
  const view = await openEditor()
  await addTag(view, '手动')
  await addTag(view, ' 手动 ')
  expect(view.text()).toContain('标签已存在')
  await addTag(view, '手动', 'group')
  expect(view.get('[aria-label="社团"] [title="group:手动"]').text()).toBe('手动')
  await view.get('[aria-label="移除 group:手动"]').trigger('click')
  const saved = { ...book, tags: [manual] }
  vi.mocked(library.saveManga).mockResolvedValueOnce(saved)
  await click(view, '保存')
  await click(view, '编辑')
  expect(view.find('[aria-label="取消手动 artist:手动"]').exists()).toBe(true)
  await value(view, '备注').setValue('草稿')
  vi.mocked(library.setTagManual).mockResolvedValueOnce({ ...saved, tags: [{ ...manual, origin: '' }] })
  await view.get('[aria-label="取消手动 artist:手动"]').trigger('click')
  await flushPromises()
  expect(view.find('[aria-label="标为手动 artist:手动"]').exists()).toBe(true)
  expect(value(view, '备注').element.value).toBe('草稿')
  expect(value(view, '整理状态').element.value).toBe('packed')
})

for (const saveFirst of [true, false]) {
  test.each([true, false])('标签时间戳相同，保存先返回 ' + saveFirst + '，刷新包含已保存的手动标签 %s', async includesManual => {
    const view = await openEditor()
    const save = deferred<library.Detail>()
    const read = deferred<library.Detail>()
    vi.mocked(library.saveManga).mockReturnValueOnce(save.promise)
    await addTag(view, '手动')
    await click(view, '保存')
    await click(view, '关闭详情')
    vi.mocked(library.getDetail).mockReturnValueOnce(read.promise)
    await click(view, '原题')
    const saved = { ...book, tags: [manual] }
    const snapshot = { ...book, tags: includesManual ? [manual, automatic] : [automatic] }
    if (saveFirst) save.resolve(saved)
    else read.resolve(snapshot)
    await flushPromises()
    if (saveFirst) read.resolve(snapshot)
    else save.resolve(saved)
    await flushPromises()
    expect(artistNames(view)).toContain('手动')
    expect(artistNames(view).includes('自动')).toBe(includesManual)
    expect(view.text()).not.toContain('有未保存修改')
  })
}

test('从目录树保存后保留选中的作品和未完成的标签，刷新父目录及当前作品状态', async ({ onTestFinished }) => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  onTestFinished(() => { vi.useRealTimers() })
  const view = await open()
  vi.mocked(library.loadTree).mockResolvedValueOnce([
    { name: '作者', status: 'packed', children: [{ name: '原题', status: 'packed', gid: book.gid }] },
  ]).mockResolvedValueOnce([
    { name: '作者', status: 'organized', children: [{ name: '新标题', status: 'organized', gid: book.gid }] },
  ])
  await click(view, '目录树')
  await click(view, '作者')
  await click(view, '原题')
  await click(view, '编辑')
  await value(view, '整理后标题').setValue('新标题')
  // Reproduce the missing mock response that previously escaped into the next test.
  vi.mocked(library.searchTags).mockImplementationOnce(vi.fn())
  await value(view, '标签名称').setValue('输入中')
  await vi.advanceTimersByTimeAsync(250)
  expect(value(view, '标签名称').attributes('aria-expanded')).toBe('false')
  vi.mocked(library.saveManga).mockResolvedValueOnce({ ...book, final_title: '新标题', status: 'organized' })
  await click(view, '保存')
  const tree = view.get('[aria-label="漫画目录树"]')
  expect(tree.text()).toContain('作者已整理')
  expect(tree.get('[aria-current="true"]').text()).toContain('新标题')
  expect(value(view, '标签名称').element.value).toBe('输入中')
})

test.each([true, false])('失败后重试保留备注与新增标签，刷新先返回 %s', async readFirst => {
  const view = await openEditor()
  const save = deferred<library.Detail>()
  const read = deferred<library.Detail>()
  vi.mocked(library.saveManga).mockReturnValueOnce(save.promise)
  await addTag(view, '手动')
  await value(view, '备注').setValue('待重试')
  await click(view, '保存')
  await click(view, '关闭详情')
  vi.mocked(library.getDetail).mockReturnValueOnce(read.promise)
  await click(view, '原题')
  const snapshot: library.Detail = { ...book, title: '后台标题', tags: [automatic], status: 'organized' }
  if (readFirst) read.resolve(snapshot)
  else save.reject(new Error('写入失败'))
  await flushPromises()
  if (readFirst) save.reject(new Error('写入失败'))
  else read.resolve(snapshot)
  await flushPromises()
  expect(view.text()).toContain('保存失败')
  expect(artistNames(view)).toContain('手动')
  expect(artistNames(view)).toContain('自动')
  expect(value(view, '备注').element.value).toBe('待重试')
  expect(value(view, '原标题').element.value).toBe('后台标题')
  vi.mocked(library.saveManga).mockImplementationOnce(async (_gid, patch) => ({
    ...snapshot, notes: patch.notes ?? '', tags: patch.tags?.some(t => t.name === manual.name) ? [automatic, manual] : [],
  }))
  await click(view, '保存修改')
  expect(view.text()).not.toContain('有未保存修改')
  expect(artistNames(view)).toContain('手动')
  expect(artistNames(view)).toContain('自动')
  expect(view.get('aside').text()).toContain('待重试')
  expect(view.find('textarea').exists()).toBe(false)
})

test('刷新中保存后，迟到的旧详情不能覆盖新状态、备注和标签', async () => {
  const view = await openEditor()
  const late = deferred<library.Detail>()
  await value(view, '备注').setValue('新备注')
  await click(view, '关闭详情')
  vi.mocked(library.getDetail).mockReturnValueOnce(late.promise)
  await click(view, '原题')
  vi.mocked(library.saveManga).mockResolvedValueOnce({ ...book, notes: '新备注', status: 'organized', tags: [automatic] })
  await click(view, '保存修改')
  late.resolve(book)
  await flushPromises()
  await click(view, '编辑')
  expect(value(view, '备注').element.value).toBe('新备注')
  expect(value(view, '整理状态').element.value).toBe('organized')
  expect(artistNames(view)).toContain('自动')
})

test('正在保存旧书时切到另一册，保留当前作品的草稿和选择', async () => {
  const view = await openEditor()
  const save = deferred<library.Detail>()
  vi.mocked(library.saveManga).mockReturnValueOnce(save.promise)
  await value(view, '备注').setValue('第一册')
  await click(view, '保存修改')
  await click(view, '另一册')
  await click(view, '编辑')
  await value(view, '备注').setValue('第二册草稿')
  save.resolve({ ...book, notes: '第一册', status: 'organized' })
  await flushPromises()
  expect(value(view, '原标题').element.value).toBe('另一册')
  expect(value(view, '备注').element.value).toBe('第二册草稿')
  expect(value(view, '整理状态').element.value).toBe('packed')
})

test('单本重打失败刷新详情和列表，保留未提交修改，重试后区分成功及清理警告', async () => {
  const view = await openEditor()
  const stale = { ...book, status: 'organized' as const }
  vi.mocked(library.packManga).mockRejectedValueOnce(new Error('旧件归属冲突'))
  vi.mocked(library.getDetail).mockResolvedValueOnce(stale)
  vi.mocked(library.searchManga).mockResolvedValueOnce({
    name: 'work.db', writable: true, total: 2, page: 1, page_size: 20, items: [stale, other],
    stats: { total: 2, pending: 0, organized: 1, packed: 1, error: 0 },
  })
  await value(view, '备注').setValue('未提交')
  await click(view, '重新打包')
  expect(view.get('aside').text()).toContain('旧件归属冲突')
  expect(view.get('aside').text()).toContain('待重打')
  expect(view.get('[aria-label="漫画列表"]').text()).toContain('已整理')
  expect(value(view, '备注').element.value).toBe('未提交')

  vi.mocked(library.packManga).mockResolvedValueOnce({
    path: book.packed_path, pages: 2, skipped: ['旧件清理失败'],
  })
  await click(view, '重新打包')
  expect(view.get('aside').text()).toContain('已打包')
  expect(view.get('aside').text()).toContain('旧件清理失败')
  expect(view.get('aside').text()).not.toContain('旧件归属冲突')
  expect(value(view, '整理状态').element.value).toBe('packed')
  expect(value(view, '备注').element.value).toBe('未提交')
})

const suggestion = { namespace: 'artist', name: 'homura', display_name: '![](https://example.invalid/icon)小暑', usage: 2 }

test('标签联想按译名选择并显示原名、使用数，保存后合并网站标签和未提交备注', async ({ onTestFinished }) => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  onTestFinished(() => { vi.useRealTimers() })
  const view = await openEditor()
  const name = value(view, '标签名称')
  vi.mocked(library.searchTags).mockResolvedValueOnce([suggestion])
  await name.trigger('focus')
  await name.setValue('小暑')
  await vi.advanceTimersByTimeAsync(250)
  const choice = view.get('[role="option"]')
  expect(choice.text()).toContain('artist: 小暑 (homura)')
  expect(choice.text()).toContain('2 本')
  expect(choice.text()).not.toContain('https://')
  expect(choice.find('img').exists()).toBe(false)
  await choice.trigger('click')
  expect(name.element.value).toBe('')
  expect(value(view, '命名空间').element.value).toBe('artist')
  expect(artistNames(view)).toContain('小暑 (homura)')
  await addTag(view, ' homura ')
  expect(view.text()).toContain('标签已存在')
  await value(view, '备注').setValue('待保存')
  vi.mocked(library.getDetail).mockResolvedValueOnce({ ...book, tags: [automatic] })
  await view.vm.refresh()
  expect(artistNames(view)).toContain('自动')
  expect(artistNames(view)).toContain('小暑 (homura)')
  vi.mocked(library.saveManga).mockImplementationOnce(async (_gid, patch) => ({
    ...book, notes: patch.notes ?? '', tags: (patch.tags ?? []).map(t => t.name === automatic.name
      ? automatic : { ...manual, ...t, display_name: suggestion.display_name }),
  }))
  await click(view, '保存修改')
  expect(view.get('aside').text()).toContain('标签尚未添加')
  expect(view.get('[aria-label="标为手动 artist:自动"]').text()).toBe('自动')
  expect(view.get('[aria-label="取消手动 artist:homura"]').text()).toBe('手动')
  expect(value(view, '备注').element.value).toBe('待保存')
  expect(view.text()).not.toContain('有未保存修改')
})

test('标签联想筛选库内自定义命名空间，忽略旧查询，键盘可选择原名或继续手动添加', async ({ onTestFinished }) => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  onTestFinished(() => { vi.useRealTimers() })
  const view = await openEditor()
  const name = value(view, '标签名称')
  const namespace = value(view, '命名空间')
  const late = deferred<library.TagSuggestion[]>()
  const custom = [
    { name: 'home', display_name: 'home', namespace: 'custom', usage: 0 },
    { name: 'homeland', display_name: null, namespace: 'custom', usage: 0 },
  ]
  vi.mocked(library.tagNamespaces).mockResolvedValue(['custom'])
  vi.mocked(library.searchTags).mockImplementation(async (q, ns) =>
    !ns ? late.promise : q === 'hom' && ns === 'custom' ? custom : [])
  await name.trigger('focus')
  await name.setValue(' hom ')
  await vi.advanceTimersByTimeAsync(250)
  await name.trigger('blur')
  await namespace.trigger('focus')
  await flushPromises()
  expect(view.find('datalist option[value="custom"]').exists()).toBe(true)
  await namespace.setValue('custom')
  await name.trigger('focus')
  await vi.advanceTimersByTimeAsync(250)
  late.resolve([suggestion])
  await flushPromises()
  const options = () => view.findAll('[role="option"]').map(o => o.text())
  expect(options()).toEqual(['home', 'homeland', '＋ 添加新标签 “hom”'])
  await name.trigger('keydown', { key: 'ArrowDown' })
  await name.trigger('keydown', { key: 'Enter' })
  expect(view.text()).toContain('custom:homeland')
  expect(options()).toEqual([])
  await name.setValue('hom')
  await vi.advanceTimersByTimeAsync(250)
  await name.trigger('keydown', { key: 'ArrowDown' })
  await name.trigger('keydown', { key: 'ArrowDown' })
  await name.trigger('keydown', { key: 'Enter' })
  expect(view.find('[aria-label="移除 custom:hom"]').exists()).toBe(true)
})

test('标签联想在查询中按 Escape 后保持关闭，搜索失败仍可提交手动名称', async ({ onTestFinished }) => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  onTestFinished(() => { vi.useRealTimers() })
  const view = await openEditor()
  const name = value(view, '标签名称')
  const late = deferred<library.TagSuggestion[]>()
  vi.mocked(library.searchTags).mockReturnValueOnce(late.promise).mockRejectedValueOnce(new Error('无法联想'))
  await name.trigger('focus')
  await name.setValue('hom')
  await vi.advanceTimersByTimeAsync(250)
  await name.trigger('keydown', { key: 'Escape' })
  late.resolve([suggestion])
  await flushPromises()
  expect(view.find('[role="listbox"]').exists()).toBe(false)
  expect(name.element.value).toBe('hom')
  await value(view, '命名空间').setValue('artist')
  await name.setValue('本地名称')
  await vi.advanceTimersByTimeAsync(250)
  await view.get('aside form').trigger('submit')
  expect(artistNames(view)).toContain('本地名称')
})

test('关闭详情时取消防抖，未完成的联想返回后不覆盖另一本的输入', async ({ onTestFinished }) => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  onTestFinished(() => { vi.useRealTimers() })
  const view = await openEditor()
  const late = deferred<library.TagSuggestion[]>()
  vi.mocked(library.searchTags).mockReturnValueOnce(late.promise).mockResolvedValueOnce([suggestion])
  await value(view, '标签名称').setValue('查询中')
  await vi.advanceTimersByTimeAsync(250)
  await value(view, '标签名称').setValue('还在输入')
  await click(view, '关闭详情')
  await vi.advanceTimersByTimeAsync(250)
  await click(view, '另一册')
  await click(view, '编辑')
  await value(view, '标签名称').setValue('小暑')
  await vi.advanceTimersByTimeAsync(250)
  late.resolve([])
  await flushPromises()
  expect(view.text()).toContain('小暑 (homura)')
  expect(value(view, '标签名称').element.value).toBe('小暑')
})

test('手动新增标签撞上同名刷新时，草稿和保存结果都保留手动来源', async () => {
  const view = await openEditor()
  await addTag(view, '手动')
  await click(view, '关闭详情')
  vi.mocked(library.getDetail).mockResolvedValueOnce({ ...book, tags: [{ ...manual, origin: 'exhentai' }, automatic] })
  await click(view, '原题')
  expect(artistNames(view)).toContain('自动')
  expect(view.find('[aria-label="标为手动 artist:手动"]').exists()).toBe(false)
  vi.mocked(library.saveManga).mockImplementationOnce(async (_, patch) => {
    const present = patch.original_tags?.some(t => t.name === manual.name)
    return { ...book, tags: [{ ...manual, origin: present ? 'exhentai' : 'manual' }, automatic] }
  })
  await click(view, '保存')
  await click(view, '编辑')
  expect(view.find('[aria-label="取消手动 artist:手动"]').exists()).toBe(true)
  expect(view.find('[aria-label="标为手动 artist:自动"]').exists()).toBe(true)
})

test('从详情打开已有目录，源缺失时仍可尝试打开旧件所在目录', async () => {
  const view = await open()
  const header = view.get('aside header')
  await header.get('[aria-label="打开源目录"]').trigger('click')
  expect(reveal).toHaveBeenCalledWith(book.source_path)
  await header.get('[aria-label="打开目标目录"]').trigger('click')
  expect(revealPacked).toHaveBeenCalledWith(book.gid)
  await click(view, '原站')
  expect(library.visitGallery).toHaveBeenCalledWith(book.gid)
  await click(view, '关闭详情')
  vi.mocked(library.getDetail).mockResolvedValueOnce({ ...book, source_exists: false, status: 'organized' })
  await click(view, '原题')
  expect(view.get('[aria-label="打开源目录"]').attributes('disabled')).toBeDefined()
  expect(view.get('[aria-label="打开目标目录"]').attributes('disabled')).toBeUndefined()
  vi.mocked(revealPacked).mockRejectedValueOnce(new Error('上次打包的目标目录已不存在'))
  await click(view, '目标目录')
  expect(view.get('aside header [role="alert"]').text()).toContain('目标目录已不存在')
})

test('点击整行查看未打包作品，支持复制整理后的文件名，缺少元数据时隐藏原站入口', async () => {
  const view = await open()
  vi.mocked(library.getDetail).mockResolvedValueOnce({ ...other, packed_path: '', has_token: false, final_title: '另一部', status: 'organized' })
  await view.findAll('tbody tr')[1].get('td').trigger('click')
  await flushPromises()
  expect(view.get('aside header').text()).not.toContain('原站')
  expect(view.get('[aria-label="打开目标目录"]').attributes('disabled')).toBeDefined()
  await click(view, '复制文件名')
  expect(Clipboard.SetText).toHaveBeenCalledWith('另一部.cbz')
  expect(view.text()).toContain('已复制文件名')
})

test('从列表定位再返回同一本，刷新详情和切换作品仍保留编辑器草稿', async () => {
  const view = await open()
  vi.mocked(library.loadTree).mockResolvedValue([{ name: '作者', status: 'packed', children: [
    { gid: book.gid, name: book.title, status: 'packed' },
  ] }])
  await click(view, '在树中定位')
  await click(view, '漫画列表')
  await click(view, '编辑')
  await value(view, '备注').setValue('返回列表后编辑')
  vi.mocked(library.getDetail).mockClear()
  await view.vm.refresh()
  expect(library.getDetail).toHaveBeenCalledWith(book.gid)
  await click(view, '另一册')
  await click(view, '原题')
  expect(value(view, '备注').element.value).toBe('返回列表后编辑')
})

const removal = {
  gid: book.gid, title: '已保存书名', root: '/书库', path: '/书库/旧目录/原题.cbz',
  warning: '找不到原件', confirmation: '第一次', permanent: false, removed: false,
}

test('列表详情核对登记包和唯一存本，取消不移除，确认刷新状态和入口且保留编辑草稿', async () => {
  HTMLDialogElement.prototype.showModal ??= function () { this.open = true }
  const view = await openEditor()
  await value(view, '备注').setValue('草稿')
  vi.mocked(library.prepareRemoval).mockResolvedValue(removal)
  await click(view, '移除当前 CBZ')
  expect(library.prepareRemoval).toHaveBeenCalledWith(book.gid)
  const dialog = view.get('dialog[open]')
  for (const text of [removal.title, book.gid, removal.root, removal.path, '可能是唯一存本', '找不到原件', '备注、标签和系列关联', '释放路径']) {
    expect(dialog.text()).toContain(text)
  }
  await click(view, '取消')
  expect(library.removeArchive).not.toHaveBeenCalled()
  expect(view.find('dialog[open]').exists()).toBe(false)
  await click(view, '移除当前 CBZ')
  vi.mocked(library.removeArchive).mockResolvedValue({ ...removal, removed: true })
  vi.mocked(library.getDetail).mockResolvedValue({ ...book, packed_path: '', status: 'organized' })
  await click(view, '确认移除')
  expect(library.removeArchive).toHaveBeenCalledWith(book.gid, '第一次')
  expect(library.searchManga).toHaveBeenCalled()
  expect(view.get('[aria-label="打开目标目录"]').attributes('disabled')).toBeDefined()
  expect(view.get('aside').text()).toContain('打包入库')
  expect(view.get('aside').text()).not.toContain('移除当前 CBZ')
  expect(value(view, '备注').element.value).toBe('草稿')
  expect(value(view, '整理状态').element.value).toBe('organized')
})

test('从目录树移除待重打的旧包，仅在目标盘不支持回收时另行确认永久删除', async () => {
  HTMLDialogElement.prototype.showModal ??= function () { this.open = true }
  const view = await open(true, { ...book, status: 'organized' })
  vi.mocked(library.loadTree).mockResolvedValue([{ name: '作者', status: 'organized', children: [
    { gid: book.gid, name: book.title, status: 'organized' },
  ] }])
  await click(view, '在树中定位')
  const permanent = { ...removal, permanent: true, confirmation: '第二次' }
  vi.mocked(library.prepareRemoval).mockResolvedValue(removal)
  vi.mocked(library.removeArchive).mockResolvedValue(permanent)
  await click(view, '移除当前 CBZ')
  await click(view, '确认移除')
  const dialog = view.get('dialog[open]')
  for (const text of [removal.path, '可能是唯一存本', '不支持回收', '永久删除', '无法撤销']) {
    expect(dialog.text()).toContain(text)
  }
  await click(view, '取消')
  expect(library.removeArchive).toHaveBeenCalledTimes(1)
  await click(view, '移除当前 CBZ')
  await click(view, '确认移除')
  vi.mocked(library.getDetail).mockResolvedValue({ ...book, packed_path: '', status: 'organized' })
  vi.mocked(library.removeArchive).mockResolvedValue({ ...permanent, removed: true })
  await click(view, '永久删除')
  expect(library.removeArchive).toHaveBeenLastCalledWith(book.gid, '第二次')
  expect(view.get('aside').text()).toContain('已永久删除')
  expect(library.loadTree).toHaveBeenCalledTimes(2)
})

test('只读、未打包和保存中不允许移除，回收失败提示文件去向和登记状态', async () => {
  HTMLDialogElement.prototype.showModal ??= function () { this.open = true }
  expect((await open(false)).text()).not.toContain('移除当前 CBZ')
  expect((await open(true, { ...book, packed_path: '' })).text()).not.toContain('移除当前 CBZ')
  const view = await openEditor()
  const pending = deferred<library.Detail>()
  vi.mocked(library.saveManga).mockReturnValueOnce(pending.promise)
  await value(view, '备注').setValue('保存')
  await click(view, '保存修改')
  await click(view, '移除当前 CBZ')
  expect(library.prepareRemoval).not.toHaveBeenCalled()
  pending.resolve(book)
  await flushPromises()
  vi.mocked(library.prepareRemoval).mockResolvedValue(removal)
  vi.mocked(library.removeArchive).mockRejectedValue(new Error('回收失败，原登记保留。请核对 /书库/旧包.cbz'))
  await click(view, '移除当前 CBZ')
  await click(view, '确认移除')
  expect(view.get('[role=alert]').text()).toContain('原登记保留。请核对 /书库/旧包.cbz')
  expect(view.text()).not.toContain('永久删除')
})
