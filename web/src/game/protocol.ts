import type { MatchSnapshot, Seat, ShotParams, Viewer } from './types'
import type { ShotFrame } from './animator'
import { ReconnectingSocket, wsEndpoint } from '@/utils/reconnecting-socket'
import type { SocketState } from '@/utils/reconnecting-socket'

// 对局 WebSocket 的客户端。
//
// 与 utils/ws.ts 的通知连接是两条独立的连接，不共用：
//   - 通知是「一个用户一条」，跟人在哪个页面无关；
//   - 对局是「一个页面一局」，地址里带 match_id，进房与退房都要新建/关闭。
// 混在一条连接上的话，切换对局要复用连接并改订阅，出错时很难说清是哪一层的问题。
//
// 重连、退避、心跳看门狗这些「与玩什么游戏无关」的部分在
// utils/reconnecting-socket.ts 里，斗地主那条连接用的是同一个基类。

// ===== 下行消息 =====
//
// 字段与后端 internal/pool/protocol.go 逐字对齐。
// 这里不做校验也不补默认值：服务端是唯一权威，缺字段就是协议不一致，
// 应该在开发期立刻报出来，而不是被一层宽松解析吞掉。

export interface JoinedData {
  match_id: number
  room_code: string
  // seat 是 Viewer 而不是 Seat：观战进房时服务端给 -1，
  // 对局页拿它当座位用之前必须先收窄（见 match.vue 的 seatOfViewer）。
  seat: Viewer
  practice: boolean
}

export interface TurnData {
  seat: Seat
  deadline_ms: number
}

// ShotEvent 是一条击球事件。type 是已归类的四类之一
// （stick_ball / ball_ball / cushion / ball_pocket），
// a / b 是参与的两个球号，非球球事件里 b 为空串。
export interface ShotEvent {
  t: number
  type: string
  a: string
  b: string
}

// ShotData 是一杆的结果。frames 直接就是 animator 要的形状：
// [球号, x, y, z] 的混合数组，服务端原样透传 pool-sim 的输出。
export interface ShotData {
  seq: number
  seat: Seat
  params: ShotParams
  duration: number
  events: ShotEvent[]
  frames: ShotFrame[]
  final: Array<{ id: string; x: number; y: number; z: number; on_table: boolean }>
  sim_ms: number
}

// ShotPayloadResult 是上行 shoot 里带的那一杆结果。
//
// 轨迹、事件、终局三样都由客户端算：服务端只做区间校验与规则判定，
// 再把整份结果转发给对手（对手不重算，看到的画面与出杆方完全一致）。
export interface ShotPayloadResult {
  duration: number
  events: ShotEvent[]
  frames: ShotFrame[]
  final: Array<{ id: string; x: number; y: number; z: number; on_table: boolean }>
}

export interface FoulData {
  code: string
  reason: string
  ball_in_hand: boolean
  seat: Seat
}

export interface ResultData {
  winner: Seat
  reason: string
  // series 是这一轮连续对局结算后的比分（含刚打完这一局），按座位排。
  // 判负与离场这两条路径之后不会再补快照，所以比分必须跟着结果帧一起来。
  series: [number, number]
  // 服务端仍会带这两个积分增量（库里的 rating 还在算），界面已经不显示了。
  // 留着字段是因为它属于线上协议：删掉类型不会让服务端少发这两个键。
  elo_delta_0: number
  elo_delta_1: number
}

export interface PeerData {
  event: 'joined' | 'left' | 'offline'
  seat: Seat
}

// AimData 是某一方此刻的瞄准姿态。
//
// 只带角度、力度与击球点：杆子画在哪、拉多远由本端算，服务端不掺和外观。
// a / b 是加塞（左右、高低，-1 到 1），对面要看到同一颗球面上的点位。
// 这条消息不进快照、不留历史，丢了下一帧立刻补上。
export interface AimData {
  seat: Seat
  phi: number
  power: number
  a: number
  b: number
}

export interface ErrorData {
  code: string
  message: string
}

// ChatData 是对局内的一条聊天（文字或表情）。
//
// 服务端只做实时转发，不进快照、不留历史：重连之后聊天列表是空的，
// 这是有意的——对局内的闲聊没有回看价值，存下来还要处理一堆清理的事。
// id 由服务端发号，拿它当列表 key；本地自己发的那条用负数 id 区分。
export interface ChatData {
  seat: Seat
  text: string
  id: number
  ts: number
}

// DownMessage 是下行信封的联合类型，按 type 收窄。
// 用联合而不是「一堆可选字段」：页面里写 switch (msg.type) 就能拿到对应 data，
// 写错分支名编译期就报。
export type DownMessage =
  | { type: 'joined'; seq?: number; ts: number; data: JoinedData }
  | { type: 'state'; seq?: number; ts: number; data: MatchSnapshot }
  | { type: 'turn'; seq?: number; ts: number; data: TurnData }
  | { type: 'shot'; seq?: number; ts: number; data: ShotData }
  | { type: 'foul'; seq?: number; ts: number; data: FoulData }
  | { type: 'result'; seq?: number; ts: number; data: ResultData }
  | { type: 'peer'; seq?: number; ts: number; data: PeerData }
  | { type: 'aim'; seq?: number; ts: number; data: AimData }
  | { type: 'chat'; seq?: number; ts: number; data: ChatData }
  | { type: 'error'; seq?: number; ts: number; data: ErrorData }

