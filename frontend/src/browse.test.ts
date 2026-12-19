import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { expect, test, vi } from 'vitest'
import * as library from './library'
import { getSeries } from './series'
import LibraryBrowser from './LibraryBrowser.vue'

vi.mock('./library', () => ({
  searchManga: vi.fn(), searchByTag: vi.fn(), getDetail: vi.fn(), loadTree: vi.fn(),
}))
vi.mock('./series', () => ({ getSeries: vi.fn() }))

const a: library.Manga = {
  gid: 'ehv:1', status: 'organized', title: '原题', final_title: '四季', has_token: false,
  category: '漫画', language: '中文', updated_at: '2026-01-01T12:30:00',
}
const b: library.Manga = { ...a, gid: 'ehv:2', title: '另一册', final_title: '', status: 'packed' }
const page = {
  name: 'test.db', total: 2, page: 1, page_size: 20, items: [a, b],
  stats: { total: 2, pending: 0, organized: 1, packed: 1, error: 0 },
}

async function click(wrapper: VueWrapper, text: string) {
  const button = wrapper.findAll('button').find(el => el.text().includes(text))
  expect(button, text).toBeDefined()
  await button!.trigger('click')
  await flushPromises()
}

test('列表显示首次添加到整理库的本地时间，缺失时不拿更新时间代替', () => {
  const created_at = '2021-12-30T23:45:00.123456Z'
  const initial = { ...page, items: [{ ...a, created_at }, b] }
  const view = mount(LibraryBrowser, { props: { initial } })
  const list = view.get('[aria-label="漫画列表"]')
  expect(list.get('th[aria-sort="descending"]').text()).toBe('添加时间 ↓')
  const times = list.findAll('tbody td:last-child').map(cell => cell.text())
  const added = new Date(created_at).toLocaleString('zh-CN', {
    year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
  })
  expect(times).toEqual([added, '-'])
  view.unmount()
})

test('从全库统计筛选后回到第一页，搜索无结果时仍可清除条件', async () => {
  const initial = { ...page, page: 2, page_size: 1, items: [b] }
  vi.mocked(library.searchManga).mockImplementation(async (number, title, status) => {
    const items = [a, b].filter(m => (!status || m.status === status) && m.title.includes(title))
    return { ...page, page: number, total: items.length, items: items.slice((number - 1) * 20) }
  })
  const wrapper = mount(LibraryBrowser, { props: { initial } })
  expect(wrapper.text()).toContain('2 / 2')
  await click(wrapper, '已整理')
  expect(wrapper.text()).toContain('1 / 1')
  expect(wrapper.get('footer').text()).toContain('筛选结果 1 本')
  expect(wrapper.text()).toContain('四季')
  expect(wrapper.text()).not.toContain('另一册')
  await wrapper.get('input[type="search"]').setValue('100%_')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.text()).toContain('没有匹配的漫画')
  expect(wrapper.get('[aria-label="仪表盘"]').text()).toMatch(/已入库\s*1/)
  await click(wrapper, '清除筛选')
  expect(wrapper.get('footer').text()).toContain('共 2 本')
  expect(wrapper.text()).toContain('另一册')
})

test('状态筛选或清除失败时，页脚和选中状态仍对应上次成功返回的列表', async () => {
  const api = vi.mocked(library.searchManga)
  const first = deferred<library.Page>()
  api.mockReturnValueOnce(first.promise)
  const view = mount(LibraryBrowser, { props: { initial: page } })
  const count = () => view.get('footer').text()
  const active = () => view.get('[aria-label="仪表盘"] [aria-pressed="true"]').text()
  await click(view, '已整理')
  expect(count()).not.toContain('筛选结果 2 本')
  first.resolve({ ...page, total: 1, items: [a] })
  await flushPromises()
  expect(count()).toContain('筛选结果 1 本')
  api.mockRejectedValueOnce(new Error('读取失败'))
  await click(view, '清除筛选')
  expect(view.get('[role="alert"]').text()).toContain('读取失败')
  expect(active()).toContain('已整理')
  expect(count()).toContain('筛选结果 1 本')
  api.mockResolvedValueOnce(page)
  await click(view, '清除筛选')
  api.mockRejectedValueOnce(new Error('读取失败'))
  await click(view, '已整理')
  expect(active()).toContain('全部漫画')
  expect(count()).toContain('共 2 本')
  view.unmount()
})

