import { afterEach, describe, expect, it } from 'vitest'
import { installScrollHoverGuard } from './scrollHover'

// 滚动期间不亮 hover：不然后：「鼠标不动滚滚轮，浮起还留在上一张卡上」。
let dispose: (() => void) | null = null
const root = document.documentElement

afterEach(() => {
  dispose?.()
  dispose = null
  root.classList.remove('is-scrolling')
})

describe('滚动期间压掉 hover', () => {
  it('一滚动就挂 is-scrolling，指针一动就摘掉', () => {
    dispose = installScrollHoverGuard()
    expect(root.classList.contains('is-scrolling')).toBe(false)

    window.dispatchEvent(new Event('scroll'))
    expect(root.classList.contains('is-scrolling')).toBe(true)

    window.dispatchEvent(new Event('pointermove'))
    expect(root.classList.contains('is-scrolling')).toBe(false)
  })

  it('连续滚动不会来回切换', () => {
    // 滚轮一次发好几个 scroll，每个都摘一次再挂一次的话，
    // hover 会在滚动中途反复闪回来。
    dispose = installScrollHoverGuard()

    window.dispatchEvent(new Event('scroll'))
    window.dispatchEvent(new Event('scroll'))
    window.dispatchEvent(new Event('scroll'))

    expect(root.classList.contains('is-scrolling')).toBe(true)
  })

  it('键盘翻页也算滚动，之后移动鼠标能恢复', () => {
    dispose = installScrollHoverGuard()

    window.dispatchEvent(new Event('scroll'))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'PageDown' }))
    expect(root.classList.contains('is-scrolling')).toBe(false)

    window.dispatchEvent(new Event('scroll'))
    window.dispatchEvent(new Event('touchstart'))
    expect(root.classList.contains('is-scrolling')).toBe(false)
  })

  it('卸载之后不再改 class', () => {
    const off = installScrollHoverGuard()
    off()

    window.dispatchEvent(new Event('scroll'))

    expect(root.classList.contains('is-scrolling')).toBe(false)
  })
})
