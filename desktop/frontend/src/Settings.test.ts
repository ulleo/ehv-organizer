import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, expect, it, vi } from 'vitest'
import Settings from './Settings.vue'

const { saved, syncTags, reveal, revealLogs, currentPaths } = vi.hoisted(() => ({
  saved: vi.fn(), syncTags: vi.fn(), reveal: vi.fn(), revealLogs: vi.fn(), currentPaths: vi.fn(),
}))
vi.mock('./settings', () => ({
  currentPaths, syncTags, reveal, revealLogs,
  selectPath: async () => '/sample/legacy.yaml',
  preview: async () => ({
    mode: 'import', legacy_config: '/sample/legacy.yaml', legacy_database: '/sample/old.db',
    paths: { database: '', ehviewer_download: '/sample/downloads', kavita_library: '/sample/library' },
  }),
  configure: async (setup: {paths: { database: string }}) => {
    saved(setup)
    const { paths } = setup
    if (paths.database !== '/sample/work.db') throw new Error('请选择未占用的工作库文件名。')
    return { writable: true, name: 'work.db', total: 8 }
  },
}))

beforeEach(() => {
  vi.resetAllMocks()
  currentPaths.mockResolvedValue({
    database: '/sample/work.db', translations: '/sample/tags.json',
    ehviewer_download: '/sample/downloads', kavita_library: '/sample/library',
  })
})

it('预览旧配置后另选副本，失败时保留填写的路径以便重试', async () => {
  const panel = mount(Settings, { props: { writable: false } })
  expect(panel.text()).not.toContain('同步标签翻译')
  const button = (label: string) => panel.findAll('button').find(b => b.text() === label)!
  await button('从旧库导入').trigger('click')
  await button('选择 YAML').trigger('click')
  await flushPromises()
  const input = (label: string) => panel.get<HTMLInputElement>('input[aria-label="'+label+'"]')
  expect(input('旧版整理库').element.value).toBe('/sample/old.db')
  expect(input('下载源').element.value).toBe('/sample/downloads')
  expect(input('工作库').element.value).toBe('')
  await input('工作库').setValue('/sample/old.db')
  await panel.get('form').trigger('submit')
  await flushPromises()
  expect(panel.get('[role=alert]').text()).toContain('未占用')
  expect(input('书库').element.value).toBe('/sample/library')
  await input('工作库').setValue('/sample/work.db')
  await panel.get('form').trigger('submit')
  await flushPromises()
  expect(panel.emitted('opened')?.[0]).toEqual([{ writable: true, name: 'work.db', total: 8 }])
  expect(syncTags).not.toHaveBeenCalled()
})

it('当前工作库仅在点击同步后读取已保存的翻译文件，报告结果且保留设置草稿', async () => {
  syncTags.mockResolvedValue({ total: 7, imported: 3, updated: 1, errors: [] })
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  const source = panel.get<HTMLInputElement>('[aria-label="下载源"]')
  await source.setValue('/sample/other')
  expect(syncTags).not.toHaveBeenCalled()
  await panel.findAll('button').find(b => b.text() === '同步标签翻译')!.trigger('click')
  await flushPromises()
  expect(syncTags.mock.calls).toEqual([[]])
  expect(panel.get('[role=status]').text()).toContain('共 7 条，新增 3 条，更新 1 条')
  expect(panel.emitted('synced')).toHaveLength(1)
  expect(source.element.value).toBe('/sample/other')
  expect(saved).not.toHaveBeenCalled()
})

it('未设置翻译文件或路径已修改时禁止同步，保存设置也不触发同步', async () => {
  for (const translations of ['', '/sample/old.json']) {
    currentPaths.mockResolvedValueOnce({ database: '/sample/work.db', translations })
    const panel = mount(Settings, { props: { writable: true } })
    await flushPromises()
    const button = panel.findAll('button').find(b => b.text() === '同步标签翻译')!
    if (!translations) expect(button.attributes('disabled')).toBeDefined()
    await panel.get('[aria-label="标签翻译"]').setValue('/sample/new.json')
    expect(button.attributes('disabled')).toBeDefined()
    expect(panel.text()).toContain('选择翻译文件并保存设置')
    await button.trigger('click')
    await panel.get('form').trigger('submit')
    await flushPromises()
    expect(panel.emitted('saved')).toHaveLength(1)
    expect(syncTags).not.toHaveBeenCalled()
  }
})

