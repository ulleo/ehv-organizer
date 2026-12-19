import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import App from './App.vue'

const api = vi.hoisted(() => ({
  resume: vi.fn(), getDetail: vi.fn(), searchManga: vi.fn(), loadTree: vi.fn(),
  startFetchTags: vi.fn(), taskProgress: vi.fn(), taskSeen: vi.fn(),
}))
vi.mock('./settings', () => api)
vi.mock('./library', () => api)
vi.mock('./taskApi', () => api)

const manga = {
  gid: 'ehv:1', status: 'packed', title: '初始标题', final_title: '', has_token: true,
  category: '', language: '', updated_at: '2026-01-01', tags: [], notes: '', series: [],
}
const page = {
  name: '工作库.db', writable: true, total: 1, page: 1, page_size: 20, items: [manga],
  stats: { total: 1, pending: 0, organized: 0, packed: 1, error: 0 },
}
const completed = {
  task_id: 'tags', phase: 'fetching_tags', status: 'completed',
  result: { total: 2, fetched: 1, skipped: 1, warnings: ['ehv:2 缺少令牌'] },
}

async function click(app: VueWrapper, label: string) {
  const button = app.findAll('button').find(b => b.text().includes(label))
  expect(button, label).toBeDefined()
  await button!.trigger('click')
  await flushPromises()
}

async function open() {
  api.resume.mockResolvedValue(page)
  api.taskSeen.mockResolvedValue(true)
  api.taskProgress.mockResolvedValueOnce({ task_id: '' }).mockResolvedValue(completed)
  api.startFetchTags.mockResolvedValue('tags')
  const app = mount(App, { attachTo: document.body })
  await flushPromises()
  return app
}

afterEach(() => { vi.resetAllMocks(); vi.useRealTimers() })

it('顶栏只补全无标签漫画，按当前任务呈现进度和结果，完成后保留详情草稿', async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  const app = await open()
  const fresh = { ...manga, title: '网站标题', status: 'organized',
    tags: [{ namespace: 'group', name: '自动组', origin: 'exhentai', id: 9 }] }
  api.taskProgress.mockResolvedValueOnce({ ...completed, status: 'running', current: 1, total: 2,
    message: '正在拉取标签 ehv:1', result: null })
    .mockResolvedValueOnce({ ...completed, task_id: 'other', result: { ...completed.result, warnings: ['无关结果'] } })
  api.getDetail.mockResolvedValueOnce(manga).mockResolvedValue(fresh)
  api.searchManga.mockResolvedValue({ ...page, items: [fresh], stats: { ...page.stats, packed: 0, organized: 1 } })
  await click(app, '初始标题')
  await click(app, '编辑')
  await app.get('input[aria-label="整理后标题"]').setValue('整理草稿')
  await app.get('input[aria-label="命名空间"]').setValue('artist')
  await app.get('input[aria-label="标签名称"]').setValue('本地草稿')
  await app.get('aside form').trigger('submit')
  await click(app, '更多工具')
  const fetch = app.get('#library-tools').findAll('button').find(b => b.text().includes('补全标签'))!
  expect(fetch.isVisible()).toBe(true)
  await click(app, '补全标签')
  expect(app.get('#library-tools').isVisible()).toBe(false)
  expect(api.startFetchTags).toHaveBeenCalledWith(null)
  expect(app.text()).toContain('正在拉取标签 ehv:1')
  await app.get('textarea[aria-label="备注"]').setValue('拉取中编辑')
  await vi.advanceTimersByTimeAsync(5000)
  expect(app.text()).not.toContain('无关结果')
  await vi.advanceTimersByTimeAsync(5000)
  expect(app.text()).toContain('拉取标签 2 本')
  expect(app.text()).toContain('成功 1')
  expect(app.text()).toContain('跳过 1')
  expect(app.text()).toContain('ehv:2 缺少令牌')
  expect(app.get('[aria-label="仪表盘"]').text()).toMatch(/已整理\s*1/)
  expect(app.get('[aria-label="漫画列表"]').text()).toContain('网站标题')
  expect(app.get<HTMLInputElement>('input[aria-label="原标题"]').element.value).toBe('网站标题')
  expect(app.get<HTMLInputElement>('input[aria-label="整理后标题"]').element.value).toBe('整理草稿')
  expect(app.get<HTMLTextAreaElement>('textarea[aria-label="备注"]').element.value).toBe('拉取中编辑')
  expect(app.get('aside [aria-label="作者"]').text()).toContain('本地草稿')
  expect(app.get('aside [aria-label="社团"]').text()).toContain('自动组')
  app.unmount()
})

it('单本可刷新已有标签，再次拉取先清除旧提示，手动标签仍可核对', async () => {
  const app = await open()
  api.taskProgress.mockResolvedValueOnce({ ...completed, result: { total: 1, fetched: 1, skipped: 0, warnings: [] } })
  const manual = { id: 1, namespace: 'group', name: '手动组', origin: 'manual' }
  api.getDetail.mockResolvedValueOnce({ ...manga, tags: [manual] }).mockResolvedValue({ ...manga, tags: [
    manual, { id: 2, namespace: 'artist', name: '网站作者', origin: 'exhentai' },
  ] })
  api.searchManga.mockResolvedValue(page)
  await click(app, '初始标题')
  await click(app, '刷新标签')
  expect(api.startFetchTags).toHaveBeenCalledWith(['ehv:1'])
  expect(app.text()).toContain('拉取标签 1 本')
  await click(app, '编辑')
  expect(app.get('[aria-label="取消手动 group:手动组"]').text()).toBe('手动')
  expect(app.get('[aria-label="标为手动 artist:网站作者"]').text()).toBe('自动')
  api.startFetchTags.mockResolvedValueOnce('next')
  api.taskProgress.mockResolvedValueOnce({ task_id: 'next', status: 'failed', message: '无法读取导出库' })
  await click(app, '刷新标签')
  expect(app.text()).not.toContain('拉取标签 1 本')
  expect(app.text()).toContain('无法读取导出库')
  app.unmount()
})

it('目录刷新覆盖下级系列、去重共享作品，按返回结果更新目录树', async () => {
  const app = await open()
  api.searchManga.mockResolvedValue(page)
  const chapter = { name: '首章', gid: 'ehv:2', status: 'packed' }
  const folder = { name: '示例目录', status: 'packed', children: [
    { name: '第一组', series_id: 1, children: [chapter] },
    { name: '第二组', series_id: 2, children: [chapter] },
    { name: '初始标题', gid: 'ehv:1', status: 'packed' },
  ] }
  api.loadTree.mockResolvedValueOnce([folder, { name: '其他目录', children: [{ gid: 'ehv:3', name: '目录外' }] }])
    .mockResolvedValue([{ ...folder, children: [{ gid: 'ehv:1', name: '更新后的标题', status: 'organized' }] }])
  await click(app, '目录树')
  await click(app, '示例目录')
  await click(app, '刷新目录标签')
  expect(api.startFetchTags).toHaveBeenCalledWith(['ehv:2', 'ehv:1'])
  expect(app.get('[aria-label="漫画目录树"]').text()).toContain('更新后的标题')
  app.unmount()
})
