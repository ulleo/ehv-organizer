import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, test, vi } from 'vitest'
import type { Detail } from './library'
import App from './App.vue'

const api = vi.hoisted(() => ({
  resume: vi.fn(), getDetail: vi.fn(), searchManga: vi.fn(), loadTree: vi.fn(),
  organize: vi.fn(), moveToTag: vi.fn(), moveToFolder: vi.fn(),
  startOrganize: vi.fn(), startFetchTags: vi.fn(), startBatchPack: vi.fn(), taskProgress: vi.fn(), taskSeen: vi.fn(),
}))
vi.mock('./settings', () => api)
vi.mock('./library', () => api)
vi.mock('./taskApi', () => api)

const book: Detail = {
  gid: 'ehv:1', title: '[圈] 夏', final_title: '', status: 'pending', has_token: true,
  category: '', language: '', updated_at: '2026-01-01', title_japanese: '', sub_title: '',
  notes: '', is_special: false, target_folder: '', source_path: '源', source_exists: true,
  packed_path: '', tags: [], series: [],
}

async function click(view: VueWrapper, label: string) {
  const button = view.findAll('button').find(el => el.text().includes(label))
  expect(button, label).toBeDefined()
  await button!.trigger('click')
  await flushPromises()
}

async function open(getBook: () => Detail) {
  function page() {
    const item = { ...getBook() }
    return {
      name: '隔离.db', writable: true, total: 1, page: 1, page_size: 20, items: [item],
      stats: { total: 1, pending: 0, organized: 0, packed: 0, error: 0, [item.status]: 1 },
    }
  }
  api.resume.mockImplementation(page)
  api.searchManga.mockImplementation(page)
  api.getDetail.mockImplementation(getBook)
  api.taskProgress.mockResolvedValue({ task_id: '' })
  const view = mount(App, { attachTo: document.body })
  await flushPromises()
  return view
}

afterEach(() => vi.resetAllMocks())

test('自动整理同步标题、详情和统计，未分组仍不能入库，保留备注草稿', async () => {
  let item = book
  const view = await open(() => item)
  api.organize.mockImplementation(async (gid: string) => {
    if (gid === item.gid) item = { ...item, final_title: '夏', target_folder: '_unknown', status: 'organized' }
  })
  await click(view, '夏')
  await click(view, '编辑')
  await view.get('[aria-label="备注"]').setValue('编辑中')
  await click(view, '自动整理')
  expect(view.get('[aria-label="仪表盘"]').text()).toMatch(/已整理\s*1/)
  expect(view.get('aside h2').text()).toBe('夏')
  expect(view.get('aside').text()).toContain('未分组，无法入库')
  expect(view.get<HTMLTextAreaElement>('[aria-label="备注"]').element.value).toBe('编辑中')
  expect(view.get('[aria-label="漫画列表"]').text()).toContain('已整理')
  expect(view.findAll('button').find(b => b.text() === '打包入库')?.element.disabled).toBe(true)
  view.unmount()
})

test('多个候选可取消选择，标签失效后原分组不变，重试成功后显示新分组和待重打', async () => {
  let item: Detail = {
    ...book, target_folder: '旧目录', status: 'packed', packed_path: '旧目录/夏.cbz',
    tags: [
      { id: 1, namespace: 'artist', name: 'artist1', display_name: '作者', origin: 'manual' },
      { id: 2, namespace: 'group', name: 'circle', display_name: '圈', origin: 'manual' },
      { id: 3, namespace: 'character', name: 'other', display_name: '', origin: 'manual' },
    ],
  }
  const view = await open(() => item)
  api.moveToTag.mockRejectedValueOnce(new Error('标签失效')).mockImplementation(async (gid, key) => {
    if (gid === item.gid && key.namespace === 'group' && key.name === 'circle') {
      item = { ...item, status: 'organized', target_folder: '圈 (circle)' }
    }
  })
  await click(view, '夏')
  expect(view.get('aside fieldset').text()).toContain('多个候选分组')
  await click(view, '按标签移动')
  expect(view.get('aside fieldset').text()).not.toContain('other')
  await click(view, '取消')
  expect(view.get('aside fieldset').text()).toContain('旧目录')
  await click(view, '按标签移动')
  await click(view, '社团 · 圈 (circle)')
  expect(view.get('aside fieldset').text()).toContain('标签失效')
  expect(view.get('aside fieldset').text()).toContain('旧目录')
  await click(view, '社团 · 圈 (circle)')
  expect(view.get('aside fieldset').text()).toContain('目标分组 · 圈 (circle)')
  expect(view.get('aside').text()).toContain('待重打')
  expect(view.get('[aria-label="仪表盘"]').text()).toMatch(/已入库\s*0/)
  view.unmount()
})

