import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import App from './App.vue'

const api = vi.hoisted(() => ({
  resume: vi.fn(), currentPaths: vi.fn(), configure: vi.fn(), getDetail: vi.fn(), searchManga: vi.fn(),
  loadTree: vi.fn(), startBatchPack: vi.fn(), startPackAll: vi.fn(),
  startScan: vi.fn(), taskProgress: vi.fn(), taskSeen: vi.fn(),
  getSeries: vi.fn(), saveManga: vi.fn(), packManga: vi.fn(), setTagManual: vi.fn(), setChapter: vi.fn(),
}))
vi.mock('./settings', () => api)
vi.mock('./library', () => api)
vi.mock('./taskApi', () => api)
vi.mock('./series', () => api)

const manga = {
  gid: 'ehv:1', status: 'pending', title: '按目录建档', final_title: '', has_token: false,
  category: '', language: '', updated_at: '2026-01-01', tags: [], notes: '', series: [],
}
const page = {
  name: '工作库.db', writable: true, total: 1, page: 1, page_size: 20, items: [manga],
  stats: { total: 1, pending: 1, organized: 0, packed: 0, error: 0 },
}
const completed = {
  task_id: 'A', phase: 'scanning', status: 'completed',
  result: { total: 2, new: 1, updated: 1, stale_packed: 0, restored_packed: 0, removed: 0, warnings: ['一条扫描提示'] },
}
function button(app: VueWrapper, label: string) {
  const button = app.findAll('button').find(b => b.text().includes(label))
  expect(button, label).toBeDefined()
  return button!
}
async function click(app: VueWrapper, label: string) {
  await button(app, label).trigger('click')
  await flushPromises()
}
afterEach(() => { vi.resetAllMocks(); vi.useRealTimers() })

it('扫描中可筛选、搜索并打开详情，禁止写入和切库，完成后刷新当前查询并保留草稿', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  const detail = {
    ...manga, target_folder: '作者', is_special: false, series: [{ id: 1, name: '四季', chapter: '1' }],
    tags: [{ id: 1, namespace: 'group', name: '甲', origin: 'manual' }],
  }
  api.resume.mockResolvedValue(page)
  api.getDetail.mockResolvedValue(detail)
  api.searchManga.mockResolvedValue(page)
  api.startScan.mockResolvedValue('A')
  api.taskProgress.mockResolvedValueOnce({ task_id: '' })
    .mockResolvedValueOnce({ ...completed, status: 'running', result: null }).mockResolvedValue(completed)
  api.taskSeen.mockResolvedValue(true)
  const app = mount(App)
  await flushPromises()
  await click(app, manga.title)
  await app.get('[aria-label="备注"]').setValue('保留草稿')
  await app.get('[aria-label="四季章节"]').setValue('2-3')
  await click(app, '离线扫描')
  expect(app.get('header').text()).toContain('暂停写入')
  await click(app, '待整理')
  await app.get('[aria-label="搜索标题"]').setValue('建档')
  await app.get('form[role=search]').trigger('submit')
  await flushPromises()
  expect(api.searchManga).toHaveBeenLastCalledWith(1, '建档', 'pending')
  await click(app, manga.title)
  for (const label of ['离线扫描', '补全标签', '全库打包', '设置', '只读打开', '自动整理', '打包入库', '刷新标签', '保存修改', '手动', '更新章节', '退出系列']) {
    expect(button(app, label).element.matches(':disabled'), label).toBe(true)
  }
  await app.get('[aria-label="四季章节"]').trigger('keydown', { key: 'Enter' })
  for (const label of ['打包入库', '保存修改', '手动']) await click(app, label)
  for (const write of [api.saveManga, api.setTagManual, api.packManga, api.setChapter]) expect(write).not.toHaveBeenCalled()
  api.searchManga.mockClear()
  api.getDetail.mockResolvedValue({ ...detail, title: '扫描后的标题' })
  await vi.advanceTimersByTimeAsync(400)
  expect(api.searchManga).toHaveBeenCalledWith(1, '建档', 'pending')
  expect(app.get('aside h2').text()).toBe('扫描后的标题')
  expect(app.get<HTMLTextAreaElement>('[aria-label="备注"]').element.value).toBe('保留草稿')
  expect(app.get<HTMLInputElement>('[aria-label="四季章节"]').element.value).toBe('2-3')
  for (const label of ['设置', '打包入库', '保存修改', '手动', '更新章节']) {
    expect(button(app, label).element.matches(':disabled'), label).toBe(false)
  }
  app.unmount()
})

