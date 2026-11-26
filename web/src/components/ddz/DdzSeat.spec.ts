import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import DdzSeat from '@/components/ddz/DdzSeat.vue'
import type { DdzPlayer } from '@/game/ddz/types'

// 座位卡的结构性用例。
//
// 这里只验「谁才画牌背、张数是 0 的时候显示什么、读秒环的比例对不对」
// 这类能读出来的事实；卡片的像素尺寸与配色靠实机截图看。

// 造一个玩家。只写用例关心的字段，其余走「正常在座」的默认值，
// 免得每个用例都抄一遍十个字段。
function player(patch: Partial<DdzPlayer> = {}): DdzPlayer {
  const base: DdzPlayer = {
    seat: 1,
    user_id: 9,
    nickname: '阿斗',
    bot: false,
    ready: true,
    online: true,
    landlord: false,
    count: 17,
    bid: -1,
  }
  return { ...base, ...patch }
}

// 座位卡的入参。写成具名接口而不是 Record<string, unknown>：
// 后者在 mount 时会被 props 的强类型拒掉，也拿不到字段名的补全。
interface SeatProps {
  player: DdzPlayer | null
  seat: number
  active?: boolean
  remainMs?: number
  totalMs?: number
  isMe?: boolean
  note?: string
  bubble?: string
  from?: 'left' | 'right' | 'top' | 'me'
}

// 模板开头有注释，Vue 会把它也当根节点，所以不直接用 wrapper.element。
function root(props: SeatProps) {
  const wrapper = mount(DdzSeat, { props })
  const found = wrapper.find('.ds')
  if (!found.exists()) {
    throw new Error('座位没有渲染出 .ds')
  }
  return wrapper
}