test('清除关键词失败后，刷新仍能看见原搜索条件，保留请求期间新输入的内容', async () => {
  const api = vi.mocked(library.searchManga)
  api.mockResolvedValue({ ...page, total: 1, items: [a] })
  const view = mount(LibraryBrowser, { props: { initial: page } })
  const input = view.get<HTMLInputElement>('[aria-label="搜索标题"]')
  await input.setValue('四季')
  await view.get('form').trigger('submit')
  await flushPromises()
  api.mockRejectedValueOnce(new Error('读取失败'))
  await click(view, '清除筛选')
  await view.vm.refresh()
  expect(api).toHaveBeenLastCalledWith(1, '四季', '')
  expect(input.element.value).toBe('四季')
  api.mockImplementationOnce(async () => {
    await input.setValue('新输入')
    throw new Error('读取失败')
  })
  await click(view, '清除筛选')
  expect(input.element.value).toBe('新输入')
  view.unmount()
})

const detail = {
  ...a, title_japanese: '原題', sub_title: '夏秋', notes: '尚未重打', target_folder: '作者',
  source_path: '旧目录', source_exists: false, packed_path: '作者/四季.cbz', is_special: false,
  tags: [{ id: 8, name: 'alpha', display_name: '甲', namespace: 'artist', origin: 'manual' }],
  series: [{ id: 42, name: '四季', chapter: '2-3' }],
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { resolve, promise }
}

test('快速切换列表作品时只保留最后选中的详情和缺源提示', async () => {
  const late = deferred<library.Detail>()
  vi.mocked(library.getDetail).mockImplementation(async gid => gid === b.gid ? late.promise : detail)
  const wrapper = mount(LibraryBrowser, { props: { initial: page } })
  await click(wrapper, '另一册')
  await click(wrapper, '四季')
  late.resolve({ ...detail, ...b, notes: '迟到的备注' })
  await flushPromises()
  const text = wrapper.get('[aria-label="漫画详情"]').text()
  for (const value of ['原题', '原題', '夏秋', '尚未重打', '待重打', '作者/四季.cbz', '2-3', '甲', 'alpha', '手动', '源目录不存在', '缺少 EhViewer 元数据']) {
    expect(text).toContain(value)
  }
  expect(text).not.toContain('迟到的备注')
  await click(wrapper, '关闭详情')
  expect(wrapper.text()).not.toContain('尚未重打')
})

test('从目录树打开同一详情，切到空系列时旧作品的迟到结果不会重开详情', async () => {
  const late = deferred<library.Detail>()
  vi.mocked(library.getDetail).mockImplementation(async gid => gid === b.gid ? late.promise : detail)
  vi.mocked(library.loadTree).mockResolvedValue([
    { name: '待整理', status: '' },
    { name: '作者', status: 'organized', children: [
      { name: '四季', status: 'organized', series_id: 42, children: [
        { gid: a.gid, name: 'Ch.2-3 夏秋', status: a.status, ambiguous: true },
        { gid: b.gid, name: 'SP01 附录', status: b.status, is_special: true },
      ] },
      { name: '空系列', status: '', series_id: 43 },
    ] },
  ])
  const wrapper = mount(LibraryBrowser, { props: { initial: page } })
  await click(wrapper, '目录树')
  await click(wrapper, '作者')
  await click(wrapper, '四季')
  expect(wrapper.text()).toContain('多作者')
  expect(wrapper.text()).toContain('特典')
  await click(wrapper, 'Ch.2-3')
  expect(wrapper.get('[aria-label="漫画详情"]').text()).toContain('尚未重打')
  await click(wrapper, 'SP01')
  await click(wrapper, '空系列')
  late.resolve({ ...detail, ...b, notes: '迟到的备注' })
  await flushPromises()
  expect(wrapper.text()).not.toContain('迟到的备注')
  expect(wrapper.find('[aria-label="漫画详情"]').exists()).toBe(false)
  expect(wrapper.text()).toContain('暂无成员')
})

