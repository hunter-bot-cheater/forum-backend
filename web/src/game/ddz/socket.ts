import { ReconnectingSocket, wsEndpoint, type SocketState } from '@/utils/reconnecting-socket'
import { decodeDdz, type DdzCard, type DdzDownMessage } from './types'

// 斗地主牌桌连接（/api/ws/ddz?token&table_id）。
//
// 与台球那条连接是两条独立连接：地址、上行命令、下行消息全都不一样，
// 合用一条只会让两个协议相互污染。重连、退避、心跳看门狗是同一套，
// 在 utils/reconnecting-socket.ts 里。

// 服务端在升级之后拒绝时用的关闭码，与 internal/ddz/ws.go 一致。
// 4010 是牌桌已经散了，4011 是既坐不下、观战名额也满了。
export const CLOSE_DDZ_TABLE_GONE = 4010
export const CLOSE_DDZ_SPECTATOR_FULL = 4011

export interface DdzSocketOptions {
  tableId: number | string
  // token 是 getter：access 只有 15 分钟，重连可能发生在很久以后。
  token: () => string
  onMessage: (msg: DdzDownMessage) => void
  onState: (state: SocketState) => void
  // onFatal 收到 4010/4011 时调用，之后不会再重连。
  onFatal?: (code: number) => void
}

// DdzSocket 是牌桌这一侧的协议外壳：只负责地址与上行帧的形状。
//
// 上行命令与 internal/ddz/ws.go 的 Cmd* 常量一一对应，
// 数据形状也照抄那边解包用的结构体：
// 出牌只发 rank + suit，value 由服务端按 rank 重算（前端改了也没用）。
export class DdzSocket extends ReconnectingSocket<DdzDownMessage> {
  constructor(opts: DdzSocketOptions) {
    super({
      url: () => {
        const token = opts.token()
        // 空 token 让基类直接放弃：拿空凭证重连只会白发一轮请求。
        if (!token) {
          return ''
        }
        return wsEndpoint('/ws/ddz', { token, table_id: String(opts.tableId) })
      },
      decode: decodeDdz,
      onMessage: opts.onMessage,
      onState: opts.onState,
      onFatal: opts.onFatal,
    })
  }

  // ready 准备。所有在座真人都准备好就自动开局，没有「房主开始」这一步。
  ready(): number {
    return this.send('ready', {})
  }

  // unready 取消准备。点错了、或者想等人齐了再开，都要能退回来。
  // 服务端把它当成幂等操作：本来就没准备时什么也不做，不会回错误。
  unready(): number {
    return this.send('unready', {})
  }

  // bid 叫分。0 是不叫，1~3 是分值，必须严格高于当前最高分。
  bid(score: number): number {
    return this.send('bid', { score })
  }

  // play 出牌。只发点数与花色：value 由服务端按 rank 重算，
  // 这样客户端就算发了一份自相矛盾的牌也没法绕过比大小。
  play(cards: DdzCard[]): number {
    const payload: Array<{ rank: number; suit: number }> = []
    for (const card of cards) {
      payload.push({ rank: card.rank, suit: card.suit })
    }
    return this.send('play', { cards: payload })
  }

  // pass 不要。空场时服务端会拒（不能过牌），前端也提前把按钮禁掉。
  pass(): number {
    return this.send('pass', {})
  }

  // chat 发一条聊天。服务端只转给别人，不回显给发送方，本地要自己落一条。
  chat(text: string): void {
    this.sendRaw('chat', { text })
  }

  // restart 打完一局再来一局。与台球「再约」不同，这里不要求所有人同意：
  // 点了的人进下一局，没点的座位补机器人。
  restart(): number {
    return this.send('restart', {})
  }

  // hint 要一次提示。服务端回 type=hint 的帧，空数组表示要不起。
  hint(): number {
    return this.send('hint', {})
  }

  // capacity 改房间人数。只有房主、准备阶段有效，服务端会按在座人数再做一次校验，
  // 前端把按钮禁掉只是少一次往返，规则不靠它。
  capacity(seats: number): number {
    return this.send('capacity', { capacity: seats })
  }
}
