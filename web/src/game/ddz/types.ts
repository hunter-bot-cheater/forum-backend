// 斗地主下行协议的类型镜像。
//
// 字段与后端 internal/ddz/view.go / engine 各 View 逐字对齐（snake_case），
// 这里不补默认值也不做校验：服务端是唯一权威，缺字段就是协议不一致，
// 应该在开发期立刻报出来，而不是被一层宽松解析吞掉。

// DdzPhase 与后端 Phase 一致。waiting 是等人与准备，bidding 是叫地主，
// playing 是出牌，settled 是这一局打完等重开。
export type DdzPhase = 'waiting' | 'bidding' | 'playing' | 'settled'

// DdzCard 一张牌。
//
// rank 是牌面：1=A、2~10 按面值、11=J、12=Q、13=K、14=小王、15=大王。
// value 是比大小用的值，前端排序用它，不是 rank 的自然序（A 只比 K 大）。
// suit 0~3 是黑桃/红桃/梅花/方块，4 表示大小王没有花色。
export interface DdzCard {
  rank: number
  value: number
  suit: number
}

// DdzKind 是牌型的英文码，与后端 Kind.Code() 一致。
// 无效牌型也照常输出 'invalid'，前端不用判断字段缺不缺。
export type DdzKind =
  | 'invalid'
  | 'single'
  | 'pair'
  | 'triple'
  | 'triple_single'
  | 'triple_pair'
  | 'straight'
  | 'consecutive_pairs'
  | 'plane'
  | 'plane_single'
  | 'plane_pair'
  | 'four_two'
  | 'four_two_pair'
  | 'bomb'
  | 'rocket'

// DdzPattern 是场上待压的那手牌。
export interface DdzPattern {
  kind: DdzKind
  // main 是主牌长度：顺子按张数、连对按对数、飞机按三张的组数。
  main: number
  // high 是比大小用的那一项：单张/对子/三张是点数，顺子与连对是末值。
  high: number
  cards: DdzCard[]
}

// DdzPlayer 是一位玩家在别人眼里的样子。
//
// bid 是本局叫分：-1 还没轮到，0 不叫，1~3 是叫的分值。
// played 是他最近出的那手牌，过牌时保持原样（所以画「不要」要看 trick.passes 推）。
export interface DdzPlayer {
  seat: number
  user_id: number
  nickname: string
  bot: boolean
  ready: boolean
  online: boolean
  landlord: boolean
  count: number
  bid: number
  played?: DdzCard[]
}

// DdzBidding 是叫地主阶段的公开状态。
export interface DdzBidding {
  current: number
  // bids 按座位排，-1 表示还没轮到。
  bids: number[]
  highest: number
  // best 是当前最高分的人，-1 表示还没人叫。
  best: number
  over: boolean
}

// DdzTrick 是出牌阶段的公开状态。
export interface DdzTrick {
  current: number
  // free 表示场上没有待压的牌，当前这家随便出。
  free: boolean
  // lastSeat 是场上这手牌的出牌人，-1 表示空场。
  lastSeat: number
  last?: DdzPattern
  // passes 是这手牌之后连续过牌的人数。
  passes: number
  counts: number[]
  plays: number[]
  bombs: number
  over: boolean
  winner: number
}

// DdzSettlement 是一局的算分结果。
export interface DdzSettlement {
  landlord: number
  winner: number
  landlord_win: boolean
  base: number
  bombs: number
  spring: boolean
  anti_spring: boolean
  multiplier: number
  // unit 是每个农民的一份得失，地主的份数是它乘以农民人数。
  unit: number
  // changes 按座位排，正为赢、负为输。
  changes: number[]
}

// DdzView 是一份按座位裁剪过的牌桌快照。
//
// you 是取这份快照的人坐在几号位，观战为 -1；hand 只有本人有，
// bottom（底牌）在叫地主结束前不下发。
export interface DdzView {
  table_id: number
  phase: DdzPhase
  capacity: number
  // seats 是本局实际人数（含机器人补位），准备阶段为 0。
  seats: number
  you: number
  // host 表示看这份快照的人是不是房主：只有房主能改人数。
  host: boolean
  round: number
  players: DdzPlayer[]
  hand?: DdzCard[]
  bottom?: DdzCard[]
  bidding?: DdzBidding
  trick?: DdzTrick
  settlement?: DdzSettlement
  // turnEndsIn 是当前这一手还剩多少毫秒超时，机器人回合为 0。
  turn_ends_in: number
}

// DdzChat 是一条聊天下行。
export interface DdzChat {
  seat: number
  user_id: number
  nickname: string
  text: string
}

// DdzDownMessage 是下行信封的联合类型，按 type 收窄。
// 服务端在写满或限流时可能丢帧，但不会改变信封形状。
export type DdzDownMessage =
  | { type: 'state'; seq?: number; ts: number; data: DdzView }
  | { type: 'chat'; seq?: number; ts: number; data: DdzChat }
  | { type: 'hint'; seq?: number; ts: number; data: { cards: DdzCard[] } }
  | { type: 'error'; seq?: number; ts: number; data: { code: string; message: string } }
  | { type: 'ping'; seq?: number; ts: number; data?: unknown }

// decodeDdz 把一帧原始数据解析成 DdzDownMessage。
//
// 认不出的类型返回 null：服务端将来加了新消息，老客户端应该安静忽略，
// 而不是抛异常把整条连接搞乱。
export function decodeDdz(raw: unknown): DdzDownMessage | null {
  if (typeof raw !== 'string') {
    return null
  }
  let parsed: { type?: unknown }
  try {
    parsed = JSON.parse(raw)
  } catch {
    return null
  }
  if (!parsed || typeof parsed.type !== 'string') {
    return null
  }
  switch (parsed.type) {
    case 'state':
    case 'chat':
    case 'hint':
    case 'error':
    case 'ping':
      return parsed as DdzDownMessage
    default:
      return null
  }
}