test('只读详情使用和目录树一致的特典编号', async () => {
  const special = { ...detail, is_special: true, series: [{ id: 42, name: '四季', chapter: '1', label: 'SP01' }] }
  vi.mocked(library.getDetail).mockResolvedValueOnce(special)
  const wrapper = mount(LibraryBrowser, { props: { initial: page } })
  await click(wrapper, '四季')
  expect(wrapper.get('[aria-label="漫画详情"]').text()).toContain('SP01')
})

const folders: library.TreeNode[] = [
  { name: '作者', status: 'error', children: [
    { name: '春夏', series_id: 42, status: 'organized', children: [
      { name: 'Ch.2 春', gid: a.gid, status: 'organized' },
      { name: 'Ch.3 夏', gid: b.gid, status: 'packed' },
    ] },
    { name: '合集', series_id: 43, status: 'organized', children: [
      { name: 'Ch.1 春', gid: a.gid, status: 'organized' },
    ] },
    { name: '秋', gid: 'ehv:3', status: 'error' },
  ] },
  { name: '社团', status: 'packed', children: [
    { name: '合集', series_id: 43, status: 'packed', children: [
      { name: 'Ch.2 冬', gid: 'ehv:4', status: 'packed' },
    ] },
  ] },
]

test('从列表点作者后精确查全库，翻页、刷新和状态筛选保留标签，清除后恢复普通搜索', async () => {
  const key = { namespace: 'artist', name: 'alpha' }
  const ordinary = vi.mocked(library.searchManga).mockClear().mockResolvedValue(page)
  const exact = vi.mocked(library.searchByTag).mockClear().mockImplementation(async (number, _, status) => {
    const items = [a, b].filter(item => !status || item.status === status)
    return { ...page, total: items.length, page: number, page_size: 1, items: items.slice(number - 1, number) }
  })
  vi.mocked(library.getDetail).mockResolvedValue(detail)
  const view = mount(LibraryBrowser, { props: { initial: { ...page, writable: true } } })
  await view.get('[aria-label="搜索标题"]').setValue('旧关键词')
  await click(view, '已整理')
  await click(view, '四季')
  await view.get('button[aria-label="查找 artist:alpha"]').trigger('click')
  await flushPromises()
  expect(exact).toHaveBeenCalledWith(1, key, '')
  expect(view.find('aside').exists()).toBe(false)
  expect(view.get('[aria-label="标签筛选"]').text()).toContain('作者 · 甲 (alpha)')
  expect(view.text()).toContain('1 / 2')
  await click(view, '下一页')
  expect(view.text()).toContain('另一册')
  await view.vm.refresh()
  expect(exact.mock.calls.slice(1)).toEqual([[2, key, ''], [2, key, '']])
  await click(view, '已入库')
  expect(exact).toHaveBeenLastCalledWith(1, key, 'packed')
  expect(view.text()).toContain('1 / 1')
  await click(view, '清除筛选')
  expect(view.find('[aria-label="标签筛选"]').exists()).toBe(false)
  expect(view.get<HTMLInputElement>('[aria-label="搜索标题"]').element.value).toBe('')
  expect(ordinary.mock.calls).toEqual([[1, '旧关键词', 'organized'], [1, '', '']])
  view.unmount()
})

