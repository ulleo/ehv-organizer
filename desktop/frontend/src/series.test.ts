import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { expect, test, vi } from 'vitest'
import * as library from './library'
import * as series from './series'
import LibraryBrowser from './LibraryBrowser.vue'

vi.mock('./library', () => ({
  searchManga: vi.fn(), getDetail: vi.fn(), loadTree: vi.fn(), saveManga: vi.fn(),
}))
vi.mock('./series', () => ({
  createSeries: vi.fn(), listSeries: vi.fn(), addMembers: vi.fn(), getSeries: vi.fn(),
  updateSeries: vi.fn(), deleteSeries: vi.fn(), removeMember: vi.fn(), setChapter: vi.fn(),
}))

const manga: library.Detail = {
  gid: 'ehv:1', status: 'packed', title: '春', final_title: '', has_token: true,
  category: '', language: '', updated_at: '2026-01-01T00:00:00',
  title_japanese: '', sub_title: '', notes: '', target_folder: '作者',
  source_path: '源', source_exists: true, packed_path: '作者/春.cbz', is_special: false, tags: [], series: [],
}
const initial: library.Page = {
  name: 'test.db', writable: true, total: 1, page: 1, page_size: 20, items: [manga],
  stats: { total: 1, packed: 1, organized: 0, pending: 0, error: 0 },
}

async function click(view: VueWrapper, label: string) {
  const button = view.findAll('button').find(el => el.text().includes(label))
  expect(button, label).toBeDefined()
  await button!.trigger('click')
  await flushPromises()
}

function input(view: VueWrapper, label: string) {
  return view.get<HTMLInputElement>('[aria-label="' + label + '"]')
}

async function tree(folders: library.TreeNode[]) {
  vi.mocked(library.searchManga).mockResolvedValue(initial)
  vi.mocked(library.loadTree).mockImplementation(async () => structuredClone(folders))
  const view = mount(LibraryBrowser, { props: { initial } })
  await click(view, '目录树')
  await click(view, '作者')
  return view
}

test('新建系列遇到同名保留选择，切换目录不沿用旧选择', async () => {
  const folders: library.TreeNode[] = [
    { name: '作者', status: 'packed', children: [{ gid: manga.gid, name: '春', status: 'packed' }] },
    { name: '社团', status: 'organized', children: [{ gid: 'ehv:2', name: '夏', status: 'organized' }] },
  ]
  const view = await tree(folders)
  await input(view, '选择春').setValue(true)
  await click(view, '新建系列')
  await input(view, '系列名称').setValue('四季')
  vi.mocked(series.createSeries).mockRejectedValueOnce(new Error('该目录下已有同名系列。'))
  await click(view, '确认创建')
  expect(view.text()).toContain('该目录下已有同名系列')
  expect(input(view, '系列名称').element.value).toBe('四季')
  expect(input(view, '选择春').element.checked).toBe(true)
  await click(view, '社团')
  expect(view.text()).toContain('已选 0 本')
  expect(view.find('[aria-label="系列名称"]').exists()).toBe(false)
  await click(view, '新建系列')
  await input(view, '系列名称').setValue('冬季')
  vi.mocked(series.createSeries).mockImplementation(async input => {
    folders[1].children!.push({ series_id: 43, name: input.name, status: '' })
    return 43
  })
  await click(view, '确认创建')
  expect(view.get('[aria-label="漫画目录树"]').text()).toContain('冬季')
})

test('加入同名系列时可按目录和编号选择，树中展示新关系', async () => {
  const folders: library.TreeNode[] = [{ name: '作者', status: 'packed', children: [
    { gid: manga.gid, name: '春', status: 'packed' }, { name: '四季', series_id: 42, status: '' },
  ] }]
  const entry = { id: 42, name: '四季', description: '', target_folder: '作者', cross_folder: false, count: 0 }
  vi.mocked(series.listSeries).mockResolvedValue([{ ...entry, id: 7, target_folder: '社团' }, entry])
  vi.mocked(series.addMembers).mockImplementation(async (id, gids) => {
    if (id === 42 && gids.includes('ehv:1')) {
      folders[0].children = [{ name: '四季', series_id: id, status: 'organized', children: [
        { gid: 'ehv:1', name: '春', status: 'organized' },
      ] }]
    }
  })
  const view = await tree(folders)
  await input(view, '选择春').setValue(true)
  await click(view, '加入系列')
  expect(input(view, '选择系列').text()).toContain('作者')
  expect(input(view, '选择系列').text()).toContain('#42')
  await input(view, '选择系列').setValue('42')
  await click(view, '确认加入')
  expect(view.text()).toContain('已选 0 本')
  expect(view.text()).toContain('四季 · 春')
})

