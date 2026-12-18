import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { expect, test, vi } from 'vitest'
import * as library from './library'
import { getSeries } from './series'
import LibraryBrowser from './LibraryBrowser.vue'

vi.mock('./library', () => ({
  searchManga: vi.fn(), getDetail: vi.fn(), loadTree: vi.fn(),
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
  expect(wrapper.text()).toContain('四季')
  expect(wrapper.text()).not.toContain('另一册')
  await wrapper.get('input[type="search"]').setValue('100%_')
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  expect(wrapper.text()).toContain('没有匹配的漫画')
  expect(wrapper.get('[aria-label="仪表盘"]').text()).toMatch(/已入库\s*1/)
  await click(wrapper, '清除筛选')
  expect(wrapper.text()).toContain('另一册')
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
    await click(view, '社团')
    await view.vm.refresh()
    expect(current().attributes('title')).toBe('社团')
    expect(view.find('aside').exists()).toBe(false)
    view.unmount()
  } finally {
    HTMLElement.prototype.scrollIntoView = original
  }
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
  await click(view, '查看')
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
  await view.get('button[aria-label="查看 Ch.1 春"]').trigger('click')
  await flushPromises()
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
  expect(view.get<HTMLInputElement>('[aria-label="搜索标题"]').element.value).toBe('列表关键词')
  view.unmount()
})
