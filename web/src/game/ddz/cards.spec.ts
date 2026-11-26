import { describe, expect, it } from 'vitest'
import {
  backStack,
  bidChoices,
  handLayout,
  isJoker,
  isRed,
  matchIndices,
  passedSeats,
  rankLabel,
  seatOrder,
  seatSlots,
  selectedCards,
  sortHand,
  suitMark,
} from '@/game/ddz/cards'
import type { DdzCard, DdzTrick } from '@/game/ddz/types'

// 牌面与选牌的用例。
//
// 这些都是纯函数，断言的是「给定一份手牌与快照，结果应该是哪几张牌」，
// 不经过组件也不经过 DOM——牌桌上最烦人的 bug 往往就是这里算错：
// 提示选中了另一张、出牌少了一张、说过不要的人还挂着上一手牌。

// card 按后端的规则造一张牌：value 由 rank 推出来，不手写。
// 大小王的值就是 14/15（后端 valueOf 对 rank > 13 直接返回 rank），
// 写成 rank - 2 的话大王会与 2 撞值，排序用例就测不出东西了。
function card(rank: number, suit = 0): DdzCard {
  if (rank === 1) {
    return { rank, value: 12, suit }
  }
  if (rank === 2) {
    return { rank, value: 13, suit }
  }
  if (rank > 13) {
    return { rank, value: rank, suit }
  }
  return { rank, value: rank - 2, suit }
}

// trickOf 造一份最小的出牌快照，只填用得到的字段。
function trickOf(lastSeat: number, passes: number): DdzTrick {
  return {
    current: 0,
    free: false,
    lastSeat,
    passes,
    counts: [],
    plays: [],
    bombs: 0,
    over: false,
    winner: -1,
  }
}

describe('牌面', () => {
  it('点数文字：A、J、Q、K、大小王各走自己的分支', () => {
    expect(rankLabel(1)).toBe('A')
    expect(rankLabel(10)).toBe('10')
    expect(rankLabel(11)).toBe('J')
    expect(rankLabel(12)).toBe('Q')
    expect(rankLabel(13)).toBe('K')
    expect(rankLabel(14)).toBe('小')
    expect(rankLabel(15)).toBe('大')
  })

  it('花色符号与大小王：王没有花色', () => {
    expect(suitMark(0)).toBe('♠')
    expect(suitMark(1)).toBe('♥')
    expect(suitMark(2)).toBe('♣')
    expect(suitMark(3)).toBe('♦')
    expect(suitMark(4)).toBe('')
    expect(isJoker(card(15, 4))).toBe(true)
    expect(isJoker(card(5, 1))).toBe(false)
  })

  it('红黑：红桃方块与大王是红的，黑桃梅花与小王是黑的', () => {
    expect(isRed(card(5, 1))).toBe(true)
    expect(isRed(card(5, 3))).toBe(true)
    expect(isRed(card(5, 0))).toBe(false)
    expect(isRed(card(5, 2))).toBe(false)
    expect(isRed(card(15, 4))).toBe(true)
    expect(isRed(card(14, 4))).toBe(false)
  })
})

describe('sortHand', () => {
  it('按点数从大到小，王最大、3 最小', () => {
    const hand = [card(3), card(15, 4), card(1), card(2), card(7)]
    const sorted = sortHand(hand)
    expect(sorted.map((item) => item.rank)).toEqual([15, 2, 1, 7, 3])
  })

  it('同点数按花色稳定，两副牌也不会每次换位置', () => {
    const hand = [card(8, 3), card(8, 0), card(9, 1), card(8, 1)]
    const sorted = sortHand(hand)
    expect(sorted.map((item) => item.suit)).toEqual([1, 0, 1, 3])
  })

  it('不改入参', () => {
    const hand = [card(3), card(5)]
    sortHand(hand)
    expect(hand.map((item) => item.rank)).toEqual([3, 5])
  })
})

