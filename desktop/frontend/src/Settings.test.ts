import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import Settings from './Settings.vue'

const saved = vi.hoisted(() => vi.fn())
vi.mock('./settings', () => ({
  currentPaths: async () => ({ database: '/sample/work.db' }),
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

it('预览旧配置后另选副本，失败时保留填写的路径以便重试', async () => {
  const panel = mount(Settings, { props: { writable: false } })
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