test('按目录移动后保留当前详情，目录树更新归属，待整理不作为目标', async () => {
  let item: Detail = { ...book, status: 'organized', target_folder: '原目录' }
  const view = await open(() => item)
  api.loadTree.mockImplementation(async () => [
    { name: '待整理', status: '' },
    ...['原目录', '新目录'].map(name => ({
      name, status: 'organized',
      children: item.target_folder === name ? [{ name: item.title, gid: item.gid, status: item.status }] : [],
    })),
  ])
  api.moveToFolder.mockImplementation(async (gid: string, name: string) => {
    if (gid === item.gid) item = { ...item, target_folder: name }
  })
  await click(view, '目录树')
  await click(view, '原目录')
  await click(view, '夏')
  await click(view, '按目录移动')
  const select = view.get('select[aria-label="目标目录"]')
  expect(select.text()).not.toContain('待整理')
  await select.setValue('新目录')
  await click(view, '确认移动')
  expect(view.get('aside fieldset').text()).toContain('目标分组 · 新目录')
  expect(view.get('[aria-label="漫画目录树"]').text()).not.toContain('夏')
  await click(view, '新目录')
  expect(view.get('[aria-label="漫画目录树"]').text()).toContain('夏')
  view.unmount()
})

test.each([false, true])('筛选不缩小目录整理范围，完成后刷新目录、统计和失败明细，仅整理勾选项 %s', async selected => {
  const view = await open(() => book)
  const summer = { gid: 'ehv:1', status: 'pending', name: '夏' }
  const winter = { gid: 'ehv:2', status: 'pending', name: '冬' }
  let done = false
  api.loadTree.mockImplementation(() => [
    { name: '待整理', status: 'pending', children: done ? [winter] : [summer, winter] },
    ...(done ? [{ name: '作者', status: 'organized', children: [{ ...summer, status: 'organized' }] }] : []),
  ])
  await click(view, '目录树')
  await view.get('[aria-label="搜索目录树"]').setValue('夏')
  const tree = view.get('[aria-label="漫画目录树"]')
  await tree.get('button[title="待整理"]').trigger('click')
  expect(tree.text()).not.toContain('冬')
  if (selected) await view.get('[aria-label="选择夏"]').setValue(true)
  api.startOrganize.mockImplementation(async (gids: string[]) => {
    done = gids.includes(summer.gid)
    const failed = gids.includes(winter.gid)
    api.taskProgress.mockResolvedValue({
      task_id: '整理', phase: 'organizing', status: 'completed',
      result: { total: gids.length, success: Number(done), failed: Number(failed), warnings: failed ? ['ehv:2 整理失败'] : [] },
    })
    return '整理'
  })
  api.taskSeen.mockResolvedValue(true)
  api.searchManga.mockResolvedValue({
    name: '隔离.db', writable: true, total: 2, page: 1, page_size: 20, items: [book],
    stats: { total: 2, pending: 1, organized: 1, packed: 0, error: 0 },
  })
  await click(view, selected ? '整理所选' : '整理目录')
  expect(api.startOrganize).toHaveBeenCalledWith(selected ? [summer.gid] : [summer.gid, winter.gid])
  const result = view.get('[aria-label="后台任务"]').text()
  expect(result).toContain(selected ? '整理 1 本 · 成功 1 · 失败 0' : '整理 2 本 · 成功 1 · 失败 1')
  expect(result.includes('ehv:2 整理失败')).toBe(!selected)
  expect(tree.get('button[title="作者"]').isVisible()).toBe(true)
  await click(view, '漫画列表')
  expect(view.get('[aria-label="仪表盘"]').text()).toMatch(/已整理\s*1/)
  view.unmount()
})