describe('matchIndices', () => {
  it('同花色同点数的两张牌分别对上，不会都指到第一张', () => {
    // 两副牌里 8♠ 有两张，提示给了一对 8♠ 时必须选中两个不同的下标。
    const hand = [card(8, 0), card(8, 0), card(9, 1)]
    const indices = matchIndices(hand, [card(8, 0), card(8, 0)])
    expect(indices).toEqual([0, 1])
  })

  it('顺序与手牌无关：给的是牌，回来的是下标', () => {
    const hand = [card(10, 2), card(3, 0), card(10, 3)]
    const indices = matchIndices(hand, [card(10, 3), card(3, 0)])
    expect(indices).toEqual([2, 1])
  })

  it('手里没有这张牌就整体作废', () => {
    const hand = [card(8, 0), card(9, 1)]
    expect(matchIndices(hand, [card(8, 0), card(13, 2)])).toEqual([])
  })

  it('要两张但手里只有一张也作废', () => {
    const hand = [card(8, 0)]
    expect(matchIndices(hand, [card(8, 0), card(8, 0)])).toEqual([])
  })
})

describe('selectedCards', () => {
  it('按手牌顺序取牌，与点击先后无关', () => {
    const hand = [card(3), card(4), card(5)]
    expect(selectedCards(hand, [2, 0]).map((item) => item.rank)).toEqual([3, 5])
  })

  it('没有选中就是空数组', () => {
    expect(selectedCards([card(3)], [])).toEqual([])
  })
})

describe('passedSeats', () => {
  it('从出牌人往后数，绕回座位 0', () => {
    expect(passedSeats(trickOf(1, 2), 3)).toEqual([2, 0])
  })

  it('没人过牌时为空', () => {
    expect(passedSeats(trickOf(1, 0), 3)).toEqual([])
  })

  it('空场（lastSeat 为 -1）不算任何人过牌', () => {
    expect(passedSeats(trickOf(-1, 2), 3)).toEqual([])
  })

  it('没有出牌阶段的数据时为空', () => {
    expect(passedSeats(undefined, 3)).toEqual([])
  })

  it('四人的时候过三家正好转回出牌人自己之前', () => {
    expect(passedSeats(trickOf(2, 3), 4)).toEqual([3, 0, 1])
  })
})

describe('bidChoices', () => {
  it('没人叫过时四个选项都在', () => {
    expect(bidChoices(0)).toEqual([0, 1, 2, 3])
  })

  it('已经叫到 2 分时只剩不叫与 3 分', () => {
    expect(bidChoices(2)).toEqual([0, 3])
  })

  it('叫到 3 分只能不叫（实际上这时叫分已经结束了）', () => {
    expect(bidChoices(3)).toEqual([0])
  })
})

describe('seatOrder', () => {
  it('从自己开始按座位号递增，自己的下家在第二位', () => {
    expect(seatOrder(1, 3)).toEqual([1, 2, 0])
  })
})

describe('seatSlots', () => {
  it('三人局：下家在右、上家在左，中间不画对家', () => {
    expect(seatSlots(0, 3)).toEqual({ left: 2, top: -1, right: 1 })
    expect(seatSlots(1, 3)).toEqual({ left: 0, top: -1, right: 2 })
  })

  it('四人局多一个对家在最上面', () => {
    expect(seatSlots(0, 4)).toEqual({ left: 3, top: 2, right: 1 })
  })

  it('两人房只剩一个对手：左边不画，否则同一个座位会被画两遍', () => {
    // (0-1+2)%2 与 (0+1)%2 都是 1——两人房里左右两侧会落到同一个位子上。
    expect(seatSlots(0, 2)).toEqual({ left: -1, top: -1, right: 1 })
    expect(seatSlots(1, 2)).toEqual({ left: -1, top: -1, right: 0 })
  })

  it('观战者按座位号铺开，两个人各占一边', () => {
    expect(seatSlots(-1, 2)).toEqual({ left: 1, top: -1, right: 0 })
    expect(seatSlots(-1, 3)).toEqual({ left: 1, top: -1, right: 0 })
  })
})

