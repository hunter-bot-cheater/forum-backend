import { wsURL } from '@/utils/ws'

// 对局连接的重连传输层。
//
// 台球（/ws/game）与斗地主（/ws/ddz）是两条独立的连接，但「什么算断线、
// 重连几次后放弃、半开连接多久算死」这些问题跟玩什么游戏无关。
// 两处各写一份的话，将来调退避参数必然只改一处，另一处就慢慢变成
// 「台球拔网能自己回来、斗地主不行」这种很难复现的差异。
//
// 这一层只负责把帧原样转给上层：怎么解、解出来是什么意思，由各自的协议模块决定。

// ConnectionState 是连接状态，页面据此渲染顶部提示条。
// gaveup 与 closed 分开：closed 还会自动重连，gaveup 不会。
export type SocketState = 'connecting' | 'open' | 'closed' | 'gaveup'

// 服务端在升级之后拒绝时用的关闭码都从 4000 起（1000-2999 协议保留，
// 3000-3999 留给库）。换句话说：落在这个区间的关闭码都不是网络问题，
// 重连没有意义，应该直接停下来把原因告诉用户。
const CLOSE_FATAL_BASE = 4000

// 重连上限。超过就放弃，等用户点「重新连接」。
//
// 取 8 次而不是三五次，是为了盖住「拔网半分钟」这种真实情况：
// 退避序列是 0.4+0.8+1.6+3.2+5+5+5+5 ≈ 26 秒（另有 0~400ms 抖动），
// 断网二十秒的人不用做任何事就能自己接回来。
const MAX_RETRY = 8

// 退避基数，实际间隔是 base * 2^n，上限 5 秒，再叠 0~500ms 抖动。
//
// 对局中途断一次，对手那边马上就显示「掉线了」，所以第一次重连要快：
// 0.4 秒 reconnect 成功的话，对面连提示都来不及看清。
const RETRY_BASE = 400
const RETRY_CAP = 5000

// 连接要稳定这么久才算「这次重连真的成功了」，才把重试预算清零。
//
// 不在 onopen 里立刻清零：服务端或前置代理接受升级后马上关（1006、1011，
// 或者库自己的 3xxx 码）时，立刻清零会让退避永远停在 400 毫秒一档，
// 页面无限重连、永远走不到 gaveup，用户也就永远等不到「重新连接」。
const STABLE_MS = 5000

// SILENCE_MS 是「多久一条帧都没收到就认定这条连接已经死了」。
//
// 服务端每 25 秒推一条应用层心跳（见 internal/gamekit 的 writeLoop），
// 这里取两倍多一点。没有它的话，手机切网的半开连接要等内核 TCP
// 重传超时才会报错，那期间双方都以为还连着，对面已经盯着
// 「对手掉线了」等了好几分钟。
const SILENCE_MS = 60_000
const WATCHDOG_MS = 5_000

// 抖动范围。让同一时刻掉线的多个客户端不要在同一毫秒一起回来。
const JITTER_MS = 500

export interface ReconnectingSocketOptions<T> {
  // url 是 getter 而不是字符串：access 只有 15 分钟，断线重连往往发生在
  // 很久以后，建连时就把地址（里面带 token）定死会让重连一直用过期凭证。
  url: () => string
  // decode 把一帧原始数据解成上层消息，认不出返回 null。
  // 认不出的帧静默丢弃：服务端将来加了新消息类型，老客户端不该因此断连。
  decode: (raw: unknown) => T | null
  onMessage: (msg: T) => void
  onState: (state: SocketState) => void
  // onFatal 收到业务关闭码时调用，之后不会再重连。
  // 页面据此显示「为什么看不了」，而不是挂一个必然失败的重试按钮。
  onFatal?: (code: number) => void
}

// ReconnectingSocket 管理一条会自动重连的 WebSocket。
//
// 用法：connect() → 用子类暴露的命令方法发帧 → 组件卸载时 close()。
// 忘了 close() 的话连接会一直挂着，直到服务端读超时才回收。
export class ReconnectingSocket<T> {
  protected opts: ReconnectingSocketOptions<T>
  private socket: WebSocket | null = null
  private retryCount = 0
  private retryTimer: ReturnType<typeof setTimeout> | null = null
  // stableTimer 是「连接已经稳定」的计时器，见 STABLE_MS。
  private stableTimer: ReturnType<typeof setTimeout> | null = null
  // manualClose 区分「我们自己关的」与「网络断了」：
  // 主动离开页面后不该再重连，否则会在服务端一直挂着一条幽灵连接。
  private manualClose = false
  // lastFrameAt 是最后一次收到任何帧的时刻，看门狗靠它判断连接是否还活着。
  private lastFrameAt = 0
  private watchdogTimer: ReturnType<typeof setInterval> | null = null
  private seq = 0
  private state: SocketState = 'closed'

  constructor(opts: ReconnectingSocketOptions<T>) {
    this.opts = opts
  }

  // connect 发起第一次握手。重复调用无副作用。
  connect() {
    if (this.socket || this.retryTimer) {
      return
    }
    this.manualClose = false
    // 计数必须复位：gaveup 之后再调 connect 是一次全新的人工重试，
    // 不复位的话第一次握手失败就会立刻再判一次 gaveup（计数还停在上限）。
    this.retryCount = 0
    this.open()
  }

  // close 主动断开且不再重连。
  close() {
    this.manualClose = true
    this.clearStableTimer()
    this.stopWatchdog()
    if (this.retryTimer) {
      clearTimeout(this.retryTimer)
      this.retryTimer = null
    }
    if (this.socket) {
      this.socket.close()
      this.socket = null
    }
    this.setState('closed')
  }

  // opened 给子类判断现在能不能发帧。
  protected opened(): boolean {
    return this.socket !== null && this.socket.readyState === WebSocket.OPEN
  }

