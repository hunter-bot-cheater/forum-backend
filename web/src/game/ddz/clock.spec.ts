// 读秒的三个纯函数：比例、秒数、环的偏移。
// 用例盯的是边界——负的剩余、超长的剩余、正好整秒。
import { describe, expect, it } from 'vitest'
import { CLOCK_CIRCUMFERENCE, clockOffset, clockRatio, clockSecs } from './clock'

describe('clockRatio', () => {
  it('按剩余比例算', () => {
    expect(clockRatio(15_000, 30_000)).toBeCloseTo(0.5, 5)
    expect(clockRatio(30_000, 30_000)).toBe(1)
    expect(clockRatio(0, 30_000)).toBe(0)
  })

  it('超过总时长时夹到 1，负数夹到 0', () => {
    expect(clockRatio(31_000, 30_000)).toBe(1)
    expect(clockRatio(-500, 30_000)).toBe(0)
  })

  it('总时长非正时按 0 处理，不做除法', () => {
    expect(clockRatio(1_000, 0)).toBe(0)
    expect(clockRatio(1_000, -1)).toBe(0)
  })
})

describe('clockSecs', () => {
  it('向上取整，剩半秒还显示 1', () => {
    expect(clockSecs(1_500)).toBe(2)
    expect(clockSecs(400)).toBe(1)
    expect(clockSecs(0)).toBe(0)
  })

  it('负数不显示负秒', () => {
    expect(clockSecs(-900)).toBe(0)
  })
})

describe('clockOffset', () => {
  it('满时间时偏移是一整圈，走完是 0', () => {
    expect(clockOffset(30_000, 30_000)).toBeCloseTo(0, 5)
    expect(clockOffset(0, 30_000)).toBeCloseTo(CLOCK_CIRCUMFERENCE, 5)
  })

  it('一半时间时描了一半的弧', () => {
    expect(clockOffset(15_000, 30_000)).toBeCloseTo(CLOCK_CIRCUMFERENCE / 2, 5)
  })
})
