import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, expect, it, vi } from 'vitest'
import Settings from './Settings.vue'
import './test/dialog'

const { saved, syncTags, reveal, revealLogs, currentPaths, currentNetwork } = vi.hoisted(() => ({
  saved: vi.fn(), syncTags: vi.fn(), reveal: vi.fn(), revealLogs: vi.fn(), currentPaths: vi.fn(), currentNetwork: vi.fn(),
}))
vi.mock('./settings', () => ({
  currentPaths, currentNetwork, syncTags, reveal, revealLogs,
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

it('日常设置收起工作库操作，切换时默认打开已有库，返回后保留路径和网络草稿', async () => {
  currentNetwork.mockResolvedValue({ cookie: 'sample', proxy: '', delay: 1 })
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  const button = (label: string) => panel.findAll('button').find(b => b.text() === label)!
  const input = (label: string) => panel.get<HTMLInputElement>('input[aria-label="'+label+'"]')
  expect(panel.find('[aria-pressed]').exists()).toBe(false)
  expect(input('工作库').element.readOnly).toBe(true)
  await input('下载源').setValue('/sample/draft')
  await panel.get('summary').trigger('click')
  await panel.get('details').trigger('toggle')
  await flushPromises()
  await panel.get('button[aria-label="清除 Cookie"]').trigger('click')
  await button('切换工作库').trigger('click')
  expect(button('打开工作库').attributes('aria-pressed')).toBe('true')
  expect(panel.get('footer').text()).toContain('返回设置')
  expect(panel.get('footer').text()).not.toContain('取消')
  expect(panel.text()).toContain('只保存一套路径和网络设置')
  expect(input('工作库').element.value).toBe('')
  const paths = panel.get('details')
  expect(paths.get('summary').text()).toContain('其他路径')
  expect(paths.attributes('open')).toBeUndefined()
  await paths.get('summary').trigger('click')
  expect(input('下载源').element.value).toBe('')
  await input('下载源').setValue('/sample/other')
  await button('返回设置').trigger('click')
  expect(panel.emitted('cancel')).toBeUndefined()
  expect(saved).not.toHaveBeenCalled()
  expect(currentPaths).toHaveBeenCalledTimes(1)
  expect(input('下载源').element.value).toBe('/sample/draft')
  expect(input('工作库').element.value).toBe('/sample/work.db')
  await panel.get('form').trigger('submit')
  await flushPromises()
  expect(saved.mock.lastCall?.[0]).toMatchObject({ mode: 'save', cookie: '', paths: { ehviewer_download: '/sample/draft' } })
  expect(panel.emitted('saved')).toHaveLength(1)
})

it('首次使用或只读打开时直接提供三项工作库操作，默认新建', async () => {
  const panel = mount(Settings, { props: { writable: false } })
  const options = panel.findAll('button[aria-pressed]')
  expect(options.map(b => b.text())).toEqual(['打开工作库', '新建工作库', '从旧库导入'])
  expect(options.find(b => b.attributes('aria-pressed') === 'true')?.text()).toBe('新建工作库')
  expect(panel.text()).not.toContain('返回设置')
  expect(panel.get('footer').text()).toContain('取消')
  expect(currentPaths).not.toHaveBeenCalled()
})

it('离开当前设置后隐藏同步操作', async () => {
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  await panel.findAll('button').find(b => b.text() === '切换工作库')!.trigger('click')
  for (const label of ['新建工作库', '从旧库导入', '打开工作库']) {
    await panel.findAll('button').find(b => b.text() === label)!.trigger('click')
    if (label === '打开工作库') await panel.get('summary').trigger('click')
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
  async function checkDraft() {
    const source = panel.get<HTMLInputElement>('[aria-label="下载源"]')
    await source.setValue('/sample/draft')
    await button('打开日志目录').trigger('click')
    await flushPromises()
    expect(source.element.value).toBe('/sample/draft')
  }
  await checkDraft()
  await button('切换工作库').trigger('click')
  await panel.get('summary').trigger('click')
  await checkDraft()
  await button('新建工作库').trigger('click')
  await checkDraft()
  await button('从旧库导入').trigger('click')
  await checkDraft()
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

it('展开当前网络设置才显示原值，折叠后保留草稿，未改动的字段不回传', async () => {
  currentNetwork.mockResolvedValue({ cookie: 'sample=abc', proxy: 'http://localhost:7890', delay: 2.25 })
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  const input = (label: string) => panel.get<HTMLInputElement>('input[aria-label="'+label+'"]')
  expect(currentNetwork).not.toHaveBeenCalled()
  const details = panel.get('details')
  await details.get('summary').trigger('click')
  await details.trigger('toggle')
  await flushPromises()
  expect(input('Cookie').element.type).toBe('text')
  expect(input('代理地址').element.type).toBe('text')
  expect(input('Cookie').element.value).toBe('sample=abc')
  expect(input('代理地址').element.value).toBe('http://localhost:7890')
  expect(input('请求延迟（秒）').element.value).toBe('2.25')
  expect(input('请求延迟（秒）').element.validity.stepMismatch).toBe(false)
  await input('代理地址').setValue('http://localhost:8080')
  await details.get('summary').trigger('click')
  await details.get('summary').trigger('click')
  await details.trigger('toggle')
  await flushPromises()
  expect(currentNetwork).toHaveBeenCalledTimes(1)
  expect(input('代理地址').element.value).toBe('http://localhost:8080')
  await panel.get('form').trigger('submit')
  await flushPromises()
  const submitted = saved.mock.lastCall?.[0]
  expect(submitted.proxy).toBe('http://localhost:8080')
  expect(submitted.cookie).toBeUndefined()
  expect(submitted.delay).toBeUndefined()
  expect(JSON.stringify(submitted)).not.toContain('sample=abc')
})

it('点击输入框内的 × 只清空草稿，保存后才提交空值，零延迟可见', async () => {
  currentNetwork.mockResolvedValue({ cookie: 'sample=abc', proxy: 'http://localhost:7890', delay: 0 })
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  const input = (label: string) => panel.get<HTMLInputElement>('input[aria-label="'+label+'"]')
  await panel.get('summary').trigger('click')
  await panel.get('details').trigger('toggle')
  await flushPromises()
  expect(input('请求延迟（秒）').element.value).toBe('0')
  expect(panel.find('input[type=checkbox]').exists()).toBe(false)
  const clear = panel.get('button[aria-label="清除 Cookie"]')
  expect(clear.text()).toBe('×')
  await clear.trigger('click')
  expect(input('Cookie').element.value).toBe('')
  expect(panel.find('button[aria-label="清除 Cookie"]').exists()).toBe(false)
  expect(saved).not.toHaveBeenCalled()
  await input('请求延迟（秒）').setValue('2.5')
  await panel.get('form').trigger('submit')
  await flushPromises()
  const submitted = saved.mock.lastCall?.[0]
  expect(submitted.cookie).toBe('')
  expect(submitted.proxy).toBeUndefined()
  expect(submitted.delay).toBe(2.5)
})

it('取消清空不会保存，可在清空后直接重新填写', async () => {
  currentNetwork.mockResolvedValue({ cookie: 'sample', proxy: 'http://localhost:7890', delay: 1 })
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  await panel.get('summary').trigger('click')
  await panel.get('details').trigger('toggle')
  await flushPromises()
  await panel.get('button[aria-label="清除 代理地址"]').trigger('click')
  const proxy = panel.get<HTMLInputElement>('[aria-label="代理地址"]')
  expect(proxy.element.value).toBe('')
  await proxy.setValue('http://localhost:8080')
  expect(panel.find('button[aria-label="清除 代理地址"]').exists()).toBe(true)
  await panel.findAll('button').find(b => b.text() === '取消')!.trigger('click')
  expect(panel.emitted('cancel')).toHaveLength(1)
  expect(saved).not.toHaveBeenCalled()
})

it('切到新建、导入或打开时不带入当前库的凭据，提交时不误清空', async () => {
  currentNetwork.mockResolvedValue({ cookie: 'sample=abc', proxy: 'http://localhost:7890', delay: 0 })
  const panel = mount(Settings, { props: { writable: true } })
  await flushPromises()
  await panel.get('summary').trigger('click')
  await panel.get('details').trigger('toggle')
  await flushPromises()
  await panel.findAll('button').find(b => b.text() === '切换工作库')!.trigger('click')
  for (const label of ['新建工作库', '从旧库导入', '打开工作库']) {
    await panel.findAll('button').find(b => b.text() === label)!.trigger('click')
    const network = panel.findAll('details').find(d => d.get('summary').text() === 'ExHentai 网络设置')!
    await network.get('summary').trigger('click')
    await network.trigger('toggle')
    expect(panel.get<HTMLInputElement>('[aria-label="Cookie"]').element.value).toBe('')
    expect(panel.get<HTMLInputElement>('[aria-label="代理地址"]').element.value).toBe('')
  }
  expect(currentNetwork).toHaveBeenCalledTimes(1)
  await panel.get('[aria-label="工作库"]').setValue('/sample/work.db')
  await panel.get('form').trigger('submit')
  await flushPromises()
  const submitted = saved.mock.lastCall?.[0]
  expect(submitted.mode).toBe('open')
  expect(submitted.cookie).toBeUndefined()
  expect(submitted.proxy).toBeUndefined()
  expect(submitted.delay).toBeUndefined()
  expect(panel.emitted('opened')).toHaveLength(1)
})