describe('handLayout', () => {
  // 总宽 = 第一张的全宽 + 后面每张露出的部分。
  function totalWidth(total: number, available: number): number {
    const result = handLayout(total, available)
    return result.width + (total - 1) * (result.width + result.margin)
  }

  it('一张牌就是标准宽度，不叠', () => {
    expect(handLayout(1, 300)).toEqual({ width: 88, margin: 0 })
  })

  it('没有手牌时给一个默认宽度，模板不会算出 NaN', () => {
    expect(handLayout(0, 300)).toEqual({ width: 88, margin: 0 })
  })

  it('满手 20 张塞进窄屏：总宽不超过容器', () => {
    expect(totalWidth(20, 320)).toBeLessThanOrEqual(321)
    expect(handLayout(20, 320).width).toBeGreaterThanOrEqual(24)
  })

  it('17 张在手机竖屏下仍然认得出点数（宽度不低于 34）', () => {
    // 手牌区在手机上大约 360 宽，17 张是农民的开局手牌。
    expect(handLayout(17, 360).width).toBeGreaterThanOrEqual(34)
    expect(totalWidth(17, 360)).toBeLessThanOrEqual(361)
  })

  it('牌少的时候不会被拉宽到超过 88', () => {
    expect(handLayout(3, 900).width).toBe(88)
  })

  it('矮屏传了上限时，宽度与叠放间距一起收', () => {
    // 横屏手机：手牌区约 620 宽、6 张牌、上限 64。
    // 间距必须是按 64 算的 38.4，不是按 88 算出来的 28.8——
    // 后者会让每张只露出二十几像素，整排缩成一小撮。
    const result = handLayout(6, 620, 64)
    expect(result.width).toBe(64)
    const step = result.width + result.margin
    expect(step).toBeCloseTo(38.4, 1)
    expect(result.width + 5 * step).toBeGreaterThan(250)
  })

  it('矮屏上限下塞满 20 张，总宽仍然不出容器', () => {
    const result = handLayout(20, 500, 64)
    const total = result.width + 19 * (result.width + result.margin)
    expect(result.width).toBeLessThanOrEqual(64)
    expect(total).toBeLessThanOrEqual(501)
  })

  it('没有手牌时按传进来的上限给默认宽度', () => {
    expect(handLayout(0, 300, 64)).toEqual({ width: 64, margin: 0 })
  })

  it('容器宽度未知时按 320 兜底，不会除以 0', () => {
    const result = handLayout(10, 0)
    expect(Number.isFinite(result.width)).toBe(true)
    expect(result.width).toBeGreaterThan(0)
  })
})

// 对手那一叠牌背。要求是「牌多大概看得出，牌少能数清」：
// 张数越多叠得越紧，但永远留着一条边；总宽有硬上限，不能把座位撑成一条。
describe('backStack', () => {
  it('没有牌时不占宽度', () => {
    expect(backStack(0)).toEqual({ step: 20, width: 0 })
  })

  it('一张牌就是一张的宽度', () => {
    expect(backStack(1)).toEqual({ step: 20, width: 20 })
  })

  it('四张以内完全不叠，能一张一张数', () => {
    for (const count of [2, 3, 4]) {
      const stack = backStack(count)
      expect(stack.step).toBe(20)
      expect(stack.width).toBe(count * 20)
    }
  })

  it('张数越多，露出的部分越少（单调不增）', () => {
    let previous = 20
    for (let count = 4; count <= 20; count += 1) {
      const stack = backStack(count)
      expect(stack.step).toBeLessThanOrEqual(previous)
      previous = stack.step
    }
  })

  it('二十张也还留得出边，并且总宽不超过上限', () => {
    for (const count of [10, 13, 17, 20]) {
      const stack = backStack(count)
      // 每条边至少 2px：再窄就糊成一整块，数不出「大概多少」。
      expect(stack.step).toBeGreaterThanOrEqual(2)
      expect(stack.width).toBeLessThanOrEqual(96)
    }
  })

  it('宽度是按每张的间距真算出来的，不是估的', () => {
    const stack = backStack(9)
    expect(stack.width).toBeCloseTo(20 + 8 * stack.step, 1)
  })
})
