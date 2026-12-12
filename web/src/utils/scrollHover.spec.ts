import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { HOVER_CLASS, SCROLL_CLASS, installScrollHoverGuard } from './scrollHover'

// 滚动期间要「实时亮对」：鼠标不动只滚滚轮，浮起要跟着光标下的那张卡走。
let dispose: (() => void) | null = null
const root = document.documentElement

// rAF 收进队列手动 flush，断言才不用等帧。
let pending: FrameRequestCallback | null = null
function flushFrame() {
  const run = pending
  pending = null
  run?.(0)
}

beforeEach(() => {
  pending = null
  vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => {
    pending = cb
    // 返回 0：内部以 `frame` 的假值判断是否已排队，本轮跑完才允许再排。
    return 0
  })
  vi.stubGlobal('cancelAnimationFrame', () => {
    pending = null
  })
})

afterEach(() => {
  dispose?.()
  dispose = null
  root.classList.remove(SCROLL_CLASS)
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
})

function card(cls: string) {
  const el = document.createElement('div')
  el.className = cls
  const inner = document.createElement('span')
  el.appendChild(inner)
  document.body.appendChild(el)
  return { el, inner }
}

// elementFromPoint 只在真实布局下有意义，jsdom 恒返回 null，这里直接给定命中结果。
function hitTest(inner: Element | null) {
  document.elementFromPoint = () => inner
}

function move(x = 20, y = 20) {
  window.dispatchEvent(new MouseEvent('pointermove', { clientX: x, clientY: y }))
}

describe('滚动期间 hover 实时跟手', () => {
  it('一滚动就挂 is-scrolling，指针一动就摘掉', () => {
    dispose = installScrollHoverGuard()
    expect(root.classList.contains(SCROLL_CLASS)).toBe(false)

    window.dispatchEvent(new Event('scroll'))
    expect(root.classList.contains(SCROLL_CLASS)).toBe(true)

    move()
    expect(root.classList.contains(SCROLL_CLASS)).toBe(false)
  })

  it('滚动时把 is-hover 挂到光标下的卡片，并随滚动换手', () => {
    const a = card('ac')
    const b = card('ac')
    hitTest(a.inner)
    dispose = installScrollHoverGuard()

    // 先记住指针位置，再滚。
    move()
    window.dispatchEvent(new Event('scroll'))
    flushFrame()

    expect(a.el.classList.contains(HOVER_CLASS)).toBe(true)
    expect(b.el.classList.contains(HOVER_CLASS)).toBe(false)

    // 鼠标一动不动，列表又滚了一段：光标下换成了另一张。
    hitTest(b.inner)
    window.dispatchEvent(new Event('scroll'))
    flushFrame()

    expect(a.el.classList.contains(HOVER_CLASS)).toBe(false)
    expect(b.el.classList.contains(HOVER_CLASS)).toBe(true)
  })

  it('命中卡片内部的文字也算那一张卡', () => {
    const a = card('hit')
    hitTest(a.inner)
    dispose = installScrollHoverGuard()

    move()
    window.dispatchEvent(new Event('scroll'))
    flushFrame()

    expect(a.el.classList.contains(HOVER_CLASS)).toBe(true)
  })

  it('滚到卡片之外就撤掉，不会留下最后一张亮着', () => {
    const a = card('ac')
    hitTest(a.inner)
    dispose = installScrollHoverGuard()

    move()
    window.dispatchEvent(new Event('scroll'))
    flushFrame()
    expect(a.el.classList.contains(HOVER_CLASS)).toBe(true)

    hitTest(document.body)
    window.dispatchEvent(new Event('scroll'))
    flushFrame()
    expect(a.el.classList.contains(HOVER_CLASS)).toBe(false)
  })

  it('指针一动就交还原生 hover，手动标记清空', () => {
    const a = card('ac')
    hitTest(a.inner)
    dispose = installScrollHoverGuard()

    move()
    window.dispatchEvent(new Event('scroll'))
    flushFrame()
    expect(a.el.classList.contains(HOVER_CLASS)).toBe(true)

    move(30, 40)
    expect(a.el.classList.contains(HOVER_CLASS)).toBe(false)
    expect(root.classList.contains(SCROLL_CLASS)).toBe(false)
  })

  it('没有指针坐标（键盘翻页）时不做命中判断', () => {
    const a = card('ac')
    hitTest(a.inner)
    dispose = installScrollHoverGuard()

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'PageDown' }))
    window.dispatchEvent(new Event('scroll'))
    flushFrame()

    expect(root.classList.contains(SCROLL_CLASS)).toBe(true)
    expect(a.el.classList.contains(HOVER_CLASS)).toBe(false)
  })

  it('连续滚动只挂一次 class，不来回闪', () => {
    dispose = installScrollHoverGuard()

    window.dispatchEvent(new Event('scroll'))
    window.dispatchEvent(new Event('scroll'))
    window.dispatchEvent(new Event('scroll'))

    expect(root.classList.contains(SCROLL_CLASS)).toBe(true)
  })

  it('触摸抬起手之后旧坐标作废，不会拿手指位置乱猜', () => {
    const a = card('ac')
    hitTest(a.inner)
    dispose = installScrollHoverGuard()

    move()
    window.dispatchEvent(new Event('touchstart'))
    window.dispatchEvent(new Event('scroll'))
    flushFrame()

    expect(a.el.classList.contains(HOVER_CLASS)).toBe(false)
  })

  it('卸载之后不再改 class', () => {
    const off = installScrollHoverGuard()
    off()

    window.dispatchEvent(new Event('scroll'))

    expect(root.classList.contains(SCROLL_CLASS)).toBe(false)
  })
})
