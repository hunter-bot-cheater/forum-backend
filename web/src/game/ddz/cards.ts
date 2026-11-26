import type { DdzCard, DdzTrick } from './types'

// 牌面与选牌的纯函数。
//
// 这一层不碰 Vue 也不碰 DOM：牌怎么排、点提示之后该选中哪几张、
// 谁刚说了「不要」，都是从快照推出来的，放在组件里就只能靠人眼验。

// 花色编号与后端 engine.Suit 一致。SuitJoker 表示大小王没有花色。
export const SUIT_SPADE = 0
export const SUIT_HEART = 1
export const SUIT_CLUB = 2
export const SUIT_DIAMOND = 3
export const SUIT_JOKER = 4

export const RANK_JOKER_SMALL = 14
export const RANK_JOKER_BIG = 15

// rankLabel 返回牌面文字。前后端各有一份（后端是 RankName），
// 前端这份只做显示，比大小一律用 card.value。
export function rankLabel(rank: number): string {
  switch (rank) {
    case 1:
      return 'A'
    case 11:
      return 'J'
    case 12:
      return 'Q'
    case 13:
      return 'K'
    case RANK_JOKER_SMALL:
      return '小'
    case RANK_JOKER_BIG:
      return '大'
  }
  if (rank >= 2 && rank <= 10) {
    return String(rank)
  }
  return '?'
}

// suitMark 返回花色符号。大小王没有花色，返回空串。
export function suitMark(suit: number): string {
  switch (suit) {
    case SUIT_SPADE:
      return '♠'
    case SUIT_HEART:
      return '♥'
    case SUIT_CLUB:
      return '♣'
    case SUIT_DIAMOND:
      return '♦'
  }
  return ''
}

// isJoker 判断是不是大小王。牌面渲染对它们走另一套画法。
export function isJoker(card: DdzCard): boolean {
  return card.suit === SUIT_JOKER
}

// isRed 决定这张牌的字色。红桃、方块是红的；大王是红的，小王是黑的。
export function isRed(card: DdzCard): boolean {
  if (isJoker(card)) {
    return card.rank === RANK_JOKER_BIG
  }
  return card.suit === SUIT_HEART || card.suit === SUIT_DIAMOND
}

// sortHand 按点数从大到小排一份新手牌。
//
// 同点数按花色排：两副牌里 8♠ 有两张，只有按花色排过，两次渲染的顺序才一致，
// 否则每次快照进来牌都会自己换位置。返回新数组，不改入参。
export function sortHand(cards: DdzCard[]): DdzCard[] {
  const sorted = cards.slice()
  sorted.sort((a, b) => {
    if (a.value !== b.value) {
      return b.value - a.value
    }
    return a.suit - b.suit
  })
  return sorted
}

// matchIndices 在 hand 里找出 cards 对应的下标。
//
// 选牌用的是下标而不是牌本身：两副牌里同花色同点数的牌有两张，
// 用「点数+花色」当 key 会选中两张，出牌时又只该出一张。
// 这里按顺序贪心取第一张没用过的，正好对应「手上就那么几张」。
//
// 有一张找不到就返回空数组：调用方（提示、出牌）宁可什么都不做，
// 也不要拿着一份对不上的选中集合去发请求。
export function matchIndices(hand: DdzCard[], cards: DdzCard[]): number[] {
  const used: boolean[] = []
  for (let i = 0; i < hand.length; i += 1) {
    used.push(false)
  }
  const picked: number[] = []
  for (const card of cards) {
    let found = -1
    for (let i = 0; i < hand.length; i += 1) {
      if (used[i]) {
        continue
      }
      if (hand[i].rank === card.rank && hand[i].suit === card.suit) {
        found = i
        break
      }
    }
    if (found < 0) {
      return []
    }
    used[found] = true
    picked.push(found)
  }
  return picked
}

// selectedCards 按手牌顺序取出选中的牌，用于上行出牌。
//
// 按手牌顺序而不是点击顺序：服务端只按点数+花色认牌，顺序无所谓，
// 但稳定顺序让日志与回放里的牌看起来一致。
export function selectedCards(hand: DdzCard[], selected: number[]): DdzCard[] {
  const picked: DdzCard[] = []
  for (let i = 0; i < hand.length; i += 1) {
    if (selected.includes(i)) {
      picked.push(hand[i])
    }
  }
  return picked
}