  // send 拼信封、发出去、返回 seq。
  //
  // 连接不在时返回 0 而不是抛异常：操作按钮在断线期间本就该是禁用的，
  // 真的漏了一处也不值得让页面崩掉，丢一次操作比白屏好。
  protected send(type: string, data: Record<string, unknown>): number {
    if (!this.socket || this.socket.readyState !== WebSocket.OPEN) {
      return 0
    }
    this.seq += 1
    const frame = { type, seq: this.seq, ts: Date.now(), data }
    this.socket.send(JSON.stringify(frame))
    return this.seq
  }

  // sendRaw 发一条不带 seq 的帧。
  //
  // 用于「播完就算」的消息（台球的 aim、两边的 chat）：它们不需要回执，
  // 被服务端限流丢掉时也不该在页面上弹错。
  protected sendRaw(type: string, data: Record<string, unknown>): void {
    if (!this.socket || this.socket.readyState !== WebSocket.OPEN) {
      return
    }
    this.socket.send(JSON.stringify({ type, seq: 0, ts: Date.now(), data }))
  }

  private setState(state: SocketState) {
    this.state = state
    this.opts.onState(state)
  }

  // current 返回当前连接状态，供日志与断言使用。
  current(): SocketState {
    return this.state
  }

  private clearStableTimer() {
    if (this.stableTimer) {
      clearTimeout(this.stableTimer)
      this.stableTimer = null
    }
  }

  // startWatchdog 在连上之后开始盯着「还有没有帧进来」。
  //
  // 只靠浏览器的 onclose 是不够的：连接变成半开（手机切网、NAT 回收会话）
  // 之后 socket.readyState 一直是 OPEN，onclose 要等内核 TCP 重传超时才来。
  // 那几分钟里这一侧毫无察觉，对面已经看到「对手掉线了」。
  private startWatchdog() {
    this.stopWatchdog()
    this.lastFrameAt = Date.now()
    this.watchdogTimer = setInterval(() => {
      if (!this.socket || this.socket.readyState !== WebSocket.OPEN) {
        return
      }
      if (Date.now() - this.lastFrameAt < SILENCE_MS) {
        return
      }
      // 自己关掉，onclose 会接手重连。这一条连接在浏览器看来还 OPEN，
      // 但我们知道它已经收不到东西了。
      this.socket.close()
    }, WATCHDOG_MS)
  }

  private stopWatchdog() {
    if (this.watchdogTimer) {
      clearInterval(this.watchdogTimer)
      this.watchdogTimer = null
    }
  }

  // open 真正发起一次握手。
  private open() {
    const url = this.opts.url()
    // 地址拼不出来（最常见的是已登出、token 取不到）就别再重连了：
    // 继续重试只会拿着空凭证在服务端门口转圈，用户等到的必然是一次失败。
    if (!url) {
      this.manualClose = true
      this.setState('gaveup')
      return
    }
    let ws: WebSocket
    try {
      ws = new WebSocket(url)
    } catch {
      // 地址拼不出来（token 空、location 缺失）与网络失败按同一条路退避，
      // 上层看到的都是「没连上」。
      this.scheduleRetry()
      return
    }
    this.socket = ws
    this.setState('connecting')

    ws.onopen = () => {
      this.setState('open')
      this.startWatchdog()
      this.clearStableTimer()
      this.stableTimer = setTimeout(() => {
        this.retryCount = 0
        this.stableTimer = null
      }, STABLE_MS)
    }

    ws.onmessage = (event) => {
      // 任何一帧（包括服务端的心跳）都说明这条连接还活着。
      this.lastFrameAt = Date.now()
      const msg = this.opts.decode(event.data)
      if (!msg) {
        return
      }
      this.opts.onMessage(msg)
    }

    ws.onclose = (event) => {
      // 旧连接的回调可能在新连接建好之后才到（浏览器关连接是异步的）。
      // 不认身份的话它会把新连接从字段上清掉——之后 send 全被丢掉、
      // 界面显示「重连中」而其实连着，还会多排一次退避。
      if (this.socket !== ws) {
        return
      }
      this.socket = null
      this.clearStableTimer()
      this.stopWatchdog()
      // 业务关闭码：服务端已经明确说了「这条路走不通」，
      // 再退避重试只是让人对着一个必然失败的页面等四十七秒。
      if (event.code >= CLOSE_FATAL_BASE) {
        this.manualClose = true
        this.opts.onFatal?.(event.code)
        // 先要知道「为什么」，页面才谈得上显示什么；同时置成终态，
        // 否则界面会停在「已连接」而其实一条消息都收不到了。
        this.setState('gaveup')
        return
      }
      if (this.manualClose) {
        return
      }
      this.scheduleRetry()
    }

    // onerror 之后一定会有 onclose，重连只写在 onclose 里：
    // 两处都写会排出两个定时器，最后连出两条连接。
    ws.onerror = () => {}
  }

  // scheduleRetry 安排下一次重连，超过上限就宣告放弃。
  private scheduleRetry() {
    if (this.manualClose || this.retryTimer) {
      return
    }
    if (this.retryCount >= MAX_RETRY) {
      this.setState('gaveup')
      return
    }
    const base = Math.min(RETRY_CAP, RETRY_BASE * Math.pow(2, this.retryCount))
    const delay = base + Math.floor(Math.random() * JITTER_MS)
    this.retryCount += 1
    this.setState('closed')
    this.retryTimer = setTimeout(() => {
      this.retryTimer = null
      this.open()
    }, delay)
  }
}

// wsEndpoint 拼一条对局连接的地址。两个协议模块共用，省得各写一遍路径。
export function wsEndpoint(path: string, params: Record<string, string>): string {
  return wsURL(path, params)
}
