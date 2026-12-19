import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import App from './App.vue'

vi.mock('./settings', () => ({
  resume: async () => ({ writable: true, name: '工作库.db', total: 0, page: 1, page_size: 20, items: [] }),
}))

vi.mock('./library', () => ({
  openLibrary: async () => ({ writable: false, name: '旧版.db', total: 0, page: 1, page_size: 20, items: [] }),
}))

it('初始化打开上次的工作库，仍可切换到只读浏览', async () => {
  const app = mount(App, { global: { stubs: { LibraryBrowser: true, MangaList: true } } })
  await flushPromises()
  expect(app.get('header').text()).toContain('工作库.db')
  expect(app.get('header').text()).toContain('可写')
  await app.findAll('button').find(b => b.text().includes('只读打开'))!.trigger('click')
  await flushPromises()
  expect(app.get('header').text()).toContain('旧版.db')
  expect(app.get('header').text()).toContain('只读模式')
  expect(app.get('header').text()).not.toMatch(/离线扫描|深度校验|扫描目标书库/)
})