describe('DdzSeat 牌背', () => {
  it('对手剩几张就画几张牌背，宽度收在 96px 以内', () => {
    const wrapper = root({ player: player({ count: 17 }), seat: 1 })
    expect(wrapper.findAll('.ds__back')).toHaveLength(17)

    // 一叠牌背的总宽由 backStack 算出来写在行内；超了就会挤到座位外面。
    const deck = wrapper.find('.ds__deck')
    const width = Number.parseFloat(String(deck.attributes('style')).replace(/[^\d.]/g, ''))
    expect(width).toBeGreaterThan(20)
    expect(width).toBeLessThanOrEqual(96)
  })

  it('自己的座位不画牌背：手牌就在下面摊着', () => {
    const wrapper = root({ player: player({ count: 17 }), seat: 0, isMe: true })
    expect(wrapper.findAll('.ds__back')).toHaveLength(0)
    expect(wrapper.find('.ds__deck').exists()).toBe(false)
  })

  it('没有手牌时不画牌背，也不写「剩 0 张」', () => {
    const wrapper = root({ player: player({ count: 0 }), seat: 2 })
    expect(wrapper.find('.ds__deck').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('剩 0 张')
    expect(wrapper.find('.ds__count').exists()).toBe(false)
  })

  it('张数文字给精确值，牌背只给「大概多少」', () => {
    const wrapper = root({ player: player({ count: 7 }), seat: 2 })
    expect(wrapper.find('.ds__count').text()).toBe('剩 7 张')
    expect(wrapper.findAll('.ds__back')).toHaveLength(7)
  })
})

describe('DdzSeat 状态标记', () => {
  it('空位显示问号，不渲染任何牌背', () => {
    const wrapper = root({ player: null, seat: 3 })
    expect(wrapper.find('.ds').classes()).toContain('is-empty')
    expect(wrapper.find('.ds__name').text()).toBe('空位')
    expect(wrapper.find('.ds__initial').text()).toBe('?')
    expect(wrapper.find('.ds__deck').exists()).toBe(false)
  })

  it('服务端发的空座位（user_id 为 0）也算空位，不能写成「玩家 / 离线」', () => {
    // 等待阶段服务端对每个座位都发一条 PlayerView，空位只有 seat 与 bid=-1。
    // 只判 player 是否为 null 的话，这里会被当成「一个昵称为空的玩家」，
    // 渲染出「玩家 / 离线」——看着像有人掉线跑了，实际只是在等人进来。
    const wrapper = root({ player: player({ user_id: 0, nickname: '', online: false }), seat: 3 })
    expect(wrapper.find('.ds').classes()).toContain('is-empty')
    expect(wrapper.find('.ds__name').text()).toBe('空位')
    expect(wrapper.find('.ds__initial').text()).toBe('?')
    expect(wrapper.find('.ds__flag--warn').exists()).toBe(false)
  })

  it('只有地主戴标记：另外两家按规则必然都是农民，不必再贴一个', () => {
    const lord = root({ player: player({ landlord: true }), seat: 1 })
    expect(lord.find('.ds__badge').text()).toBe('地主')
    expect(lord.find('.ds__badge').classes()).toContain('ds__badge--landlord')

    // 叫地主之前谁都还不是农民，这时更不能出现身份标记。
    const farmer = root({ player: player({ landlord: false }), seat: 1 })
    expect(farmer.find('.ds__badge').exists()).toBe(false)
  })

  it('机器人头像写「机」，离线且非机器人才标离线', () => {
    const bot = root({ player: player({ bot: true }), seat: 2 })
    expect(bot.find('.ds__initial').text()).toBe('机')
    expect(bot.text()).toContain('机器人')
    expect(bot.find('.ds__flag--warn').exists()).toBe(false)

    const offline = root({ player: player({ online: false }), seat: 2 })
    expect(offline.find('.ds__flag--warn').text()).toBe('离线')

    // 机器人本来就不连 WS，不该被当成掉线标红。
    const botOffline = root({ player: player({ bot: true, online: false }), seat: 2 })
    expect(botOffline.find('.ds__flag--warn').exists()).toBe(false)
  })

  it('轮到他时才画读秒环，环的缺口跟着剩余比例走', () => {
    const idle = root({ player: player(), seat: 1, active: false, remainMs: 5000, totalMs: 20000 })
    expect(idle.find('.ds__ring').exists()).toBe(false)

    const active = root({ player: player(), seat: 1, active: true, remainMs: 5000, totalMs: 20000 })
    const ring = active.find('.ds__ring-fg')
    expect(ring.exists()).toBe(true)
    expect(active.find('.ds__secs').text()).toBe('5')

    // 走过四分之一，环就该只留四分之三的缺口（offset = 周长 × 0.75）。
    const circumference = 2 * Math.PI * 46
    const offset = Number(ring.attributes('stroke-dashoffset'))
    expect(offset).toBeCloseTo(circumference * 0.75, 1)
  })

  it('剩余时间比总时长还大时不倒着长，比例夹在 1', () => {
    const wrapper = root({ player: player(), seat: 1, active: true, remainMs: 30000, totalMs: 20000 })
    const offset = Number(wrapper.find('.ds__ring-fg').attributes('stroke-dashoffset'))
    expect(offset).toBeCloseTo(0, 1)
  })
})

describe('DdzSeat 文字', () => {
  it('短标注和聊天气泡是两个东西，同时出现互不覆盖', () => {
    const wrapper = root({ player: player(), seat: 1, note: '叫 3 分', bubble: '17 张牌你能秒我？' })
    expect(wrapper.find('.ds__note').text()).toBe('叫 3 分')
    expect(wrapper.find('.ds__bubble').text()).toBe('17 张牌你能秒我？')
  })

  it('气泡按座位方向朝桌心长，右家贴右边、对家往下挂', () => {
    // 右家的大气泡必须从右边往左长，否则一句长话会一直伸到屏幕外。
    const right = root({ player: player(), seat: 1, bubble: '哈哈', from: 'right' })
    expect(right.find('.ds').classes()).toContain('is-from-right')

    // 对家坐在正上方，气泡往上挂会顶出牌桌，所以改成往坐下长。
    const top = root({ player: player(), seat: 2, bubble: '哈哈', from: 'top' })
    expect(top.find('.ds').classes()).toContain('is-from-top')

    // 没有方向（默认「自己」）时不带这两个类，走默认的往上长。
    const me = root({ player: player(), seat: 0, isMe: true, bubble: '哈哈' })
    expect(me.find('.ds').classes()).not.toContain('is-from-right')
    expect(me.find('.ds').classes()).not.toContain('is-from-top')
  })

  it('只发一个表情的气泡放大成贴纸，带字的聊天不放大', () => {
    const emoji = root({ player: player(), seat: 1, bubble: '👍' })
    expect(emoji.find('.ds__bubble').classes()).toContain('is-emoji')

    const text = root({ player: player(), seat: 1, bubble: '快点吧' })
    expect(text.find('.ds__bubble').classes()).not.toContain('is-emoji')

    // 一句话里哪怕只有一个汉字也不能放大：那会把整句撑成两屏高。
    const mixed = root({ player: player(), seat: 1, bubble: '👍 好牌' })
    expect(mixed.find('.ds__bubble').classes()).not.toContain('is-emoji')
  })

  it('没有昵称时退回「玩家」，不会露出空白头像', () => {
    const wrapper = root({ player: player({ nickname: '' }), seat: 1 })
    expect(wrapper.find('.ds__name').text()).toBe('玩家')
    expect(wrapper.find('.ds__initial').text()).toBe('玩')
  })
})