test('从树里点同名社团切回列表，保留树筛选，清除后迟到的标签结果不会覆盖普通列表', async () => {
  const late = deferred<library.Page>()
  const exact = vi.mocked(library.searchByTag).mockClear().mockReturnValueOnce(late.promise)
  vi.mocked(library.searchManga).mockResolvedValue(page)
  vi.mocked(library.loadTree).mockResolvedValue(folders)
  vi.mocked(library.getDetail).mockResolvedValue({
    ...detail, tags: [...detail.tags, { ...detail.tags[0], id: 9, namespace: 'group', display_name: '甲社' }],
  })
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '四季')
  await click(view, '目录树')
  await view.get('[aria-label="搜索目录树"]').setValue(a.gid)
  await view.get('[aria-label="目录树状态"]').setValue('organized')
  await click(view, 'Ch.1 春')
  await view.get('button[aria-label="查找 group:alpha"]').trigger('click')
  expect(exact).toHaveBeenCalledWith(1, { namespace: 'group', name: 'alpha' }, '')
  expect(view.find('aside').exists()).toBe(false)
  expect(view.find('[aria-label="漫画列表"]').exists()).toBe(false)
  expect(view.get('[aria-label="标签筛选"]').text()).toContain('社团 · 甲社 (alpha)')
  await click(view, '清除筛选')
  late.resolve({ ...page, total: 0, items: [] })
  await flushPromises()
  expect(view.get('[aria-label="漫画列表"]').text()).toContain('另一册')
  await click(view, '目录树')
  expect(view.get<HTMLInputElement>('[aria-label="搜索目录树"]').element.value).toBe(a.gid)
  expect(view.get<HTMLSelectElement>('[aria-label="目录树状态"]').element.value).toBe('organized')
  view.unmount()
})

test('列表内可改查语言、Cosplayer 和其他标签，查询失败时不显示上一个标签的结果', async () => {
  const tags = ['language', 'cosplayer', 'character'].map((namespace, id) => ({
    ...detail.tags[0], id: id + 1, namespace,
  }))
  vi.mocked(library.getDetail).mockResolvedValue({ ...detail, tags })
  vi.mocked(library.searchManga).mockResolvedValue(page)
  const exact = vi.mocked(library.searchByTag).mockClear().mockResolvedValue(page)
  const view = mount(LibraryBrowser, { props: { initial: page } })
  for (const { namespace, name } of tags) {
    if (namespace === 'character') exact.mockRejectedValueOnce(new Error('无法读取整理库'))
    await click(view, '四季')
    await view.get(`button[aria-label="查找 ${namespace}:${name}"]`).trigger('click')
    await flushPromises()
    expect(exact).toHaveBeenLastCalledWith(1, { namespace, name }, '')
  }
  expect(view.get('[role="alert"]').text()).toContain('无法读取整理库')
  expect(view.find('[aria-label="漫画列表"]').exists()).toBe(false)
  await click(view, '清除筛选')
  expect(view.get('[aria-label="漫画列表"]').text()).toContain('四季')
  view.unmount()
})

test('目录树按完整 GID 临时展开路径，纯数字仍能匹配标题，状态筛选仍生效', async () => {
  vi.mocked(library.loadTree).mockResolvedValue(folders)
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '目录树')
  const tree = view.get('[aria-label="漫画目录树"]')
  const search = view.get('[aria-label="搜索目录树"]')
  const rows = () => tree.findAll('[data-gid]').map(row => row.attributes('title'))
  await search.setValue('2')
  expect(rows()).toEqual(['Ch.2 春', 'Ch.3 夏'])
  expect(tree.get('[data-gid="ehv:2"]').text()).toContain('ehv:2')
  expect(tree.get('[data-gid="ehv:1"]').text()).not.toContain('ehv:1')
  await search.setValue(' EHV:2 ')
  expect(rows()).toEqual(['Ch.3 夏'])
  expect(view.find('[aria-label="漫画详情"]').exists()).toBe(false)
  await view.get('[aria-label="目录树状态"]').setValue('organized')
  expect(rows()).toEqual([])
  expect(tree.text()).toContain('没有匹配的目录或漫画')
  await click(view, '清除筛选')
  expect(tree.get('button[title="作者"]').attributes('aria-expanded')).toBe('false')
  view.unmount()
})

test('编号过滤后从系列查看其他成员时，定位的路径仍然展开', async () => {
  vi.mocked(library.loadTree).mockResolvedValue(folders)
  vi.mocked(library.getDetail).mockResolvedValue(detail)
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '目录树')
  await view.get('[aria-label="搜索目录树"]').setValue('ehv:2')
  await click(view, '春夏')
  await view.get('button[aria-label="查看 Ch.2 春"]').trigger('click')
  await flushPromises()
  expect(view.get('button[aria-current="true"]').attributes('title')).toBe('Ch.2 春')
  view.unmount()
})

