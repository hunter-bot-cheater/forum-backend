import { describe, expect, it } from 'vitest'
import { CHAT_GAP_MS, chatBlocked, chatWaitSeconds } from './chat'

// 牌桌聊天的本地限频：冷却 2 秒，按钮上写剩余秒数。
describe('chatWaitSeconds', () => {
  it('没发过的时候是 0', () => {
    expect(chatWaitSeconds(0, 1_000_000)).toBe(0)
  })

  it('刚发完是 2 秒', () => {
    const now = 5_000
    expect(chatWaitSeconds(now + CHAT_GAP_MS, now)).toBe(2)
  })

  it('剩一点也向上取整成一个整秒', () => {
    const now = 5_000
    // 只剩 1.2 秒：写 2 秒，不能写 1 秒（写 1 秒时按钮还按不动）。
    expect(chatWaitSeconds(now + 1_200, now)).toBe(2)
    expect(chatWaitSeconds(now + 1_000, now)).toBe(1)
    expect(chatWaitSeconds(now + 1, now)).toBe(1)
  })

  it('冷却过了是 0，不会出现负数', () => {
    const now = 9_000
    expect(chatWaitSeconds(now - 1, now)).toBe(0)
    expect(chatWaitSeconds(now - 30_000, now)).toBe(0)
  })
})

describe('chatBlocked', () => {
  it('冷却中拦住，到点了放行', () => {
    const now = 5_000
    expect(chatBlocked(now + CHAT_GAP_MS, now)).toBe(true)
    expect(chatBlocked(now + 1, now)).toBe(true)
    expect(chatBlocked(now, now)).toBe(false)
    expect(chatBlocked(0, now)).toBe(false)
  })
})
