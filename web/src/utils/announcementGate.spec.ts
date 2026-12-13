import { describe, expect, it } from 'vitest'
import { shouldAutoShowAnnouncement } from './announcementGate'

const TOKEN = 'access-token'

describe('进站自动弹公告的门', () => {
  it('已登录、在正常页面 → 弹', () => {
    expect(shouldAutoShowAnnouncement({ token: TOKEN, routeName: 'ArticleList' })).toBe(true)
  })

  it('没登录 → 不弹，哪怕落在首页', () => {
    expect(shouldAutoShowAnnouncement({ token: '', routeName: 'ArticleList' })).toBe(false)
    expect(shouldAutoShowAnnouncement({ token: null, routeName: 'ArticleList' })).toBe(false)
  })

  it('登录页与注册页 → 已登录也不弹', () => {
    expect(shouldAutoShowAnnouncement({ token: TOKEN, routeName: 'Login' })).toBe(false)
    expect(shouldAutoShowAnnouncement({ token: TOKEN, routeName: 'Register' })).toBe(false)
  })

  it('路由名还没解析出来 → 先不弹，等它落定', () => {
    expect(shouldAutoShowAnnouncement({ token: TOKEN, routeName: undefined })).toBe(false)
    expect(shouldAutoShowAnnouncement({ token: TOKEN, routeName: '' })).toBe(false)
  })
})
