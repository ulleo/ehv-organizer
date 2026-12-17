import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import App from './App.vue'

const api = vi.hoisted(() => ({
  resume: vi.fn(), getDetail: vi.fn(), searchManga: vi.fn(),
  startScan: vi.fn(), taskProgress: vi.fn(), taskSeen: vi.fn(),
}))
vi.mock('./settings', () => api)
vi.mock('./library', () => api)
vi.mock('./taskApi', () => api)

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
async function click(app: VueWrapper, label: string) {
  const button = app.findAll('button').find(b => b.text().includes(label))
  expect(button, label).toBeDefined()
  await button!.trigger('click')
  await flushPromises()
}
afterEach(() => { vi.resetAllMocks(); vi.useRealTimers() })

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
  expect(app.get('[aria-label="仪表盘"]').text()).toMatch(/全部漫画\s*2/)
  expect(app.get<HTMLInputElement>('input[aria-label="原标题"]').element.value).toBe('导出库原标题')
  expect(app.get<HTMLTextAreaElement>('textarea[aria-label="备注"]').element.value).toBe('编辑中')
  app.unmount()
  const reopened = mount(App)
  await flushPromises()
  expect(reopened.text()).not.toContain('一条扫描提示')
  reopened.unmount()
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