test('同一作品的多条路径各自保留手动展开和折叠，刷新后清除 GID 只收起临时路径', async () => {
  vi.mocked(library.loadTree).mockImplementation(async () => structuredClone(folders))
  vi.mocked(library.searchManga).mockResolvedValue(page)
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '目录树')
  await click(view, '作者')
  await click(view, '春夏')
  const search = view.get('[aria-label="搜索目录树"]')
  const expanded = (title: string) => view.get(`button[title="${title}"]`).attributes('aria-expanded')
  await search.setValue(a.gid)
  expect(expanded('合集')).toBe('true')
  await click(view, '合集')
  await view.vm.refresh()
  expect(expanded('合集')).toBe('false')
  expect(expanded('春夏')).toBe('true')
  await search.setValue('')
  await search.setValue(a.gid)
  expect(expanded('合集')).toBe('true')
  await search.setValue('')
  expect(expanded('合集')).toBe('false')
  expect(expanded('春夏')).toBe('true')
  view.unmount()
})

test('清除 GID 收起临时展开的目录，手动打开的系列保留到主动折叠目录', async () => {
  vi.mocked(library.loadTree).mockImplementation(async () => structuredClone(folders))
  vi.mocked(library.searchManga).mockResolvedValue(page)
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '目录树')
  const search = view.get('[aria-label="搜索目录树"]')
  const expanded = (title: string) => view.get(`button[title="${title}"]`).attributes('aria-expanded')
  await search.setValue(a.gid)
  await click(view, '春夏')
  await click(view, '春夏')
  await search.setValue('')
  expect(expanded('作者')).toBe('false')
  await view.vm.refresh()
  await click(view, '作者')
  expect(expanded('春夏')).toBe('true')
  expect(expanded('合集')).toBe('false')
  await click(view, '作者')
  await click(view, '作者')
  expect(expanded('春夏')).toBe('false')
  view.unmount()
})

test('跨目录的同一系列独立展开，刷新保留所在目录和当前选择', async () => {
  vi.mocked(library.loadTree).mockImplementation(async () => structuredClone(folders))
  vi.mocked(library.searchManga).mockResolvedValue(page)
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '目录树')
  await click(view, '作者')
  await click(view, '社团')
  const series = () => view.findAll('button[title="合集"]')
  await series()[1].trigger('click')
  await view.vm.refresh()
  expect(series().map(row => row.attributes('aria-expanded'))).toEqual(['false', 'true'])
  expect(series()[1].attributes('aria-current')).toBe('true')
  view.unmount()
})

test.each([false, true])('从列表定位后展开路径并滚动，刷新不抢回选择，可写 %s', async writable => {
  const scroll = vi.fn()
  const original = HTMLElement.prototype.scrollIntoView
  HTMLElement.prototype.scrollIntoView = scroll
  try {
    vi.mocked(library.loadTree).mockImplementation(async () => structuredClone(folders))
    vi.mocked(library.getDetail).mockClear().mockResolvedValue(detail)
    vi.mocked(library.searchManga).mockResolvedValue(page)
    const view = mount(LibraryBrowser, { props: { initial: { ...page, writable } } })
    await click(view, '目录树')
    await view.get('[aria-label="搜索目录树"]').setValue('冬')
    await click(view, '漫画列表')
    await click(view, '四季')
    await click(view, '在树中定位')
    const current = () => view.get('button[aria-current="true"]')
    expect(current().attributes('title')).toBe('Ch.2 春')
    expect(scroll.mock.contexts).toContain(current().element)
    expect(view.get('button[title="合集"]').attributes('aria-expanded')).toBe('false')
    expect(view.get('[aria-label="漫画详情"]').text()).toContain(a.gid)
    expect(view.get('aside header').text()).toContain('在树中定位')
    await click(view, '社团')
    await view.vm.refresh()
    expect(current().attributes('title')).toBe('社团')
    expect(view.find('aside').exists()).toBe(false)
    view.unmount()
  } finally {
    HTMLElement.prototype.scrollIntoView = original
  }
})