it('重开后等待任务进度时可浏览，确认没有运行中任务后恢复写入', async () => {
  let finish!: (progress: { task_id: string }) => void
  api.resume.mockResolvedValue(page)
  api.taskProgress.mockReturnValue(new Promise(done => { finish = done }))
  api.getDetail.mockResolvedValue({ ...manga, target_folder: '作者' })
  const app = mount(App)
  await flushPromises()
  await click(app, manga.title)
  for (const label of ['打包入库', '离线扫描', '只读打开', '设置']) {
    expect(button(app, label).element.matches(':disabled'), label).toBe(true)
  }
  finish({ task_id: '' })
  await flushPromises()
  expect(button(app, '打包入库').element.matches(':disabled')).toBe(false)
  app.unmount()
})

it.each([true, false])('单本打包中搜索并查看另一本，保持禁写，完成后刷新当前详情，打包成功 %s', async success => {
  const first = { ...manga, target_folder: '作者' }
  const second = { ...first, gid: 'ehv:2', title: '第二本' }
  let finish!: () => void
  api.resume.mockResolvedValue(page)
  api.taskProgress.mockResolvedValue({ task_id: '' })
  api.getDetail.mockImplementation(async gid => gid === first.gid ? first : second)
  api.searchManga.mockImplementation(async (_, title) => title ? { ...page, items: [second] } : page)
  api.packManga.mockReturnValue(new Promise((resolve, reject) => {
    finish = () => success
      ? resolve({ path: '作者/首本.cbz', pages: 3, skipped: ['旧件清理失败'] })
      : reject(new Error('入库路径冲突'))
  }))
  const app = mount(App)
  await flushPromises()
  await click(app, first.title)
  await click(app, '打包入库')
  expect(app.get('aside').text()).toContain('打包中')
  await app.get('[aria-label="搜索标题"]').setValue('第二')
  await app.get('form[role=search]').trigger('submit')
  await flushPromises()
  await click(app, second.title)
  await app.get('[aria-label="备注"]').setValue('第二本草稿')
  for (const label of ['打包入库', '保存修改', '离线扫描', '全库打包', '设置', '只读打开']) {
    expect(button(app, label).element.matches(':disabled'), label).toBe(true)
  }
  await click(app, '打包入库')
  expect(api.packManga).toHaveBeenCalledTimes(1)
  expect(api.packManga).toHaveBeenCalledWith(first.gid)
  api.searchManga.mockClear()
  api.getDetail.mockResolvedValueOnce({ ...second, title: '第二本刷新后' })
  finish()
  await flushPromises()
  expect(api.searchManga).toHaveBeenCalledWith(1, '第二', '')
  expect(app.get('aside h2').text()).toBe('第二本刷新后')
  expect(app.get<HTMLTextAreaElement>('[aria-label="备注"]').element.value).toBe('第二本草稿')
  expect(button(app, '保存修改').element.matches(':disabled')).toBe(false)
  expect(button(app, '全库打包').element.matches(':disabled')).toBe(false)
  const feedback = success ? '旧件清理失败' : '入库路径冲突'
  expect(app.get('aside').text()).not.toContain(feedback)
  await click(app, '清除筛选')
  await click(app, first.title)
  expect(app.get('aside').text()).toContain(feedback)
  expect(button(app, '打包入库').element.matches(':disabled')).toBe(false)
  app.unmount()
})

