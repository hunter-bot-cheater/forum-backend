import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { Announcement } from '@/api/announcement'

// 公告内容由接口给，这里只关心 store 的三条规则：
// 进站弹一次、同一趟关掉后不再弹、登录成功要能强制再弹。
const state: { data: Announcement | null; fail: boolean } = { data: null, fail: false }

vi.mock('@/api/announcement', () => ({
  getAnnouncement: () => {
    if (state.fail) {
      return Promise.reject(new Error('boom'))
    }
    return Promise.resolve(state.data)
  },
}))

const { useAnnouncementStore } = await import('./announcement')

const announcement: Announcement = {
  title: '本站使用说明',
  content: '正文',
  published: true,
  updated_at: '2026-12-13T00:00:00+08:00',
  version: 1700000000000,
}

beforeEach(() => {
  setActivePinia(createPinia())
  state.data = announcement
  state.fail = false
})

describe('公告 store', () => {
  it('进站时自动弹出', async () => {
    const store = useAnnouncementStore()

    await store.maybeShow()

    expect(store.visible).toBe(true)
    expect(store.current?.title).toBe('本站使用说明')
  })

  it('同一趟关掉之后不再自动弹', async () => {
    const store = useAnnouncementStore()
    await store.maybeShow()
    store.close()

    // 换个页面不会重新走 maybeShow，这里直接模拟再调一次。
    await store.maybeShow()

    expect(store.visible).toBe(false)
  })

  it('登录成功可以强制再弹，绕过「这趟看过」', async () => {
    // 登录页上刚把公告关掉，登录进来还该再看一次——
    // 这是「重新登录进来也要弹」那条要求。
    const store = useAnnouncementStore()
    await store.maybeShow()
    store.close()

    await store.maybeShow(true)

    expect(store.visible).toBe(true)
  })

  it('没有公告时 open 返回 null，不弹空窗', async () => {
    state.data = null
    const store = useAnnouncementStore()

    const data = await store.open()

    expect(data).toBeNull()
    expect(store.visible).toBe(false)
  })

  it('拉取失败不抛错，只当这次没有公告', async () => {
    state.fail = true
    const store = useAnnouncementStore()

    await expect(store.maybeShow()).resolves.toBeUndefined()
    expect(store.visible).toBe(false)
    // loaded 保持 false：下次点图标还会再试一次。
    expect(store.loaded).toBe(false)
  })
})
