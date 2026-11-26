import { describe, expect, it } from 'vitest'
import { seatTilesOf, readyTallyOf } from '@/game/ddz/seats'
import type { DdzMyTable, DdzMyTablePlayer } from '@/api/ddz'

// 大厅座位卡文字的用例。
//
// 断言的是「给定一份 my-table 快照，四段文字应该各是什么」。这几段文字全靠
// 快照推，判错的表现都很轻：空位写成「玩家」、机器人写成昵称、开局后还挂着
// 「未准备」。没有断言就只能靠人眼盯截图。

// player 造一条 my-table 里的玩家记录，零值等于服务端给空位的那条。
function player(patch: Partial<DdzMyTablePlayer>): DdzMyTablePlayer {
  return {
    seat: 0,
    user_id: 0,
    nickname: '',
    bot: false,
    ready: false,
    online: false,
    landlord: false,
    count: 0,
    bid: -1,
    ...patch,
  }
}

// table 造一份 my-table 快照，默认 3 人房等准备。
function table(patch: Partial<DdzMyTable>): DdzMyTable {
  return {
    table_id: 1,
    code: '123456',
    you: 0,
    phase: 'waiting',
    capacity: 3,
    seats: 0,
    round: 0,
    host: true,
    players: [],
    ...patch,
  }
}

describe('seatTilesOf', () => {
  it('没有牌桌时返回空数组', () => {
    expect(seatTilesOf(null)).toEqual([])
  })

  it('自己那一格写「你」，真人写「玩家」', () => {
    const tiles = seatTilesOf(
      table({
        you: 1,
        players: [
          player({ seat: 0, user_id: 7, nickname: '小明' }),
          player({ seat: 1, user_id: 8, nickname: '小红' }),
        ],
      }),
    )

    expect(tiles.map((tile) => tile.tag)).toEqual(['玩家', '你'])
    expect(tiles[1].me).toBe(true)
    expect(tiles[0].me).toBe(false)
  })

  it('机器人靠 bot 标记认出来，昵称空了也有兜底', () => {
    const tiles = seatTilesOf(
      table({
        seats: 3,
        players: [
          player({ seat: 0, user_id: 7, nickname: '小明' }),
          player({ seat: 1, user_id: 8, nickname: '小红' }),
          player({ seat: 2, bot: true, nickname: '' }),
        ],
      }),
    )

    expect(tiles[2].tag).toBe('机器人')
    expect(tiles[2].name).toBe('机器人')
    expect(tiles[2].initial).toBe('机')
    expect(tiles[2].taken).toBe(true)
  })

  it('空位只留标签：名字与状态都不写', () => {
    const tiles = seatTilesOf(
      table({
        players: [
          player({ seat: 0, user_id: 7, nickname: '小明' }),
          player({ seat: 1 }),
        ],
      }),
    )

    expect(tiles[1].tag).toBe('空位')
    expect(tiles[1].taken).toBe(false)
    // 名字留空是这张卡不画第二行「空位」的依据。
    expect(tiles[1].name).toBe('')
    expect(tiles[1].state).toBe('')
  })

  it('准备阶段看准备，开局之后看身份', () => {
    const waiting = seatTilesOf(
      table({
        players: [
          player({ seat: 0, user_id: 7, nickname: '小明', ready: true }),
          player({ seat: 1, user_id: 8, nickname: '小红' }),
        ],
      }),
    )
    expect(waiting.map((tile) => tile.state)).toEqual(['已准备', '未准备'])

    const playing = seatTilesOf(
      table({
        phase: 'playing',
        players: [
          player({ seat: 0, user_id: 7, nickname: '小明', landlord: true }),
          player({ seat: 1, user_id: 8, nickname: '小红' }),
        ],
      }),
    )
    expect(playing.map((tile) => tile.state)).toEqual(['地主', '打牌中'])
    // ready 只给坐上人且真的准备了的格子：空位即使被标了 ready 也不亮边框。
    expect(waiting[0].ready).toBe(true)
    const emptyReady = seatTilesOf(
      table({ players: [player({ seat: 0 })] }),
    )
    expect(emptyReady[0].ready).toBe(false)
  })
})

// readyTallyOf 决定牌桌上那行「等待准备 x/y」。
// 刚进桌时一个都没准备：写成 1/3 会被读成「已经有一个人准备好了」，
// 所以分子必须是「准备了的真人」，而不是「坐了几个人」。
describe('readyTallyOf', () => {
  it('刚进桌一个人都没准备时是 0/3', () => {
    const tally = readyTallyOf(
      [
        { user_id: 7, bot: false, ready: false },
        { user_id: 0, bot: false, ready: false },
        { user_id: 0, bot: false, ready: false },
      ],
      3,
    )
    expect(tally).toEqual({ ready: 0, capacity: 3 })
  })

  it('2 人房的分母是 2，不是开局补到的 3', () => {
    const tally = readyTallyOf(
      [
        { user_id: 7, bot: false, ready: true },
        { user_id: 0, bot: false, ready: false },
      ],
      2,
    )
    expect(tally).toEqual({ ready: 1, capacity: 2 })
  })

  it('机器人不会准备，也不算进分子', () => {
    const tally = readyTallyOf(
      [
        { user_id: 7, bot: false, ready: true },
        { user_id: 8, bot: false, ready: false },
        { user_id: 0, bot: true, ready: true },
      ],
      4,
    )
    expect(tally).toEqual({ ready: 1, capacity: 4 })
  })

  it('容量缺失时按 3 人兜底', () => {
    expect(readyTallyOf([], 0)).toEqual({ ready: 0, capacity: 3 })
  })
})