// passedSeats 推出「这手牌之后谁说了不要」。
//
// 服务端不单独下发过牌标记：PlayerView.Played 过牌时保持原样。
// 但轮转是严格按座位顺序走的，所以 lastSeat 之后连续 passes 家就是过牌的人。
export function passedSeats(trick: DdzTrick | undefined, seats: number): number[] {
  if (!trick || trick.passes <= 0 || trick.lastSeat < 0 || seats <= 0) {
    return []
  }
  const result: number[] = []
  for (let step = 1; step <= trick.passes; step += 1) {
    result.push((trick.lastSeat + step) % seats)
  }
  return result
}

// bidChoices 返回现在能叫的分值。
//
// 0 是「不叫」，永远可选；其余必须严格高于当前最高分——
// 规则里没有平叫，服务端也会拒。最高已经 3 分时只剩「不叫」，
// 实际上那种牌桌已经结束叫分了，这里返回一份也能兜住。
export function bidChoices(highest: number): number[] {
  const choices = [0]
  for (let score = highest + 1; score <= 3; score += 1) {
    choices.push(score)
  }
  return choices
}

// seatOrder 按「我 → 下家 → 上家」给出座位顺序。
//
// 出牌顺序是座位号递增，屏幕上顺时针：下家在右手边、上家在左手边。
// 2 人补位局实际是 3 人，座位数由调用方按 view.seats 给。
export function seatOrder(you: number, seats: number): number[] {
  const order: number[] = []
  for (let step = 0; step < seats; step += 1) {
    order.push((you + step) % seats)
  }
  return order
}

// seatSlots 给出屏幕三个方向上各画哪个座位，-1 表示这个方向不画。
//
// 座位号递增是顺时针：下家在右、上家在左，四人的对家在上。
// 两人房只有一位对手，左边必须空着——按 (you-1+2)%2 算出来的还是同一个人，
// 同一个座位会被画两遍（等人时看到的是两张「空位」，实际只有一个位子）。
export function seatSlots(you: number, seats: number): { left: number; top: number; right: number } {
  const count = seats > 0 ? seats : 3
  // 观战者没有「我」，按座位号铺开：0 号在右、1 号在左，够看清两边是谁。
  if (you < 0) {
    return { left: count > 1 ? 1 : -1, top: -1, right: 0 }
  }
  const right = (you + 1) % count
  const left = count <= 2 ? -1 : (you - 1 + count) % count
  const top = count >= 4 ? (you + 2) % count : -1
  return { left, top, right }
}

// handLayout 算手牌该多宽、每张往左压多少。
//
// 20 张牌在手机上必须叠得很紧：固定宽度要么溢出屏幕，要么整排被压成一条缝。
// 先按「每张露出 52%」算理想宽度，再用实际可用宽度反推每张能露出多少，
// 实在挤不下继续压到 9px——宁可只露一条边，也不能让牌跑出容器。
//
// 52% 是电脑上量出来的：露得再少（60%）时同样的宽度下牌会显得又小又挤，
// 点数在角上、露一半就够认，剩下的宽度让给牌面本身。
//
// 上限 88 是默认值；牌桌页会按设备给 118（电脑）或 64（横屏手机）。
//
// maxWidth 这个上限必须从这里进，不能在外面把宽度改小：叠放间距是按上限
// 算出来的，宽度改小、间距不动的话每张只露出二十几像素，整排会缩成一小撮。
//
// 返回的 margin 是负数（往左压）。n 张总宽 = width + (n-1) * (width + margin)。
export function handLayout(
  total: number,
  available: number,
  maxWidth: number = 88,
): { width: number; margin: number } {
  const cap = maxWidth > 0 ? maxWidth : 88
  if (total <= 0) {
    return { width: cap, margin: 0 }
  }
  const room = available > 0 ? available : 320
  // 每张露出的比例：理想宽度与最终步长都用它，两边必须一致。
  const reveal = 0.52
  const ideal = room / (1 + (total - 1) * reveal)
  const width = Math.round(Math.max(26, Math.min(cap, ideal)))
  if (total === 1) {
    return { width, margin: 0 }
  }
  const fitStep = (room - width) / (total - 1)
  const step = Math.max(9, Math.min(width * reveal, fitStep))
  // 保留一位小数：整数化之后 20 张牌会累计出十几像素的偏差。
  return { width, margin: -Math.round((width - step) * 10) / 10 }
}
