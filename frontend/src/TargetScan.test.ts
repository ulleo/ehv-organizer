import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { beforeEach, expect, it, vi } from 'vitest'
import App from './App.vue'
import { service } from './bridge'

const { invoke, subscribe } = vi.hoisted(() => ({ invoke: vi.fn(), subscribe: vi.fn() }))
vi.mock('@wailsio/runtime', () => ({ Call: { ByName: invoke }, Events: { On: subscribe } }))

const book = {
  gid: 'ehv:101', title: '', final_title: '四季 2-3', status: 'packed', tags: [], notes: '',
  target_folder: '作者', source_path: '', source_exists: false, packed_path: '作者/四季/四季 2-3.cbz',
  series: [{ id: 1, name: '四季', chapter: '2-3' }],
}
const page = {
  name: '工作库.db', writable: true, total: 1, page: 1, page_size: 20, items: [book],
  stats: { total: 1, pending: 0, organized: 0, packed: 1, error: 0 },
}

function button(app: VueWrapper, name: string) {
  const found = app.findAll('button').find(b => b.text() === name)
  expect(found, name).toBeDefined()
  return found!
}
async function click(app: VueWrapper, name: string) {
  await button(app, name).trigger('click')
  await flushPromises()
}

beforeEach(() => {
  vi.resetAllMocks()
  subscribe.mockReturnValue(() => {})
})

it('只有书库时手动发现 CBZ，浏览不受影响，按扫描结果刷新列表并区分发现与完整校验', async () => {
  const scan = { task_id: 'T', phase: 'target_scanning' }
  invoke.mockImplementation(async (method: string, id?: string) => {
    switch (method) {
      case service + '.Resume': return { ...page, total: 0, items: [], stats: { ...page.stats, total: 0, packed: 0 } }
      case service + '.TaskProgress': return id ? { ...scan, status: 'running', current: 2, total: 6 } : { task_id: '' }
      case service + '.StartTargetScan': return 'T'
      case service + '.TaskSeen': return true
      case service + '.Search': return page
      case service + '.Detail': return book
      default: throw new Error(method)
    }
  })
  const app = mount(App)
  await flushPromises()
  expect(app.text()).toContain('整理库中还没有漫画')
  expect(invoke).not.toHaveBeenCalledWith(service + '.StartTargetScan')
  await click(app, '扫描目标书库')
  const bar = app.get('[aria-label="后台任务"]')
  expect(bar.text()).toContain('扫描目标书库')
  expect(bar.text()).toContain('2 / 6')
  for (const name of ['扫描目标书库', '离线扫描', '深度校验', '全库打包', '设置', '只读打开…']) {
    expect(button(app, name).element.matches(':disabled'), name).toBe(true)
  }
  expect(button(app, '搜索').element.matches(':disabled')).toBe(false)
  subscribe.mock.calls[0][1]({ data: { ...scan, status: 'completed', result: {
    total: 6, verified: 1, new: 1, moved: 0, missing: 0, unverified: 1, review: 5,
    warnings: ['社团/春.cbz 缺少 ComicInfo.xml', '社团/夏 无法访问'],
  } } })
  await flushPromises()
  for (const label of ['发现 6', '完整校验通过 1', '恢复或补录 1', '跟随移动 0', '缺包 0', '未核验 1', '需核对 5']) {
    expect(bar.text()).toContain(label)
  }
  expect(bar.text()).not.toContain('清理')
  expect(bar.get('details').text()).toContain('社团/春.cbz 缺少 ComicInfo.xml')
  expect(button(app, '扫描目标书库').element.matches(':disabled')).toBe(false)
  await click(app, book.final_title)
  expect(app.get('aside').text()).toContain('已入库')
  expect(app.get('aside').text()).toContain(book.packed_path)
  expect(app.get('aside').text()).not.toContain('原标题')
  expect(app.get('aside').text()).toContain('未关联下载源')
  app.unmount()
})
