// 牌桌聊天的本地限频。
//
// 服务端对聊天有频率限制，本地先卡住一秒数，比发出去被悄悄丢掉、对面什么都
// 没看到要清楚。抽成纯函数是因为「锁到什么时候、还剩几秒」这两件事在组件里
// 只能靠眼睛看，而秒数的进位方式恰恰是改一个字就错、肉眼又看不出来的地方。

// CHAT_GAP_MS 是两次发言之间的最小间隔，2 秒。
export const CHAT_GAP_MS = 2000

// chatWaitSeconds 返回还要等几秒才能再发；从没发过或冷却已过时是 0。
//
// 向上取整：只剩 1.2 秒时写「2 秒」比写「1 秒」更贴近体感——显示 1 秒却按不动，
// 看起来像按钮坏了。
export function chatWaitSeconds(lockedUntil: number, now: number): number {
  const leftMs = lockedUntil - now
  if (leftMs <= 0) {
    return 0
  }
  return Math.ceil(leftMs / 1000)
}

// chatBlocked 判断此刻能不能发。
//
// 单独写出来是给「回车提交」兜底：按钮已经灰了，但表单还能提交，
// 两个入口必须走同一个判据，否则回车能连发、点按钮不能。
export function chatBlocked(lockedUntil: number, now: number): boolean {
  return now < lockedUntil
}