test.each([['organized', 'organized'], ['packed', '']])('从列表定位同一本时优先匹配关键词的系列，仅清除冲突的状态 %s', async (status, expected) => {
  vi.mocked(library.loadTree).mockResolvedValue(folders)
  vi.mocked(library.getDetail).mockResolvedValue(detail)
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '目录树')
  await view.get('[aria-label="搜索目录树"]').setValue('Ch.1 春')
  await view.get('[aria-label="目录树状态"]').setValue(status)
  await click(view, '漫画列表')
  await click(view, '四季')
  await click(view, '在树中定位')
  expect(view.get('button[aria-current="true"]').attributes('title')).toBe('Ch.1 春')
  expect(view.get<HTMLInputElement>('[aria-label="搜索目录树"]').element.value).toBe('Ch.1 春')
  expect(view.get<HTMLSelectElement>('[aria-label="目录树状态"]').element.value).toBe(expected)
  view.unmount()
})

test('树内重复定位保留当前系列和编辑草稿，仅清除挡住该漫画的筛选', async ({ onTestFinished }) => {
  const scroll = vi.fn()
  const original = HTMLElement.prototype.scrollIntoView
  HTMLElement.prototype.scrollIntoView = scroll
  onTestFinished(() => { HTMLElement.prototype.scrollIntoView = original })
  vi.mocked(library.loadTree).mockResolvedValue(folders)
  vi.mocked(library.getDetail).mockClear().mockResolvedValue(detail)
  const view = mount(LibraryBrowser, { props: { initial: { ...page, writable: true } } })
  await click(view, '目录树')
  const search = view.get<HTMLInputElement>('[aria-label="搜索目录树"]')
  const status = view.get<HTMLSelectElement>('[aria-label="目录树状态"]')
  await search.setValue(a.gid)
  await click(view, 'Ch.1 春')
  await click(view, '编辑')
  await view.get('[aria-label="备注"]').setValue('未保存的草稿')
  const panel = view.get('aside').element
  async function locate(keyword: string, state: string) {
    scroll.mockClear()
    await click(view, '在树中定位')
    const current = view.get('button[aria-current="true"]')
    expect(current.attributes('title')).toBe('Ch.1 春')
    expect(scroll.mock.contexts).toEqual([current.element])
    expect(scroll).toHaveBeenCalledWith({ block: 'center' })
    expect(search.element.value).toBe(keyword)
    expect(status.element.value).toBe(state)
    expect(view.get('aside').element).toBe(panel)
    expect(view.get<HTMLTextAreaElement>('[aria-label="备注"]').element.value).toBe('未保存的草稿')
  }
  await locate(a.gid, '')
  await search.setValue('')
  expect(view.get('button[title="合集"]').attributes('aria-expanded')).toBe('true')
  await status.setValue('organized')
  await search.setValue('Ch.2 春')
  await locate('', 'organized')
  await search.setValue('春')
  await status.setValue('packed')
  await locate('春', '')
  expect(library.getDetail).toHaveBeenCalledTimes(1)
  view.unmount()
})

test('目录树宽度支持键盘调整，切换视图后保留并可还原', async () => {
  vi.mocked(library.loadTree).mockResolvedValue(folders)
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '目录树')
  const divider = () => view.get('[aria-label="目录树宽度"]')
  const original = Number(divider().attributes('aria-valuenow'))
  await divider().trigger('keydown', { key: 'ArrowRight' })
  expect(Number(divider().attributes('aria-valuenow'))).toBeGreaterThan(original)
  await click(view, '漫画列表')
  await click(view, '目录树')
  expect(Number(divider().attributes('aria-valuenow'))).toBeGreaterThan(original)
  await divider().trigger('dblclick')
  expect(Number(divider().attributes('aria-valuenow'))).toBe(original)
  view.unmount()
})

test.each([false, true])('目录和系列本数按全部成员去重，筛选不缩小统计范围，可写 %s', async writable => {
  vi.mocked(library.loadTree).mockResolvedValue(folders)
  const view = mount(LibraryBrowser, { props: { initial: { ...page, writable } } })
  await click(view, '目录树')
  await view.get('[aria-label="搜索目录树"]').setValue('春')
  await click(view, '作者')
  const tree = view.get('[aria-label="漫画目录树"]')
  expect(tree.get('button[title="作者"]').text()).toContain('3 本')
  expect(tree.get('button[title="春夏"]').text()).toContain('2 本')
  expect(tree.get('button[title="合集"]').text()).toContain('1 本')
  const summary = view.get('[aria-label="目录统计"]').text()
  expect(summary).toMatch(/共 3 本.*待整理\s*0.*已整理\s*1.*已入库\s*1.*有错误\s*1/)
  expect(view.findAll('input[type="checkbox"]')).toHaveLength(writable ? 3 : 0)
  view.unmount()
})

