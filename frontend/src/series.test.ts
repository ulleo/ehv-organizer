import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { expect, test, vi } from 'vitest'
import * as library from './library'
import * as series from './series'
import LibraryBrowser from './LibraryBrowser.vue'
import './test/dialog'

vi.mock('./library', () => ({
  searchManga: vi.fn(), getDetail: vi.fn(), loadTree: vi.fn(), saveManga: vi.fn(),
}))
vi.mock('./series', () => ({
  detectSeries: vi.fn(), applyDetectedSeries: vi.fn(),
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

test('筛选时拖入系列仅加入当前作品，忽略外部拖入和已取消的操作', async () => {
  const view = await tree([{ name: '作者', status: 'packed', children: [
    { gid: manga.gid, name: '春', status: 'packed' }, { name: '四季', series_id: 42, status: '' },
  ] }])
  const add = vi.mocked(series.addMembers).mockClear().mockResolvedValue(undefined)
  await input(view, '搜索目录树').setValue('春')
  const treeView = view.get('[aria-label="漫画目录树"]')
  const book = treeView.get('button[title="春"]')
  const target = treeView.get('button[title="四季"]')
  await target.trigger('drop')
  await book.trigger('dragstart')
  await book.trigger('dragend')
  await target.trigger('drop')
  expect(add).not.toHaveBeenCalled()
  await book.trigger('dragstart')
  await vi.waitFor(() => expect(target.element.closest('li')?.style.display).not.toBe('none'))
  await target.trigger('dragover')
  expect(target.attributes('data-drop-target')).toBeDefined()
  await target.trigger('drop')
  await flushPromises()
  expect(add.mock.calls).toEqual([[42, [manga.gid]]])
  expect(treeView.text()).toContain('已加入系列「四季」')
  expect(target.attributes('data-drop-target')).toBeUndefined()
  expect(target.element.closest('li')?.style.display).toBe('none')
  view.unmount()
})

test('悬停折叠目录只临时显示系列，未整理的作品不会直接加入空系列', async () => {
  const view = await tree([
    { name: '待整理', status: 'pending', children: [{ gid: manga.gid, name: '春', status: 'pending' }] },
    { name: '作者', status: '', children: [{ name: '四季', series_id: 42, status: '' }] },
  ])
  const add = vi.mocked(series.addMembers).mockClear()
  await click(view, '作者')
  await view.get('button[title="待整理"]').trigger('click')
  await view.get('button[title="春"]').trigger('dragstart')
  const folder = view.get('button[title="作者"]')
  await folder.trigger('dragover')
  await vi.waitFor(() => expect(view.find('button[title="四季"]').exists()).toBe(true))
  await view.get('button[title="四季"]').trigger('drop')
  expect(add).not.toHaveBeenCalled()
  expect(view.get('[role="alert"]').text()).toContain('请先把漫画整理')
  expect(folder.attributes('aria-expanded')).toBe('false')
  expect(view.find('button[title="四季"]').exists()).toBe(false)
  view.unmount()
})

test('系列浏览跟随目录树章序和同号顺序，保留标题和状态，不改保存顺序', async () => {
  const members = ['6', '1', '1.5', '2', '2', '5-5.2', '10', '', '4', ''].map((chapter, i) => ({
    gid: 'ehv:' + i, title: '作品' + i, chapter, sort_order: i, is_special: i >= 8, sp: i === 8 ? 'SP04' : '',
  }))
  const order = [7, 1, 2, 4, 3, 5, 0, 6, 8, 9]
  vi.mocked(series.getSeries).mockResolvedValue({
    id: 42, name: '四季', target_folder: '作者', description: '', cross_folder: false, count: members.length, members,
  })
  const view = await tree([{ name: '作者', status: 'organized', children: [{
    name: '四季', series_id: 42, status: 'organized',
    children: order.map(i => ({ name: '条目' + i, gid: members[i].gid, status: i === 0 ? 'organized' : 'packed' })),
  }] }])
  await click(view, '四季')
  const panel = view.get('[aria-label="系列详情"]')
  expect(panel.findAll('button[aria-label^="查看 "]').map(b => b.attributes('aria-label')))
    .toEqual(order.map(i => '查看 作品' + i))
  expect(panel.text()).toMatch(/未编号.*Ch\.1\.5.*Ch\.5-5\.2.*Ch\.6.*Ch\.10.*SP04.*特典/)
  expect(panel.get('button[aria-label="查看 作品0"]').text()).toContain('已整理')
  expect(panel.text()).not.toMatch(/移出|删除系列/)
  expect(members.map(m => m.sort_order)).toEqual(members.map((_, i) => i))
  await click(view, '管理系列')
  await click(view, '移出')
  expect(view.get('dialog[open]').text()).toMatch(/作品7.*ehv:7/)
  await view.get('dialog').trigger('cancel')
  expect(view.find('dialog').exists()).toBe(false)
  await click(view, '完成')
  expect(panel.text()).not.toContain('移出')
})

test('跨目录系列按章展示所有成员，筛选树后仍能查看其他目录的状态', async () => {
  const members = ['10', '5-5.2', '附录', '1.5', '5-5.2'].map((chapter, i) => ({
    gid: 'ehv:' + i, title: '作品' + i, chapter, sort_order: i, is_special: false, sp: '',
  }))
  vi.mocked(series.getSeries).mockResolvedValue({
    id: 42, name: '四季', target_folder: '', description: '', cross_folder: true, count: members.length, members,
  })
  const view = await tree([
    { name: '作者', status: 'packed', children: [{ name: '四季', series_id: 42, status: 'packed',
      children: [{ name: 'Ch.5-5.2', gid: 'ehv:4', status: 'packed' }, { name: 'Ch.10', gid: 'ehv:0', status: 'packed' }] }] },
    { name: '社团', status: 'error', children: [{ name: '四季', series_id: 42, status: 'error',
      children: [{ name: 'Ch.5-5.2', gid: 'ehv:1', status: 'error' }] }] },
    { name: '待整理', status: 'pending', children: [
      { name: '附录', gid: 'ehv:2', status: 'pending' }, { name: '待整理作品', gid: 'ehv:3', status: 'pending' },
    ] },
  ])
  await click(view, '四季')
  await input(view, '搜索目录树').setValue('作者')
  const order = /作品2.*作品3.*待整理.*作品4.*作品1.*有错误.*作品0.*已入库/
  expect(view.get('[aria-label="系列详情"]').text()).toMatch(order)
  await input(view, '搜索目录树').setValue('')
  await click(view, '社团')
  await view.findAll('button[data-series="42"]')[1].trigger('click')
  await flushPromises()
  expect(view.get('[aria-label="系列详情"]').text()).toMatch(order)
})

test('同名同号特典按树序显示，移出确认和提交指向同一 GID', async () => {
  const members = ['ehv:2', 'ehv:1'].map((gid, i) => ({
    gid, title: '冬', is_special: true, sp: 'SP04', chapter: '4', sort_order: i,
  }))
  vi.mocked(series.getSeries).mockResolvedValue({
    id: 42, name: '四季', target_folder: '作者', description: '', cross_folder: false, count: 2, members,
  })
  const remove = vi.mocked(series.removeMember).mockClear().mockResolvedValue(undefined)
  const view = await tree([{ name: '作者', status: 'packed', children: [{
    name: '四季', series_id: 42, status: 'packed', children: [
      { name: 'SP04 冬', gid: 'ehv:1', status: 'packed' }, { name: 'SP04 冬', gid: 'ehv:2', status: 'packed' },
    ],
  }] }])
  await click(view, '四季')
  await click(view, '管理系列')
  await view.findAll('button[aria-label^="移出 "]')[1].trigger('click')
  expect(view.get('dialog').text()).toContain('SP04 · ehv:2')
  expect(remove).not.toHaveBeenCalled()
  await click(view, '确认移出')
  expect(remove).toHaveBeenCalledExactlyOnceWith(42, 'ehv:2')
  expect(members.map(m => m.gid)).toEqual(['ehv:2', 'ehv:1'])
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
  const rename = vi.mocked(series.updateSeries).mockClear().mockImplementation(async (_, name) => { seriesNode.name = info.name = name })
  vi.mocked(series.removeMember).mockImplementation(async (_, gid) => {
    info.members = info.members.filter(m => m.gid !== gid)
  })
  vi.mocked(series.deleteSeries).mockImplementation(async () => { folders[0].children = [] })
  const view = await tree(folders)
  await click(view, '四季')
  expect(view.text()).toContain('跨目录')
  expect(view.text()).toMatch(/Ch\.2-3.*SP04/)
  await click(view, '管理系列')
  await click(view, '改名')
  const field = input(view, '系列名称')
  await field.setValue('四时')
  await field.trigger('keydown', { key: 'Enter', isComposing: true })
  await field.trigger('keydown', { key: 'Enter', keyCode: 229 })
  await field.trigger('keydown', { key: 'Enter', repeat: true })
  expect(rename).not.toHaveBeenCalled()
  await field.trigger('keydown', { key: 'Enter' })
  await flushPromises()
  expect(rename).toHaveBeenCalledExactlyOnceWith(42, '四时')
  expect(view.get('[aria-label="漫画目录树"]').text()).toContain('四时')
  await click(view, '移出')
  await click(view, '确认移出')
  expect(view.text()).not.toContain('Ch.2-3')
  await click(view, '删除系列')
  expect(view.get('dialog').text()).toMatch(/四时.*漫画.*CBZ/)
  await click(view, '取消')
  expect(view.text()).toContain('四时')
  await click(view, '删除系列')
  await click(view, '确认删除')
  expect(view.text()).not.toContain('四时')
})

test.each([['移出', '确认移出'], ['删除系列', '确认删除']])('系列面板%s失败保留草稿，成功后重新关联不带回旧草稿', async (action, confirm) => {
  const members = ['春', '夏'].map((title, index) => ({
    gid: 'ehv:' + (index + 1), title, chapter: '1', is_special: false, sp: '', sort_order: index,
  }))
  vi.mocked(series.getSeries).mockResolvedValue({
    id: 42, name: '四季', description: '', target_folder: '作者', cross_folder: false, count: 2, members,
  })
  vi.mocked(series.removeMember).mockResolvedValue(undefined)
  vi.mocked(series.deleteSeries).mockResolvedValue(undefined)
  vi.mocked(library.getDetail).mockImplementation(async gid => ({ ...manga, gid, series: [
    { id: 42, name: '四季', chapter: '1' }, { id: 43, name: '合集', chapter: '5' },
  ] }))
  const view = await tree([{ name: '作者', status: 'packed', children: [{
    series_id: 42, name: '四季', status: 'packed',
    children: members.map(({ gid, title }) => ({ gid, name: title, status: 'packed' })),
  }] }])
  await click(view, '四季')
  await click(view, '春')
  await click(view, '编辑')
  await input(view, '四季章节').setValue('2')
  await input(view, '合集章节').setValue('6')
  await click(view, '夏')
  await click(view, '编辑')
  await input(view, '四季章节').setValue('3')
  await click(view, '四季')
  const write = action === '移出' ? series.removeMember : series.deleteSeries
  vi.mocked(write).mockRejectedValueOnce(new Error('修改失败'))
  await click(view, '管理系列')
  await click(view, action)
  await click(view, confirm)
  expect(view.text()).toContain('修改失败')
  await click(view, '取消')
  await click(view, '四季')
  await click(view, '春')
  expect(input(view, '四季章节').element.value).toBe('2')
  await click(view, '四季')
  await click(view, '管理系列')
  await click(view, action)
  await click(view, confirm)
  // The membership is recreated before either detail is opened again.
  await click(view, '四季')
  await click(view, '春')
  expect(input(view, '四季章节').element.value).toBe('1')
  expect(input(view, '合集章节').element.value).toBe('6')
  await click(view, '夏')
  if (action === '删除系列') await click(view, '编辑')
  expect(input(view, '四季章节').element.value).toBe(action === '移出' ? '3' : '1')
})

test('章节草稿按作品和系列保留，保存备注不提交章节，输入法确认后才能回车更新', async () => {
  const spring = { ...manga, series: [
    { id: 42, name: '四季', chapter: '1' },
    { id: 43, name: '合集', chapter: '5' },
  ] }
  const summer = { ...manga, gid: 'ehv:2', title: '夏', series: [{ id: 42, name: '四季', chapter: '2' }] }
  const page = { ...initial, total: 2, items: [spring, summer] }
  vi.mocked(library.searchManga).mockResolvedValue(page)
  vi.mocked(library.getDetail).mockImplementation(async gid => structuredClone(gid === manga.gid ? spring : summer))
  vi.mocked(library.saveManga).mockImplementation(async (_, edit) => ({ ...spring, ...edit, tags: [] }))
  vi.mocked(series.setChapter).mockReset().mockImplementation(async (_, __, chapter) => {
    spring.series[0].chapter = chapter
  })
  const view = mount(LibraryBrowser, { props: { initial: page } })
  await click(view, '春')
  await click(view, '编辑')
  await input(view, '四季章节').setValue('2-3')
  await input(view, '合集章节').setValue('')
  await click(view, '夏')
  await click(view, '编辑')
  expect(input(view, '四季章节').element.value).toBe('2')
  await click(view, '春')
  expect(input(view, '四季章节').element.value).toBe('2-3')
  expect(input(view, '合集章节').element.value).toBe('')
  await input(view, '备注').setValue('备注草稿')
  await click(view, '保存修改')
  expect(library.saveManga).toHaveBeenLastCalledWith(manga.gid, { notes: '备注草稿' })
  expect(view.text()).toContain('章节需单独更新')
  expect(input(view, '四季章节').element.value).toBe('2-3')
  await input(view, '四季章节').trigger('keydown', { key: 'Enter', isComposing: true })
  expect(series.setChapter).not.toHaveBeenCalled()
  await input(view, '四季章节').trigger('keydown', { key: 'Enter' })
  await flushPromises()
  expect(series.setChapter).toHaveBeenCalledExactlyOnceWith(42, manga.gid, '2-3')
  expect(input(view, '合集章节').element.value).toBe('')
  spring.series[0].chapter = '4'
  await view.vm.refresh()
  expect(input(view, '四季章节').element.value).toBe('4')
  expect(input(view, '合集章节').element.value).toBe('')
})

test.each(['1', '3'])('提交章节后重开详情，保存期间新输入的 %s 在刷新后仍可继续编辑', async chapter => {
  const current = { ...manga, series: [{ id: 42, name: '四季', chapter: '1' }] }
  vi.mocked(library.searchManga).mockResolvedValue(initial)
  vi.mocked(library.getDetail).mockImplementation(async () => structuredClone(current))
  let finish!: () => void
  const save = vi.mocked(series.setChapter).mockClear().mockImplementationOnce(async (_, __, submitted) => {
    await new Promise<void>(resolve => { finish = resolve })
    current.series[0].chapter = submitted
  })
  const view = mount(LibraryBrowser, { props: { initial } })
  await click(view, '春')
  await click(view, '编辑')
  await input(view, '四季章节').setValue('2')
  await click(view, '更新章节')
  expect(input(view, '四季章节').element.matches(':disabled')).toBe(false)
  await click(view, '关闭详情')
  await click(view, '春')
  await input(view, '四季章节').setValue(chapter)
  expect(view.text()).toContain('保存中')
  await input(view, '四季章节').trigger('keydown', { key: 'Enter' })
  expect(save).toHaveBeenCalledExactlyOnceWith(42, manga.gid, '2')
  await view.vm.refresh()
  finish()
  await flushPromises()
  expect(input(view, '四季章节').element.value).toBe(chapter)
  expect(view.text()).toContain('章节编号待更新')
  await click(view, '放弃修改')
  await click(view, '编辑')
  expect(input(view, '四季章节').element.value).toBe('2')
})

test.each(['回车', '点击'])('章节刷新时重开详情只暂停该系列的提交，刷新后可%s保存新草稿', async action => {
  const current = { ...manga, series: [
    { id: 42, name: '四季', chapter: '1' }, { id: 43, name: '合集', chapter: '5' },
  ] }
  const read = vi.mocked(library.getDetail).mockImplementation(async () => structuredClone(current))
  vi.mocked(library.searchManga).mockResolvedValue(initial)
  const save = vi.mocked(series.setChapter).mockReset().mockImplementation(async (_, __, chapter) => {
    current.series[0].chapter = chapter
  })
  const view = mount(LibraryBrowser, { props: { initial } })
  await click(view, '春')
  await click(view, '编辑')
  await input(view, '四季章节').setValue('2')
  let finish!: (result: library.Detail) => void
  read.mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  await click(view, '更新章节')
  await click(view, '关闭详情')
  await click(view, '春')
  const field = input(view, '四季章节')
  expect(field.element.matches(':disabled')).toBe(false)
  await field.setValue('3')
  await input(view, '合集章节').setValue('6')
  const [update, other] = view.findAll('button').filter(button => button.text() === '更新章节')
  expect(update.element.disabled).toBe(true)
  expect(other.element.disabled).toBe(false)
  expect(view.text()).toContain('保存中')
  async function submit() {
    if (action === '回车') await field.trigger('keydown', { key: 'Enter' })
    else await update.trigger('click')
    await flushPromises()
  }
  await submit()
  expect(save).toHaveBeenCalledExactlyOnceWith(42, manga.gid, '2')
  finish(structuredClone(current))
  await flushPromises()
  expect(view.text()).not.toContain('保存中')
  expect(field.element.value).toBe('3')
  expect(update.element.disabled).toBe(false)
  await submit()
  expect(save.mock.calls).toEqual([[42, manga.gid, '2'], [42, manga.gid, '3']])
  expect(update.element.disabled).toBe(true)
  expect(input(view, '合集章节').element.value).toBe('6')
})

test('退出系列后的列表刷新晚到，保留重新加入后输入的新章节', async () => {
  const current = { ...manga, series: [{ id: 42, name: '四季', chapter: '1' }] }
  vi.mocked(library.getDetail).mockImplementation(async () => structuredClone(current))
  vi.mocked(series.removeMember).mockImplementationOnce(async () => { current.series = [] })
  let finish!: (result: library.Page) => void
  vi.mocked(library.searchManga).mockResolvedValue(initial).mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
  const view = mount(LibraryBrowser, { props: { initial } })
  await click(view, '春')
  await click(view, '编辑')
  await input(view, '四季章节').setValue('2')
  await click(view, '退出系列')
  await click(view, '确认退出')
  expect(view.text()).toContain('未加入系列')
  current.series = [{ id: 42, name: '四季', chapter: '3' }]
  await view.vm.refresh()
  expect(input(view, '四季章节').element.value).toBe('3')
  await input(view, '四季章节').setValue('4')
  finish(initial)
  await flushPromises()
  expect(input(view, '四季章节').element.value).toBe('4')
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
  await click(view, '编辑')
  await input(view, '备注').setValue('草稿')
  await input(view, '四季特典编号').setValue('4')
  vi.mocked(series.setChapter).mockRejectedValueOnce(new Error('写入失败'))
  await click(view, '更新编号')
  expect(view.text()).toContain('写入失败')
  await click(view, '关闭详情')
  await click(view, '春')
  expect(input(view, '四季特典编号').element.value).toBe('4')
  await click(view, '更新编号')
  expect(view.text()).toContain('待重打')
  await input(view, '四季特典编号').setValue('5')
  await click(view, '退出系列')
  await click(view, '确认退出')
  expect(view.get('aside').text()).not.toContain('特典')
  expect(input(view, '备注').element.value).toBe('草稿')
  await click(view, '保存修改')
  expect(view.text()).toContain('已保存')
  current = { ...current, series: [{ id: 42, name: '四季', chapter: '1' }] }
  await view.vm.refresh()
  await click(view, '编辑')
  expect(input(view, '四季章节').element.value).toBe('1')
})

test('标记特典和普通章节共用编号，切换类别后刷新详情', async () => {
  const current = { ...manga, series: [{ id: 42, name: '四季', chapter: '2' }] }
  vi.mocked(library.getDetail).mockResolvedValue(current)
  vi.mocked(library.saveManga).mockImplementation(async (_, edit) => ({
    ...current, status: 'organized', is_special: !!edit.is_special,
  }))
  const view = mount(LibraryBrowser, { props: { initial } })
  await click(view, '春')
  await click(view, '编辑')
  expect(input(view, '四季章节').element.value).toBe('2')
  expect(view.get('aside').text()).not.toContain('SP01')
  await input(view, '标记为特典').setValue(true)
  expect(view.get('aside').text()).toContain('编号 1 对应 SP01')
  await click(view, '保存修改')
  await click(view, '编辑')
  expect(input(view, '四季特典编号').element.value).toBe('2')
  expect(view.text()).toContain('待重打')
})

const preview = {
  token: 'sample',
  groups: [{
    name: '四季', target_folder: '作者',
    members: [{ gid: 'ehv:1', title: '四季 Ch.2-3', chapter: '2-3' }],
    candidates: [{ id: 3, name: '四季' }, { id: 8, name: '四季' }],
  }],
  singles: [{ gid: 'ehv:2', title: '夏', chapter: '' }],
  skipped: [{ gid: 'ehv:3', title: '秋', chapter: '' }],
}

async function detectTree() {
  vi.mocked(series.applyDetectedSeries).mockReset()
  const folders: library.TreeNode[] = [{ name: '作者', status: 'packed', children: [
    { gid: 'ehv:1', name: '四季 Ch.2-3', status: 'packed' },
    { gid: 'ehv:2', name: '夏', status: 'pending' },
    { name: '四季', series_id: 8, status: 'organized', children: [{ gid: 'ehv:3', name: '秋', status: 'organized' }] },
  ] }]
  vi.mocked(series.detectSeries).mockImplementation(async gids => ({
    ...preview,
    singles: preview.singles.filter(book => gids.includes(book.gid)),
    skipped: preview.skipped.filter(book => gids.includes(book.gid)),
  }))
  return { view: await tree(folders), folders }
}

test('识别整目录或已选漫画，预览区分独立和已跳过的作品，取消保留勾选', async () => {
  const { view } = await detectTree()
  await click(view, '识别系列')
  expect(view.get('dialog').text()).toMatch(/作者.*Ch\.2-3.*独立作品.*夏.*已在系列.*秋/)
  await click(view, '取消')
  await input(view, '选择四季 Ch.2-3').setValue(true)
  await click(view, '识别系列')
  expect(view.get('dialog').text()).not.toMatch(/夏|秋/)
  await click(view, '取消')
  expect(view.find('dialog').exists()).toBe(false)
  expect(input(view, '选择四季 Ch.2-3').element.checked).toBe(true)
})


test('同名候选按编号选择，冲突后保留选择，成功后刷新目录', async () => {
  const { view, folders } = await detectTree()
  await input(view, '选择四季 Ch.2-3').setValue(true)
  await click(view, '识别系列')
  const select = input(view, '四季的候选系列')
  expect(select.text()).toMatch(/#3.*#8/)
  expect(select.element.value).toBe('')
  await click(view, '确认应用')
  expect(view.get('dialog').text()).toContain('请选择')
  await select.setValue('8')
  vi.mocked(series.applyDetectedSeries).mockRejectedValueOnce(new Error('系列预览已失效，请重新识别。'))
  await click(view, '确认应用')
  expect(view.get('dialog').text()).toContain('预览已失效')
  expect(select.element.value).toBe('8')
  await click(view, '取消')
  await click(view, '识别系列')
  await input(view, '四季的候选系列').setValue('8')
  vi.mocked(series.applyDetectedSeries).mockImplementation(async (_, __, choices) => {
    if (!('existing_id' in choices[0]) || choices[0].existing_id !== 8) throw new Error('未加入所选系列')
    const children = folders[0].children!
    children[2].children!.push(children.shift()!)
    return { created: 0, linked: 1 }
  })
  await click(view, '确认应用')
  expect(view.find('dialog').exists()).toBe(false)
  expect(view.text()).toContain('已选 0 本')
  expect(view.text()).toContain('四季 · 四季 Ch.2-3')
  expect(view.text()).toContain('关联 1 本')
})


test('改名新建必须提供新名称，失败时保留草稿，可修改后重新确认', async () => {
  const { view, folders } = await detectTree()
  await click(view, '识别系列')
  await input(view, '四季的候选系列').setValue('0')
  await click(view, '确认应用')
  expect(view.get('dialog [role="alert"]').text()).toContain('改名')
  const name = input(view, '新系列名称')
  await name.setValue('  ')
  await click(view, '确认应用')
  expect(view.get('dialog [role="alert"]').text()).toContain('名称')
  await name.setValue('夏秋')
  vi.mocked(series.applyDetectedSeries).mockRejectedValueOnce(new Error('该目录下已有同名系列。'))
  await click(view, '确认应用')
  expect(view.get('dialog [role="alert"]').text()).toContain('同名系列')
  expect(name.element.value).toBe('夏秋')
  await name.setValue('  春夏  ')
  vi.mocked(series.applyDetectedSeries).mockImplementation(async (_, __, [choice]) => {
    if (!('new_name' in choice)) throw new Error('应新建系列')
    folders[0].children!.push({ name: choice.new_name, series_id: 9, status: 'organized' })
    return { created: 1, linked: 1 }
  })
  await click(view, '确认应用')
  expect(view.find('dialog').exists()).toBe(false)
  expect(view.get('[aria-label="漫画目录树"]').text()).toContain('春夏')
  expect(view.text()).toContain('已创建 1 个系列')
})