test('在跨目录系列中改名、移出成员，取消删除后可再次确认', async () => {
  const seriesNode: library.TreeNode = { name: '四季', series_id: 42, status: 'packed' }
  const folders: library.TreeNode[] = [{ name: '作者', status: 'packed', children: [seriesNode] }]
  const info = {
    id: 42, name: '四季', description: '合集', target_folder: '', cross_folder: true, count: 2,
    members: [
      { gid: 'ehv:1', title: '春', is_special: false, sp: '', chapter: '2-3', sort_order: 7 },
      { gid: 'ehv:2', title: '夏', is_special: true, sp: 'SP04', chapter: '4', sort_order: 1 },
    ],
  }
  vi.mocked(series.getSeries).mockImplementation(async () => structuredClone(info))
  vi.mocked(series.updateSeries).mockImplementation(async (_, name) => { seriesNode.name = info.name = name })
  vi.mocked(series.removeMember).mockImplementation(async (_, gid) => {
    info.members = info.members.filter(m => m.gid !== gid)
  })
  vi.mocked(series.deleteSeries).mockImplementation(async () => { folders[0].children = [] })
  const view = await tree(folders)
  await click(view, '四季')
  expect(view.text()).toContain('跨目录')
  expect(view.text()).toMatch(/Ch\.2-3.*SP04/)
  await click(view, '改名')
  await input(view, '系列名称').setValue('四时')
  await click(view, '保存名称')
  expect(view.get('[aria-label="漫画目录树"]').text()).toContain('四时')
  await click(view, '移出')
  await click(view, '确认移出')
  expect(view.text()).not.toContain('Ch.2-3')
  await click(view, '删除系列')
  await click(view, '取消')
  expect(view.text()).toContain('四时')
  await click(view, '删除系列')
  await click(view, '确认删除')
  expect(view.text()).not.toContain('四时')
})

test('改章时保留备注草稿，退出最后一个系列后清除特典并可继续保存', async () => {
  let current = { ...manga, is_special: true, series: [{ id: 42, name: '四季', chapter: '2' }] }
  vi.mocked(library.searchManga).mockResolvedValue(initial)
  vi.mocked(library.getDetail).mockImplementation(async () => current)
  vi.mocked(series.setChapter).mockImplementation(async (_, __, chapter) => {
    current = { ...current, status: 'organized', series: [{ ...current.series[0], chapter }] }
  })
  vi.mocked(series.removeMember).mockImplementation(async () => {
    current = { ...current, series: [], is_special: false }
  })
  vi.mocked(library.saveManga).mockImplementation(async (_, edit) => {
    if (edit.is_special && !current.series.length) throw new Error('不能标记特典')
    return { ...current, notes: edit.notes ?? current.notes }
  })
  const view = mount(LibraryBrowser, { props: { initial } })
  await click(view, '春')
  await input(view, '备注').setValue('草稿')
  await input(view, '四季特典编号').setValue('4')
  vi.mocked(series.setChapter).mockRejectedValueOnce(new Error('写入失败'))
  await click(view, '更新编号')
  expect(view.text()).toContain('写入失败')
  expect(input(view, '四季特典编号').element.value).toBe('4')
  await click(view, '更新编号')
  expect(view.text()).toContain('待重打')
  await click(view, '退出系列')
  await click(view, '确认退出')
  expect(view.get('aside').text()).not.toContain('特典')
  expect(input(view, '备注').element.value).toBe('草稿')
  await click(view, '保存修改')
  expect(view.text()).toContain('已保存')
})

test('标记特典和普通章节共用编号，切换类别后刷新详情', async () => {
  const current = { ...manga, series: [{ id: 42, name: '四季', chapter: '2' }] }
  vi.mocked(library.getDetail).mockResolvedValue(current)
  vi.mocked(library.saveManga).mockImplementation(async (_, edit) => ({
    ...current, status: 'organized', is_special: !!edit.is_special,
  }))
  const view = mount(LibraryBrowser, { props: { initial } })
  await click(view, '春')
  expect(input(view, '四季章节').element.value).toBe('2')
  await input(view, '标记为特典').setValue(true)
  await click(view, '保存修改')
  expect(input(view, '四季特典编号').element.value).toBe('2')
  expect(view.text()).toContain('待重打')
})
