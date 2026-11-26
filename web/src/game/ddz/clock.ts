// 读秒的纯计算：环走多少、显示几秒。
//
// 抽成模块而不是写在组件里，是为了能单测：比例缩放与向上取整
// 这两处一旦写错，表现是「环走反了」或者「还剩半秒就显示 0」，
// 盯着屏幕很难看出来，交给用例更省事。

// CIRCUMFERENCE 是半径 46 的圆周长（与组件里的 viewBox 100×100 对应）。
export const CLOCK_CIRCUMFERENCE = 2 * Math.PI * 46

// clockRatio 把剩余时间换成 0~1 的比例。
//
// 夹在两端：快照到得晚一点时 remainMs 可能比总时长还大，
// 不夹的话环会「倒着长」；负数则会让环走过头。
export function clockRatio(remainMs: number, totalMs: number): number {
  if (totalMs <= 0) {
    return 0
  }
  const value = remainMs / totalMs
  if (value < 0) {
    return 0
  }
  if (value > 1) {
    return 1
  }
  return value
}

// clockSecs 是环里那个数字：向上取整。
// 还剩 0.4 秒时写 0 会让人以为停表了，写 1 才对得上「还有一下」。
export function clockSecs(remainMs: number): number {
  return Math.max(0, Math.ceil(remainMs / 1000))
}

// clockOffset 是 SVG 的 stroke-dashoffset：剩余越少，描出来的弧越长。
export function clockOffset(remainMs: number, totalMs: number): number {
  return CLOCK_CIRCUMFERENCE * (1 - clockRatio(remainMs, totalMs))
}
