import type { DdzMyTable } from '@/api/ddz'
import { initials } from '@/utils/format'

// 大厅座位卡的纯函数。
//
// 一张卡要显示四段文字：角落标签（你 / 机器人 / 玩家 / 空位）、头像、昵称、
// 状态（已准备 / 未准备 / 地主 / 打牌中）。这些全是从 my-table 的快照推出来的，
// 放在组件里就只能靠人眼验——尤其是空位那条：服务端对空位也会发一条
// PlayerView（user_id 为 0），判空判错就会把空位写成「玩家」。

// DdzSeatTile 是座位图上的一格。
export type DdzSeatTile = {
  seat: number
  taken: boolean
  me: boolean
  tag: string
  name: string
  initial: string
  ready: boolean
  state: string
}

// seatTilesOf 把 my-table 的 players 摊成座位卡数据；没有桌时返回空数组。
//
// 空位卡只留 tag：「空位」两个字在标签上已经写了一次，名字再写一次是同句话
// 说两遍。所以 name 与 state 都留空，模板那边也不画这两行。
export function seatTilesOf(table: DdzMyTable | null): DdzSeatTile[] {
  const tiles: DdzSeatTile[] = []
  if (!table) {
    return tiles
  }

  for (const player of table.players) {
    // 真人带 user_id，机器人只有 bot 标记，两者都算坐上了人。
    let taken = false
    if (player.user_id > 0 || player.bot) {
      taken = true
    }
    const me = table.you === player.seat

    // 标签：自己的位子优先，其次是机器人，最后才是普通玩家与空位。
    let tag = '空位'
    if (me) {
      tag = '你'
    } else if (player.bot) {
      tag = '机器人'
    } else if (taken) {
      tag = '玩家'
    }

    // 状态：准备阶段看准备，开局之后看身份（地主还是普通农民）。
    let state = ''
    if (taken) {
      if (player.ready) {
        state = '已准备'
      } else {
        state = '未准备'
      }
      if (table.phase !== 'waiting') {
        if (player.landlord) {
          state = '地主'
        } else {
          state = '打牌中'
        }
      }
    }

    // 名字按人算：机器人显示「机器人N」，真人取昵称，空位不写。
    let name = ''
    let initial = '?'
    if (player.bot) {
      name = player.nickname || '机器人'
      initial = '机'
    } else if (taken) {
      name = player.nickname || '玩家'
      initial = initials(name)
    }

    tiles.push({
      seat: player.seat,
      taken,
      me,
      tag,
      name,
      initial,
      ready: taken && player.ready,
      state,
    })
  }
  return tiles
}
