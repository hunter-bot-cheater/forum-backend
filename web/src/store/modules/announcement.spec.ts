import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { Announcement } from '@/api/announcement'

// 公告 store 的规则：
//   1. 进站弹一次；
//   2. 点过「知道了」之后一小时免打扰，「刷新」「重登」都算；
//   3. 免打扰按账号算，换个人登录照样弹；
//   4. 手动点图标不受免打扰限制。
const state: { data: Announcement | null; fail: boolean; calls: number } = {
  data: null,
  fail: false,
  calls: 0,
}

vi.mock('@/api/announcement', () => ({
  getAnnouncement: () => {
    state.calls += 1
    if (state.fail) {
      return Promise.reject(new Error('boom'))
    }
    return Promise.resolve(state.data)
  },
}))

const { useAnnouncementStore, SNOOZE_KEY, SNOOZE_MS } = await import('./announcement')

const announcement: Announcement = {
  title: '本站使用说明',
  content: '正文',
  published: true,
  updated_at: '2026-12-13T00:00:00+08:00',
  version: 1700000000000,
}

// fakeToken 造一串「结构上像 JWT」的字符串：store 只读 payload 里的 user_id，
// 不验签，所以 header 与 signature 随便填。
function fakeToken(userId: number): string {
  const payload = btoa(JSON.stringify({ user_id: userId, token_type: 'access' }))
  return 'header.' + payload + '.sig'
}

// 模拟「刷新 / 重登」：内存里的状态全丢，只留 localStorage。
function newTrip() {
  setActivePinia(createPinia())
  return useAnnouncementStore()
}

function readSnooze(): { who: string; until: number } {
  const raw = localStorage.getItem(SNOOZE_KEY)
  if (!raw) {
    throw new Error('没有免打扰记录')
  }
  return JSON.parse(raw) as { who: string; until: number }
}

beforeEach(() => {
  localStorage.clear()
  setActivePinia(createPinia())
  state.data = announcement
  state.fail = false
  state.calls = 0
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

    await store.maybeShow()

    expect(store.visible).toBe(false)
  })

  it('点「知道了」写下一小时的免打扰记录', async () => {
    const store = useAnnouncementStore()
    await store.maybeShow()

    const before = Date.now()
    store.close()

    const record = readSnooze()
    // 游客没有 token，归属人记成 anon。
    expect(record.who).toBe('anon')
    expect(record.until - before).toBeGreaterThanOrEqual(SNOOZE_MS - 1000)
    expect(record.until - before).toBeLessThanOrEqual(SNOOZE_MS + 1000)
  })

  it('刷新页面（新一趟）一小时内不再弹', async () => {
    const first = useAnnouncementStore()
    await first.maybeShow()
    first.close()

    // 刷新：pinia 重建、store 的内存状态全丢，只有 localStorage 还在。
    const second = newTrip()
    await second.maybeShow()

    expect(second.visible).toBe(false)
  })

  it('过了免打扰期会重新弹', async () => {
    const first = useAnnouncementStore()
    await first.maybeShow()
    first.close()

    // 直接把到期时间推到过去，等价于「一小时之后」。
    localStorage.setItem(SNOOZE_KEY, JSON.stringify({ who: 'anon', until: Date.now() - 1 }))

    const second = newTrip()
    await second.maybeShow()

    expect(second.visible).toBe(true)
  })

  it('同一账号换了新 access token 仍然算同一人', async () => {
    // refresh 是「用一次换一个」，换完之后 token 字符串不同、user_id 相同。
    localStorage.setItem('forum_token', fakeToken(7))
    const first = useAnnouncementStore()
    await first.maybeShow()
    first.close()
    expect(readSnooze().who).toBe('u7')

    localStorage.setItem('forum_token', fakeToken(7))

    const second = newTrip()
    await second.maybeShow()

    expect(second.visible).toBe(false)
  })

  it('换个人登录照常弹', async () => {
    // 上一个人在这台机器上点过「知道了」，不该挡住新登录的人。
    localStorage.setItem(SNOOZE_KEY, JSON.stringify({ who: 'u7', until: Date.now() + SNOOZE_MS }))
    localStorage.setItem('forum_token', fakeToken(8))

    const store = newTrip()
    await store.maybeShow()

    expect(store.visible).toBe(true)
  })

  it('登录成功会重拉数据，但不绕过免打扰', async () => {
    const store = useAnnouncementStore()
    await store.maybeShow()
    store.close()
    const callsBefore = state.calls

    // App.vue 在「游客 → 已登录」那一刻调的就是 maybeShow(true)。
    await store.maybeShow(true)

    expect(store.visible).toBe(false)
    // 已经看过一遍，不需要再拉一次：免打扰判断在请求之前。
    expect(state.calls).toBe(callsBefore)
  })

  it('手动点图标不受免打扰限制', async () => {
    const store = useAnnouncementStore()
    await store.maybeShow()
    store.close()

    const data = await store.open()

    expect(data).not.toBeNull()
    expect(store.visible).toBe(true)
  })

  it('没有公告时 open 返回 null，不弹空窗', async () => {
    state.data = null
    const store = useAnnouncementStore()

    const data = await store.open()

    expect(data).toBeNull()
    expect(store.visible).toBe(false)
  })

  it('免打扰记录损坏时当作没有记录，照常弹', async () => {
    // 手动改过 localStorage、旧版本残留、被别的脚本写坏都可能发生。
    localStorage.setItem(SNOOZE_KEY, '{not json')
    const store = useAnnouncementStore()

    await store.maybeShow()

    expect(store.visible).toBe(true)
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