it('打包期间可浏览筛选目录、系列和成员，禁止新增系列、修改成员和拖放', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  const series = { name: '四季', series_id: 1, children: [{ gid: manga.gid, name: '春' }] }
  api.resume.mockResolvedValue(page)
  api.getDetail.mockResolvedValue(manga)
  api.searchManga.mockResolvedValue(page)
  api.loadTree.mockResolvedValue([{ name: '作者', children: [series] }])
  api.getSeries.mockResolvedValue({ ...series, members: [manga] })
  api.taskProgress.mockResolvedValueOnce({ task_id: 'P', phase: 'packing', status: 'running' })
    .mockResolvedValue({ task_id: 'P', phase: 'packing', status: 'failed', message: '打包失败' })
  api.taskSeen.mockResolvedValue(false)
  const app = mount(App)
  await flushPromises()
  await click(app, '目录树')
  await app.get('[aria-label="搜索目录树"]').setValue('春')
  await click(app, '作者')
  await click(app, '全选')
  for (const label of ['打包整个目录', '整理所选', '新建系列', '加入系列', '识别系列']) {
    expect(button(app, label).element.matches(':disabled'), label).toBe(true)
  }
  await click(app, '四季')
  expect(api.getSeries).toHaveBeenCalledWith(1)
  for (const label of ['改名', '删除系列', '移出']) {
    expect(button(app, label).element.matches(':disabled'), label).toBe(true)
  }
  expect(app.get('[data-gid]').attributes('draggable')).toBe('false')
  await click(app, '查看')
  expect(app.get('aside h2').text()).toBe(manga.title)
  await vi.advanceTimersByTimeAsync(400)
  expect(app.text()).not.toContain('打包失败')
  expect(api.loadTree).toHaveBeenCalledTimes(2)
  expect(app.get('[data-gid]').attributes('draggable')).toBe('true')
  expect(app.get<HTMLInputElement>('[aria-label="搜索目录树"]').element.value).toBe('春')
  app.unmount()
})

it('首条进度即完成时只提示一次，刷新名单与打开的详情并保留未保存备注', async () => {
  api.resume.mockResolvedValue(page)
  api.taskProgress.mockResolvedValueOnce({ task_id: '' }).mockResolvedValue(completed)
  api.startScan.mockResolvedValue('A')
  api.taskSeen.mockResolvedValueOnce(true).mockResolvedValue(false)
  api.searchManga.mockResolvedValue({ ...page, stats: { ...page.stats, total: 2 }, total: 2 })
  api.getDetail.mockResolvedValueOnce(manga).mockResolvedValue({ ...manga, title: '导出库原标题' })
  const app = mount(App)
  await flushPromises()
  await click(app, '按目录建档')
  await app.get('textarea[aria-label="备注"]').setValue('编辑中')
  await click(app, '离线扫描')
  expect(app.text()).toContain('一条扫描提示')
  expect(app.text()).toContain('新增 1')
  expect(app.text()).not.toContain('来源冲突')
  expect(app.get('[aria-label="仪表盘"]').text()).toMatch(/全部漫画\s*2/)
  expect(app.get<HTMLInputElement>('input[aria-label="原标题"]').element.value).toBe('导出库原标题')
  expect(app.get<HTMLTextAreaElement>('textarea[aria-label="备注"]').element.value).toBe('编辑中')
  app.unmount()
  const reopened = mount(App)
  await flushPromises()
  expect(reopened.text()).not.toContain('一条扫描提示')
  reopened.unmount()
})

it('扫描摘要单独统计来源冲突，展开提示可逐行核对完整目录名', async () => {
  const conflict = `ehv:1 对应多个下载目录\n1-版本  A\n1-${'B'.repeat(100)}`
  api.resume.mockResolvedValue(page)
  api.taskProgress.mockResolvedValue({
    ...completed, result: { ...completed.result, source_conflicts: 1, warnings: [conflict, '其他提示'] },
  })
  api.taskSeen.mockResolvedValue(true)
  api.searchManga.mockResolvedValue(page)
  const app = mount(App)
  await flushPromises()
  const bar = app.get('[aria-label="后台任务"]')
  expect(bar.get('p').text()).toContain('因来源冲突跳过 1 本，展开提示查看目录')
  expect(bar.get('details summary').text()).toContain('查看 2 条提示')
  const list = bar.get('details ul')
  expect(list.classes()).toEqual(expect.arrayContaining(['whitespace-pre-wrap', 'wrap-anywhere']))
  expect(list.get('li').element.textContent).toBe(conflict)
  app.unmount()
})