test.each([['春', a.gid, 'Ch.1 春'], ['冬', 'ehv:4', 'Ch.2 冬']])('从系列成员打开%s，优先当前系列并支持跨目录', async (title, gid, row) => {
  vi.mocked(library.loadTree).mockImplementation(async () => structuredClone(folders))
  vi.mocked(library.searchManga).mockResolvedValue(page)
  vi.mocked(library.getDetail).mockClear().mockResolvedValue({ ...detail, gid })
  vi.mocked(getSeries).mockResolvedValue({
    id: 43, name: '合集', target_folder: '', description: '', cross_folder: true, count: 1,
    members: [{ gid, title, chapter: '1', sort_order: 1, sp: '', is_special: false }],
  })
  const view = mount(LibraryBrowser, { props: { initial: { ...page, writable: true } } })
  await click(view, '目录树')
  await view.get('[aria-label="搜索目录树"]').setValue('合集')
  await click(view, '作者')
  await click(view, '合集')
  await view.get('button[aria-label="查看 ' + title + '"]').trigger('click')
  await flushPromises()
  expect(view.get<HTMLInputElement>('[aria-label="搜索目录树"]').element.value).toBe('')
  expect(view.get('button[aria-current="true"]').attributes('title')).toBe(row)
  expect(library.getDetail).toHaveBeenCalledWith(gid)
  await view.vm.refresh()
  expect(view.get('button[aria-current="true"]').attributes('title')).toBe(row)
  view.unmount()
})

test('只读库可在右侧打开系列成员，不调用工作库的系列管理接口', async () => {
  vi.mocked(library.loadTree).mockResolvedValue(folders)
  vi.mocked(library.getDetail).mockResolvedValue(detail)
  vi.mocked(getSeries).mockClear()
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '目录树')
  await click(view, '作者')
  await click(view, '合集')
  await view.get('[aria-label="搜索目录树"]').setValue('Ch.2 春')
  expect(view.get('[aria-label="系列详情"]').text()).not.toContain('管理系列')
  await view.get('button[aria-label="查看 Ch.1 春"]').trigger('click')
  await flushPromises()
  expect(view.get('button[aria-current="true"]').attributes('title')).toBe('Ch.1 春')
  expect(view.get('[aria-label="漫画详情"]').text()).toContain(a.gid)
  expect(getSeries).not.toHaveBeenCalled()
  view.unmount()
})