test.each([
  ['刷新目录标签', api.startFetchTags],
  ['打包整个目录', api.startBatchPack],
] as const)('%s 提示并处理整个目录，不受筛选和勾选影响', async (label, start) => {
  const view = await open(() => book)
  api.loadTree.mockResolvedValue([{ name: '作者', children: [
    { gid: 'ehv:1', name: '夏', status: 'organized' },
    { gid: 'ehv:2', name: '冬', status: 'organized' },
  ] }])
  await click(view, '目录树')
  await view.get('[aria-label="搜索目录树"]').setValue('夏')
  await click(view, '作者')
  await view.get('[aria-label="选择夏"]').setValue(true)
  const actions = view.get('[aria-describedby="directory-scope"]')
  expect(actions.text()).toContain('不受目录树筛选和下方勾选影响')
  expect(actions.text()).toContain(label)
  expect(actions.text()).not.toContain('整理所选')
  expect(view.text()).toContain('整理所选')
  start.mockResolvedValue('任务')
  api.taskProgress.mockResolvedValue({ task_id: '任务', status: 'running' })
  await click(view, label)
  expect(start).toHaveBeenCalledWith(['ehv:1', 'ehv:2'])
  view.unmount()
})

test('筛选保留详情草稿，拖动临时显示目标目录，取消、外部拖放或写入失败保留原归属', async () => {
  let item: Detail = { ...book, status: 'organized', target_folder: '甲' }
  const view = await open(() => item)
  api.loadTree.mockImplementation(async () => ['甲', '乙'].map(name => ({
    name, status: 'organized',
    children: item.target_folder === name ? [{ name: item.title, gid: item.gid, status: item.status }] : [],
  })))
  api.moveToFolder.mockRejectedValueOnce(new Error('写入失败')).mockImplementation(async (gid: string, folder: string) => {
    if (gid === item.gid) item = { ...item, target_folder: folder }
  })
  await click(view, '目录树')
  await click(view, '甲')
  await click(view, '夏')
  await click(view, '编辑')
  await view.get('[aria-label="备注"]').setValue('编辑中')
  const search = view.get('[aria-label="搜索目录树"]')
  await search.setValue('乙')
  expect(view.get<HTMLTextAreaElement>('[aria-label="备注"]').element.value).toBe('编辑中')
  await search.setValue('夏')
  const tree = view.get('[aria-label="漫画目录树"]')
  const source = tree.get('button[title="[圈] 夏"]')
  const target = tree.get('button[title="乙"]')
  expect(source.attributes('draggable')).toBe('true')
  async function startDrag() {
    expect(target.isVisible()).toBe(false)
    await source.trigger('dragstart')
    await vi.waitFor(() => expect(target.isVisible()).toBe(true))
  }
  await startDrag()
  await source.trigger('dragend')
  expect(target.isVisible()).toBe(false)
  await target.trigger('drop')
  await flushPromises()
  expect(api.moveToFolder).not.toHaveBeenCalled()
  expect(tree.text()).not.toContain('写入失败')
  await startDrag()
  await target.trigger('drop')
  await flushPromises()
  expect(tree.text()).toContain('写入失败')
  expect(view.get('aside fieldset').text()).toContain('目标分组 · 甲')
  await startDrag()
  await target.trigger('drop')
  await flushPromises()
  expect(view.get('aside fieldset').text()).toContain('目标分组 · 乙')
  expect(view.get<HTMLTextAreaElement>('[aria-label="备注"]').element.value).toBe('编辑中')
  expect(tree.text()).not.toContain('写入失败')
  view.unmount()
})