it('重开窗口后追踪原任务，忽略其他 ID 并显示实际失败原因', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  api.resume.mockResolvedValue(page)
  api.taskProgress.mockResolvedValueOnce({ ...completed, status: 'running', current: 1, total: 2, message: '核对 CBZ', result: null })
    .mockResolvedValueOnce({ ...completed, task_id: 'B' })
    .mockResolvedValueOnce({ ...completed, status: 'failed', result: null, message: '提交失败' })
  api.taskSeen.mockResolvedValue(true)
  api.searchManga.mockResolvedValue(page)
  const app = mount(App)
  await flushPromises()
  expect(app.text()).toContain('核对 CBZ')
  const button = app.findAll('button').find(b => b.text().includes('离线扫描'))!
  expect(button.attributes('disabled')).toBeDefined()
  await vi.advanceTimersByTimeAsync(1500)
  expect(app.text()).toContain('提交失败')
  expect(app.text()).not.toContain('一条扫描提示')
  expect(button.attributes('disabled')).toBeUndefined()
  app.unmount()
})

it('拒绝启动与任务过期后都能再次扫描，迟到的旧结果不覆盖新任务', async () => {
  let resolve!: (v: boolean) => void
  const late = new Promise<boolean>(done => { resolve = done })
  api.resume.mockResolvedValue(page)
  api.searchManga.mockResolvedValue(page)
  api.taskProgress.mockResolvedValueOnce(completed)
    .mockRejectedValueOnce(new Error('任务已过期'))
    .mockResolvedValueOnce({ ...completed, task_id: 'C', status: 'failed', result: null, message: '导出库损坏' })
  api.taskSeen.mockResolvedValueOnce(late).mockResolvedValue(true)
  api.startScan.mockRejectedValueOnce(new Error('工作库正忙')).mockResolvedValueOnce('B').mockResolvedValueOnce('C')
  const app = mount(App)
  await flushPromises()
  await click(app, '离线扫描')
  expect(app.text()).toContain('工作库正忙')
  await click(app, '离线扫描')
  expect(app.text()).toContain('任务已过期')
  await click(app, '离线扫描')
  resolve(true)
  await flushPromises()
  expect(app.text()).toContain('导出库损坏')
  expect(app.text()).not.toContain('一条扫描提示')
  app.unmount()
})

it('全库打包先确认，完成后分开报告失败和警告，保留未保存的草稿', async () => {
  const packed = { ...manga, status: 'packed', packed_path: '作者/已入库.cbz' }
  const result = {
    total: 4, success: 2, skipped: 1, failed: 1,
    warnings: ['ehv:1：旧件清理失败：旧件.cbz'], errors: ['ehv:2：名称冲突或路径不安全'],
  }
  api.resume.mockResolvedValue(page)
  api.taskProgress.mockResolvedValueOnce({ task_id: '' }).mockResolvedValue({
    task_id: 'P', phase: 'packing', status: 'completed', result,
  })
  api.startPackAll.mockResolvedValue('P')
  api.taskSeen.mockResolvedValue(true)
  api.searchManga.mockResolvedValue({ ...page, stats: { ...page.stats, packed: 2 } })
  api.getDetail.mockResolvedValueOnce(manga).mockResolvedValue(packed)

  const app = mount(App)
  await flushPromises()
  await click(app, '按目录建档')
  await app.get('textarea[aria-label="备注"]').setValue('未提交')
  await click(app, '全库打包')
  expect(app.get('[role=dialog]').text()).toContain('全部已分组')
  await click(app, '取消')
  expect(app.find('[aria-label="后台任务"]').exists()).toBe(false)
  await click(app, '全库打包')
  await click(app, '开始打包')
  const bar = app.get('[aria-label="后台任务"]')
  expect(bar.text()).toContain('打包 4 本 · 成功 2 · 未变化跳过 1 · 失败 1')
  const [errors, warnings] = bar.findAll('details')
  expect(errors.text()).toContain('ehv:2：名称冲突')
  expect(warnings.text()).toContain('ehv:1：旧件清理失败')
  expect(app.get('[aria-label="漫画详情"]').text()).toContain('作者/已入库.cbz')
  expect(app.get('[aria-label="仪表盘"]').text()).toMatch(/已入库\s*2/)
  expect(app.get<HTMLTextAreaElement>('textarea[aria-label="备注"]').element.value).toBe('未提交')
  app.unmount()
})

