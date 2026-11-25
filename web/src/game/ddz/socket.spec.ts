import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CLOSE_DDZ_SPECTATOR_FULL, CLOSE_DDZ_TABLE_GONE, DdzSocket } from '@/game/ddz/socket'
import { decodeDdz, type DdzDownMessage } from '@/game/ddz/types'

// 牌桌连接的用例。跑在假 WebSocket 上，验三件事：
// 地址对不对、上行帧的形状对不对、认不出的下行帧会不会把连接搞死。
//
// 重连与退避的用例在台球那份（protocol.spec.ts）里逐条测过，
// 两条连接共用同一个基类，这里不重复那一套。

// FakeWS 只实现被测代码用到的字段与方法。
class FakeWS {
  static OPEN = 1
  static CONNECTING = 0

  static instances: FakeWS[] = []

  url: string
  readyState = FakeWS.CONNECTING
  sent: string[] = []
  onopen: (() => void) | null = null
  onmessage: ((event: { data: unknown }) => void) | null = null
  onclose: ((event: { code: number }) => void) | null = null
  onerror: (() => void) | null = null

  constructor(url: string) {
    this.url = url
    FakeWS.instances.push(this)
  }

  send(data: string) {
    this.sent.push(data)
  }

  close() {
    this.readyState = 3
    this.onclose?.({ code: 1000 })
  }

  open() {
    this.readyState = FakeWS.OPEN
    this.onopen?.()
  }

  // serverClose 模拟服务端主动关门。牌桌不存在用的是 4010。
  serverClose(code = 1006) {
    this.readyState = 3
    this.onclose?.({ code })
  }

  receive(data: unknown) {
    this.onmessage?.({ data })
  }
}

// newSocket 建一个带记录回调的牌桌连接。
function newSocket(tokenValue = 'tok') {
  const messages: DdzDownMessage[] = []
  const states: string[] = []
  const fatals: number[] = []
  const socket = new DdzSocket({
    tableId: 7,
    token: () => tokenValue,
    onMessage: (msg) => messages.push(msg),
    onState: (state) => states.push(state),
    onFatal: (code) => fatals.push(code),
  })
  return { socket, messages, states, fatals }
}

// last 取最近一条发出的帧并解成对象。
function last(ws: FakeWS): { type: string; seq: number; data: Record<string, unknown> } {
  return JSON.parse(ws.sent[ws.sent.length - 1])
}