it('离开当前设置后隐藏同步操作', async () => {
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  for (const label of ['新建工作库', '从旧库导入', '打开工作库']) {
    await panel.findAll('button').find(b => b.text() === label)!.trigger('click')
    await panel.get('[aria-label="标签翻译"]').setValue('/sample/tags.json')
    expect(panel.text()).not.toContain('同步标签翻译')
  }
  expect(syncTags).not.toHaveBeenCalled()
})

it('同步显示逐条错误和调用失败，重试时清除旧消息', async () => {
  syncTags.mockResolvedValueOnce({ total: 2, imported: 1, updated: 0, errors: ['无效的标签名'] })
    .mockRejectedValueOnce(new Error('工作库不可写'))
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  const button = panel.findAll('button').find(b => b.text() === '同步标签翻译')!
  await button.trigger('click')
  await flushPromises()
  expect(panel.get('[role=alert]').text()).toContain('无效的标签名')
  expect(panel.emitted('synced')).toHaveLength(1)
  await button.trigger('click')
  await flushPromises()
  expect(panel.get('[role=alert]').text()).toBe('工作库不可写')
  expect(panel.text()).not.toContain('无效的标签名')
  expect(panel.emitted('synced')).toHaveLength(1)
})

it('下载源和书库各自打开对应的根目录', async () => {
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  await panel.get('button[aria-label="打开下载源目录"]').trigger('click')
  await flushPromises()
  await panel.get('button[aria-label="打开书库目录"]').trigger('click')
  await flushPromises()
  expect(reveal.mock.calls).toEqual([['/sample/downloads'], ['/sample/library']])
})

it('各设置页都能独立打开日志目录，不提交或清空草稿', async () => {
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  const button = (label: string) => panel.findAll('button').find(b => b.text() === label)!
  for (const mode of ['当前设置', '新建工作库', '从旧库导入', '打开工作库']) {
    await button(mode).trigger('click')
    await flushPromises()
    const source = panel.get<HTMLInputElement>('[aria-label="下载源"]')
    await source.setValue('/sample/draft')
    await button('打开日志目录').trigger('click')
    await flushPromises()
    expect(source.element.value).toBe('/sample/draft')
  }
  expect(revealLogs.mock.calls).toEqual([[], [], [], []])
  expect(saved).not.toHaveBeenCalled()
})

it('尚未打开工作库时也能查看日志，失败后可重试', async () => {
  revealLogs.mockRejectedValueOnce(new Error('无法打开日志目录'))
  const panel = mount(Settings, { props: { writable: false } })
  const button = panel.findAll('button').find(b => b.text() === '打开日志目录')!
  await button.trigger('click')
  await flushPromises()
  expect(panel.get('[role=alert]').text()).toBe('无法打开日志目录')
  await button.trigger('click')
  await flushPromises()
  expect(panel.find('[role=alert]').exists()).toBe(false)
  expect(revealLogs).toHaveBeenCalledTimes(2)
})

it('网络设置只提交填写的字段，支持明确清除已保存的凭据', async () => {
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  const input = (label: string) => panel.get<HTMLInputElement>('input[aria-label="'+label+'"]')
  expect(input('Cookie').element.value).toBe('')
  expect(input('代理地址').element.value).toBe('')
  await input('请求延迟（秒）').setValue('2.5')
  await input('清除 Cookie').setValue(true)
  await panel.get('form').trigger('submit')
  await flushPromises()
  const submitted = saved.mock.lastCall?.[0]
  expect(submitted.cookie).toBe('')
  expect(submitted.proxy).toBeUndefined()
  expect(submitted.delay).toBe(2.5)
})