test('目录树即时查找各标题和系列，保留原有展开、选择和独立的列表筛选', async () => {
  const load = vi.mocked(library.loadTree).mockClear().mockResolvedValue([
    { name: '待整理', status: '' },
    { name: '作者', status: 'error', children: [
      { name: '四季', series_id: 42, status: 'organized', children: [
        { name: 'Ch.2-3', gid: a.gid, status: a.status, search_titles: ['ORIGINAL', '原題', '整理名', '夏秋'] },
        { name: 'SP01', gid: b.gid, status: b.status },
      ] },
      { name: '另一部', status: 'error', gid: 'ehv:3' },
    ] },
    { name: '_unknown', status: 'packed', children: [{ name: '单本', gid: 'ehv:4', status: 'packed' }] },
  ])
  const list = vi.mocked(library.searchManga).mockClear()
  vi.mocked(library.getDetail).mockClear().mockResolvedValue(detail)
  const view = mount(LibraryBrowser, { attachTo: document.body, props: { initial: page } })
  await view.get('[aria-label="搜索标题"]').setValue('列表关键词')
  await click(view, '目录树')
  expect(view.find('[aria-label="仪表盘"]').exists()).toBe(false)
  const tree = view.get('[aria-label="漫画目录树"]')
  const search = view.get('[aria-label="搜索目录树"]')
  const status = view.get('[aria-label="目录树状态"]')
  const visible = () => tree.findAll('button[title]').filter(row => row.isVisible()).map(row => row.attributes('title'))
  await search.setValue('未分组')
  expect(visible()).toEqual(['_unknown'])
  await search.setValue('作者')
  expect(visible()).toEqual(['作者'])
  await click(view, '作者')
  await search.setValue('四季')
  expect(visible()).toEqual(['作者', '四季'])
  await click(view, '四季')
  for (const query of ['original', '原題', '整理名', '夏秋', 'ch.2']) {
    await search.setValue(query)
    expect(visible()).toEqual(['作者', '四季', 'Ch.2-3'])
  }
  expect(library.getDetail).not.toHaveBeenCalled()
  await click(view, 'Ch.2-3')
  await status.setValue('packed')
  expect(visible()).toEqual(['作者', '四季'])
  await search.setValue('')
  expect(visible()).toEqual(['作者', '四季', 'SP01', '_unknown'])
  await status.setValue('error')
  expect(visible()).toEqual(['作者', '另一部'])
  await status.setValue('pending')
  expect(visible()).toEqual([])
  expect(tree.text()).toContain('没有匹配的目录或漫画')
  expect(view.get('[aria-label="漫画详情"]').text()).toContain('尚未重打')
  await click(view, '清除筛选')
  expect(visible()).toEqual(['待整理', '作者', '四季', 'Ch.2-3', 'SP01', '另一部', '_unknown'])
  expect(tree.get('[aria-current="true"]').text()).toContain('Ch.2-3')
  expect(load).toHaveBeenCalledTimes(1)
  expect(list).not.toHaveBeenCalled()
  await click(view, '漫画列表')
  expect(view.get('[aria-label="仪表盘"]').text()).toMatch(/全部漫画\s*2/)
  expect(view.get<HTMLInputElement>('[aria-label="搜索标题"]').element.value).toBe('列表关键词')
  view.unmount()
})

test('按标签原名和译名筛选漫画，保留折叠状态且只匹配同一本的状态', async () => {
  const nodes = structuredClone(folders)
  const tags = ['Alpha', '画师甲', 'Circle X', '社团乙', 'Cosplay C', '角色丙', '100%_summer', '盛夏']
  for (const series of nodes[0].children!.slice(0, 2)) series.children![0].search_tags = tags
  vi.mocked(library.loadTree).mockResolvedValue(nodes)
  vi.mocked(library.getDetail).mockClear()
  const view = mount(LibraryBrowser, { attachTo: document.body, props: { initial: page } })
  await click(view, '目录树')
  const tree = view.get('[aria-label="漫画目录树"]')
  const search = view.get('[aria-label="搜索目录树"]')
  const visible = () => tree.findAll('button[title]').filter(row => row.isVisible()).map(row => row.attributes('title'))
  await search.setValue('盛夏')
  expect(visible()).toEqual(['作者'])
  await click(view, '作者')
  await click(view, '春夏')
  await click(view, '合集')
  for (const query of ['alpha', '画师甲', 'CIRCLE', '社团乙', 'play c', '角色丙', '%_', '盛夏']) {
    await search.setValue(query)
    expect(visible()).toEqual(['作者', '春夏', 'Ch.2 春', '合集', 'Ch.1 春'])
  }
  await view.get('[aria-label="目录树状态"]').setValue('packed')
  expect(tree.text()).toContain('没有匹配的目录或漫画')
  vi.mocked(library.searchManga).mockResolvedValue(page)
  const refreshed = structuredClone(folders)
  refreshed[0].children![0].children![1].search_tags = ['盛夏']
  vi.mocked(library.loadTree).mockResolvedValue(refreshed)
  await view.vm.refresh()
  expect(visible()).toEqual(['作者', '春夏', 'Ch.3 夏'])
  await view.get('[aria-label="目录树状态"]').setValue('')
  expect(visible()).toEqual(['作者', '春夏', 'Ch.3 夏'])
  expect(library.getDetail).not.toHaveBeenCalled()
  view.unmount()
})