beforeEach(() => {
  FakeWS.instances = []
  vi.stubGlobal('WebSocket', FakeWS)
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('decodeDdz', () => {
  it('非字符串、坏 JSON、没有 type 一律丢弃', () => {
    expect(decodeDdz(undefined)).toBeNull()
    expect(decodeDdz('{oops')).toBeNull()
    expect(decodeDdz(JSON.stringify({ data: {} }))).toBeNull()
  })

  it('认不出的类型丢弃：服务端将来加消息不该让老客户端断连', () => {
    expect(decodeDdz(JSON.stringify({ type: 'emote', data: {} }))).toBeNull()
  })

  it('state / chat / hint / error / ping 都认得', () => {
    for (const type of ['state', 'chat', 'hint', 'error', 'ping']) {
      const msg = decodeDdz(JSON.stringify({ type, ts: 1, data: {} }))
      expect(msg?.type).toBe(type)
    }
  })
})

describe('DdzSocket', () => {
  it('连接地址带 token 与 table_id', () => {
    const { socket } = newSocket()
    socket.connect()

    expect(FakeWS.instances).toHaveLength(1)
    const url = FakeWS.instances[0].url
    expect(url).toContain('/ws/ddz')
    expect(url).toContain('token=tok')
    expect(url).toContain('table_id=7')
  })

  it('用 URL 编码过的 token：带特殊字符也不会把查询串拼坏', () => {
    const { socket } = newSocket('a+b/c=')
    socket.connect()
    expect(FakeWS.instances[0].url).toContain('token=a%2Bb%2Fc%3D')
  })

  it('连接没打开时发命令返回 0 且不发帧', () => {
    const { socket } = newSocket()
    socket.connect()

    expect(socket.ready()).toBe(0)
    expect(FakeWS.instances[0].sent).toHaveLength(0)
  })

  it('出牌只发点数与花色：value 由服务端重算，前端发什么都会被无视', () => {
    const { socket } = newSocket()
    socket.connect()
    const ws = FakeWS.instances[0]
    ws.open()

    socket.play([
      { rank: 1, value: 12, suit: 1 },
      { rank: 15, value: 15, suit: 4 },
    ])

    const frame = last(ws)
    expect(frame.type).toBe('play')
    expect(frame.data.cards).toEqual([
      { rank: 1, suit: 1 },
      { rank: 15, suit: 4 },
    ])
  })

  it('叫分带 score，0 是「不叫」', () => {
    const { socket } = newSocket()
    socket.connect()
    const ws = FakeWS.instances[0]
    ws.open()

    socket.bid(0)
    expect(last(ws).type).toBe('bid')
    expect(last(ws).data.score).toBe(0)

    socket.bid(3)
    expect(last(ws).data.score).toBe(3)
  })

  it('准备 / 不要 / 再来一局 / 提示 四种命令的类型名与后端一致', () => {
    const { socket } = newSocket()
    socket.connect()
    const ws = FakeWS.instances[0]
    ws.open()

    socket.ready()
    expect(last(ws).type).toBe('ready')
    socket.pass()
    expect(last(ws).type).toBe('pass')
    socket.restart()
    expect(last(ws).type).toBe('restart')
    socket.hint()
    expect(last(ws).type).toBe('hint')
  })

  it('聊天不带 seq：这种「播完就算」的帧不该等回执', () => {
    const { socket } = newSocket()
    socket.connect()
    const ws = FakeWS.instances[0]
    ws.open()

    socket.chat('快点吧')

    const frame = last(ws)
    expect(frame.type).toBe('chat')
    expect(frame.seq).toBe(0)
    expect(frame.data.text).toBe('快点吧')
  })

  it('seq 从 1 开始逐条递增，供错误帧配对', () => {
    const { socket } = newSocket()
    socket.connect()
    const ws = FakeWS.instances[0]
    ws.open()

    expect(socket.ready()).toBe(1)
    expect(socket.pass()).toBe(2)
    expect(socket.hint()).toBe(3)
  })

  it('收到的帧交给 onMessage', () => {
    const { socket, messages } = newSocket()
    socket.connect()
    const ws = FakeWS.instances[0]
    ws.open()

    ws.receive(JSON.stringify({ type: 'hint', ts: 1, data: { cards: [] } }))

    expect(messages).toHaveLength(1)
    expect(messages[0].type).toBe('hint')
  })

  it('脏帧不会把连接搞死', () => {
    const { socket, messages, states } = newSocket()
    socket.connect()
    const ws = FakeWS.instances[0]
    ws.open()

    ws.receive('not json')
    ws.receive(JSON.stringify({ type: 'state', ts: 1, data: { you: 0 } }))

    expect(messages).toHaveLength(1)
    expect(states).toContain('open')
  })

  // 4010 / 4011 都是「再重连也是同一个结果」，必须直接停。
  it('牌桌散了（4010）直接放弃并说明原因', () => {
    vi.useFakeTimers()
    const { socket, states, fatals } = newSocket()
    socket.connect()
    FakeWS.instances[0].serverClose(CLOSE_DDZ_TABLE_GONE)
    vi.advanceTimersByTime(20000)

    expect(fatals).toEqual([CLOSE_DDZ_TABLE_GONE])
    expect(states[states.length - 1]).toBe('gaveup')
    expect(FakeWS.instances).toHaveLength(1)
  })

  it('观战名额也满了（4011）同样不再重连', () => {
    vi.useFakeTimers()
    const { socket, fatals } = newSocket()
    socket.connect()
    FakeWS.instances[0].serverClose(CLOSE_DDZ_SPECTATOR_FULL)
    vi.advanceTimersByTime(20000)

    expect(fatals).toEqual([CLOSE_DDZ_SPECTATOR_FULL])
    expect(FakeWS.instances).toHaveLength(1)
  })

  it('普通断线（1006）照旧退避重连', () => {
    vi.useFakeTimers()
    const { socket, states, fatals } = newSocket()
    socket.connect()
    FakeWS.instances[0].open()
    FakeWS.instances[0].serverClose()
    vi.advanceTimersByTime(2000)

    expect(fatals).toEqual([])
    expect(FakeWS.instances).toHaveLength(2)
    expect(states).not.toContain('gaveup')
  })
})
