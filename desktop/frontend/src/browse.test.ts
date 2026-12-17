import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { expect, test, vi } from 'vitest'
import * as library from './library'
import LibraryBrowser from './LibraryBrowser.vue'

vi.mock('./library', () => ({
  searchManga: vi.fn(), getDetail: vi.fn(), loadTree: vi.fn(),
}))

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