// ConnectionState 在传输层叫 SocketState，这里换个名字再导出：
// 页面 import 的是 protocol，不该为了一个状态名再记一个模块路径。
// gaveup 与 closed 分开：closed 还会自动重连，gaveup 不会。
export type ConnectionState = SocketState

// 服务端在升级之后拒绝时用的关闭码，与 internal/pool/protocol.go 一致。
//
// 握手前的 4xx 在浏览器里读不到（一律表现为一次连接失败），
// 所以「对局没了」「观战名额满了」这类业务性拒绝都改成升级后用关闭码说，
// 客户端读得到就能立刻停，而不是退避重试四十七秒再给一个必然失败的按钮。
export const CLOSE_SPECTATOR_FULL = 4001
export const CLOSE_MATCH_GONE = 4004

export interface GameSocketOptions {
  matchId: number | string
  // token 是个 getter 不是字符串：access 只有 15 分钟，断线重连往往发生在
  // 很久以后，建连时就把 token 定死会让重连一直用过期凭证被服务端拒掉。
  token: () => string
  // onMessage 每收到一条合法下行消息调用一次。
  onMessage: (msg: DownMessage) => void
  // onState 连接状态变化。gaveup 时页面应该提示「对局已结束」并回大厅。
  onState: (state: ConnectionState) => void
  // onFatal 收到业务关闭码时调用，之后不会再重连。
  // 页面据此显示「为什么看不了」，而不是挂一个必然失败的重试按钮。
  onFatal?: (code: number) => void
}

// GameSocket 是台球这一侧的协议外壳：只负责「地址怎么拼、上行帧长什么样」。
// 重连、退避、看门狗都在 ReconnectingSocket 里。
//
// 用法：new GameSocket(opts) → connect() → 用 shoot / placeCue 发命令 → close()。
// 组件卸载时必须 close()，否则连接会一直挂着直到服务端读超时。
export class GameSocket extends ReconnectingSocket<DownMessage> {
  constructor(opts: GameSocketOptions) {
    super({
      url: () => {
        const token = opts.token()
        // 空 token 让基类直接宣告放弃：继续拿空凭证重连只会白发一轮请求。
        if (!token) {
          return ''
        }
        return wsEndpoint('/ws/game', { token, match_id: String(opts.matchId) })
      },
      decode,
      onMessage: opts.onMessage,
      onState: opts.onState,
      onFatal: opts.onFatal,
    })
  }

  // shoot 出杆。返回这次请求的 seq，供页面把 error 帧对到具体哪一杆。
  //
  // result 是本地算好的这一杆。服务端不再自己跑物理，直接采用它并按规则判定，
  // 所以两边看到的是同一次计算的结果——不存在「预测完了再拼权威轨迹」那一段跳变。
  // 不带 result 时服务端退回 pool-sim（老客户端），这条退路不参与新玩法。
  shoot(params: ShotParams, result: ShotPayloadResult): number {
    return this.send('shoot', {
      phi: params.phi,
      power: params.power,
      theta: params.theta,
      a: params.a,
      b: params.b,
      result: {
        duration: result.duration,
        events: result.events,
        frames: result.frames,
        final: result.final,
      },
    })
  }

  // placeCue 把母球摆到指定位置（手中球时用）。
  placeCue(x: number, y: number): number {
    return this.send('place_cue', { x, y })
  }

  // aim 上报自己的瞄准姿态，服务端转给对面与观战者。
  //
  // 加塞（a、b）跟着一起发：对面看到的力度条与击球点必须是同一时刻的，
  // 分成两条消息就会有「力度已经变了、点位还是上一帧」的错位。
  // 不带 seq：这是一条只播不答的帧，调用方也不该去等它的回执。
  sendAim(phi: number, power: number, a: number, b: number): void {
    this.sendRaw('aim', { phi, power, a, b })
  }

  // chat 发一条聊天。服务端只转给对方与观战者，不回显给发送方，
  // 所以调用方要把这条消息自己落进列表（本地回显），否则自己看不到。
  //
  // 不带 seq 的用途与 aim 相同：这是一条「播完就算」的消息，
  // 被限流丢掉时服务端也不回错误，本地已经显示了，不影响对话。
  sendChat(text: string): void {
    this.sendRaw('chat', { text })
  }

  // leave 告知服务端自己退出。服务端据此判负并结算。
  leave(): number {
    return this.send('leave', {})
  }
}

// decode 把一帧原始数据解析成 DownMessage。
//
// 认不出的类型返回 null：将来服务端加了新消息类型（观战、表情），
// 老客户端应该安静忽略而不是抛异常把整条连接搞乱。
export function decode(raw: unknown): DownMessage | null {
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
    case 'joined':
    case 'state':
    case 'turn':
    case 'shot':
    case 'foul':
    case 'result':
    case 'peer':
    case 'aim':
    case 'chat':
    case 'error':
      return parsed as DownMessage
    default:
      return null
  }
}