it('目录打包覆盖全部作品，重复系列成员只计一次，重开窗口后继续跟踪并只提示一次', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  const second = { gid: 'ehv:2', name: '第二册' }
  api.loadTree.mockResolvedValue([{ name: '目录甲', children: [
    { gid: 'ehv:1', name: '第一册' },
    { series_id: 1, name: '系列甲', children: [second] },
    { series_id: 2, name: '系列乙', children: [second] },
  ] }])
  api.resume.mockResolvedValue(page)
  api.searchManga.mockResolvedValue(page)
  api.startBatchPack.mockImplementation(async (gids: string[]) => {
    if (gids.join(',') !== 'ehv:1,ehv:2') throw new Error('目录范围有误')
    return 'P'
  })
  const running = { task_id: 'P', phase: 'packing', status: 'running', current: 1, total: 2, message: '正在打包 · ehv:1' }
  const done = { ...running, status: 'completed', current: 2, result: { total: 2, success: 1, skipped: 1, failed: 0 } }
  api.taskProgress.mockResolvedValueOnce({ task_id: '' }).mockResolvedValueOnce(running).mockResolvedValueOnce(running)
    .mockResolvedValueOnce(completed).mockResolvedValue(done)
  api.taskSeen.mockResolvedValueOnce(true).mockResolvedValue(false)
  const app = mount(App)
  await flushPromises()
  await click(app, '目录树')
  await click(app, '目录甲')
  await app.get('input[aria-label="选择第一册"]').setValue(true)
  await click(app, '打包整个目录')
  expect(app.text()).toContain('正在打包 · ehv:1')
  for (const label of ['打包整个目录', '全库打包']) {
    expect(app.findAll('button').find(b => b.text() === label)?.attributes('disabled')).toBeDefined()
  }
  app.unmount()
  const continued = mount(App)
  await flushPromises()
  expect(continued.text()).toContain('1 / 2')
  await vi.advanceTimersByTimeAsync(1500)
  expect(continued.text()).not.toContain('一条扫描提示')
  expect(continued.text()).toContain('打包 2 本 · 成功 1 · 未变化跳过 1 · 失败 0')
  continued.unmount()
  const reopened = mount(App)
  await flushPromises()
  expect(reopened.text()).not.toContain('打包 2 本')
  reopened.unmount()
})

it.each([true, false])('待整理和未分组目录不提供目录打包或系列入口，含待整理作品 %s', async populated => {
  api.resume.mockResolvedValue(page)
  api.taskProgress.mockResolvedValue({ task_id: '' })
  const children = [{ gid: 'ehv:1', name: '样本' }]
  api.loadTree.mockResolvedValue([
    { name: '待整理', status: populated ? 'pending' : '', children: populated ? children : [] },
    { name: '_unknown', status: 'organized', children },
  ])
  const app = mount(App)
  await flushPromises()
  await click(app, '目录树')
  for (const root of app.get('[aria-label="漫画目录树"]').findAll('button')) {
    await root.trigger('click')
    expect(app.text()).not.toContain('打包整个目录')
    expect(app.text()).not.toContain('识别系列')
    expect(app.text()).not.toContain('新建系列')
  }
  app.unmount()
})

it('工作库恢复完成后再读取该库的未读任务', async () => {
  let finish!: (p: typeof page) => void
  api.resume.mockReturnValue(new Promise(done => { finish = done }))
  let ready = false
  api.taskProgress.mockImplementation(async () => ready ? completed : { task_id: '' })
  api.taskSeen.mockResolvedValue(true)
  api.searchManga.mockResolvedValue(page)
  const app = mount(App)
  await flushPromises()
  ready = true
  finish(page)
  await flushPromises()
  expect(app.text()).toContain('一条扫描提示')
  app.unmount()
})

it('保存当前工作库设置后保留未提交的备注和正在查看的详情', async () => {
  api.resume.mockResolvedValue(page)
  api.taskProgress.mockResolvedValue({ task_id: '' })
  api.searchManga.mockResolvedValue(page)
  api.getDetail.mockResolvedValue(manga)
  api.currentPaths.mockResolvedValue({ database: '/sample/work.db' })
  api.configure.mockResolvedValue(page)
  const app = mount(App)
  await flushPromises()
  await click(app, '按目录建档')
  await app.get('textarea[aria-label="备注"]').setValue('未保存的草稿')
  await click(app, '设置')
  await app.get('input[aria-label="导出库"]').setValue('/sample/export.db')
  await app.get('[role="dialog"] form').trigger('submit')
  await flushPromises()
  expect(app.find('[role="dialog"]').exists()).toBe(false)
  expect(app.get<HTMLTextAreaElement>('textarea[aria-label="备注"]').element.value).toBe('未保存的草稿')
  app.unmount()
})
