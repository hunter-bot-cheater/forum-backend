// 滚动时让「跟随鼠标」的视觉状态实时落到光标下的那一张上。
//
// 起因：鼠标不动、只滚滚轮时，卡片会一直保持上一次的浮起/高亮，
// 而光标其实已经落到别的卡片上。
//
// 原因是浏览器把滚动放在合成线程上做，主线程不参与，也就不会重新判断
// 「光标下面是哪个元素」——`:hover` 于是停在滚动前的那一张上。
// 这不只是某个组件写错了：全站所有 :hover 都有同样的问题。
//
// 做法分两步：
// 1. 一滚动就给 <html> 挂 is-scrolling，让原生 `:hover` 这条分支失效
//    （否则旧的会亮着，同时新判断的也亮，两张一起浮起）；
// 2. 每帧用最后一次指针坐标做一次 elementFromPoint，命中 HOVER_TARGETS
//    就给那个元素挂 is-hover —— 由类名接管浮起，于是滚动过程中光标压到
//    哪一张，浮起就跟到哪一张，不再有滞后。
//
// 滚动停下来后 is-hover 留在原处（画面是静止的，本来就该亮着它），
// 直到指针真的动了一下（pointermove / pointerdown）：那一刻浏览器一定会
// 重算 hover，于是摘掉 is-scrolling 与 is-hover，交还给原生 `:hover`。
//
// 各组件里对应的写法是：
//   html:not(.is-scrolling) .foo:hover,
//   .foo.is-hover { ... }
// 两条规则必须完全一致，换手时才不会闪。
export const SCROLL_CLASS = 'is-scrolling'
export const HOVER_CLASS = 'is-hover'

// 唯一一份「哪些东西会浮起」的名单。新增可浮起的行/卡片时，把它加进来，
// 并在组件里补上上面那两条并列规则。
export const HOVER_TARGETS = [
  '.ac', // 文章卡片
  '.hit', // 资料库搜索结果行
  '.board-card', // 板块卡片
  '.doc-row', // 板块内文档行
  '.rail-row', // 文章页右侧栏条目
  '.hot-row', // 热门榜单行
  '.nt__item', // 通知条目
  '.hr__link', // 首页热门排行条目
  '.dt-board', // 详情页底部板块入口
].join(',')

export function installScrollHoverGuard(): () => void {
  const root = document.documentElement
  let scrolling = false
  let pointerX = -1
  let pointerY = -1
  let hovered: Element | null = null
  let frame = 0

  function clearHover() {
    if (!hovered) {
      return
    }
    hovered.classList.remove(HOVER_CLASS)
    hovered = null
  }

  // 一次 hit test：光标底下现在是哪一个可浮起元素。
  function paint() {
    frame = 0
    if (!scrolling || pointerX < 0 || pointerY < 0) {
      return
    }
    const under = document.elementFromPoint(pointerX, pointerY)
    const next = under ? under.closest(HOVER_TARGETS) : null
    if (next === hovered) {
      return
    }
    clearHover()
    if (next) {
      next.classList.add(HOVER_CLASS)
      hovered = next
    }
  }

  // 滚动可能一帧到几十帧，hit test 每帧最多一次就够。
  function schedule() {
    if (!frame) {
      frame = requestAnimationFrame(paint)
    }
  }

  function onScroll() {
    if (!scrolling) {
      scrolling = true
      root.classList.add(SCROLL_CLASS)
    }
    schedule()
  }

  // 指针一动，原生 hover 就准了：撤掉手动接管。
  function release() {
    if (frame) {
      cancelAnimationFrame(frame)
      frame = 0
    }
    clearHover()
    if (scrolling) {
      scrolling = false
      root.classList.remove(SCROLL_CLASS)
    }
  }

  function onPointerMove(e: PointerEvent) {
    pointerX = e.clientX
    pointerY = e.clientY
    release()
  }

  function onPointerDown(e: PointerEvent) {
    pointerX = e.clientX
    pointerY = e.clientY
    release()
  }

  // 触摸没有可用的悬停坐标：直接撤掉接管，顺带把旧坐标作废，
  // 免得下一次滚动拿手指按下的位置去乱猜。
  function onTouchStart() {
    pointerX = -1
    pointerY = -1
    release()
  }

  // capture: true —— 内层滚动容器的 scroll 不会冒泡到 window。
  window.addEventListener('scroll', onScroll, { capture: true, passive: true })
  window.addEventListener('pointermove', onPointerMove, { passive: true })
  window.addEventListener('pointerdown', onPointerDown, { passive: true })
  window.addEventListener('touchstart', onTouchStart, { passive: true })

  return () => {
    window.removeEventListener('scroll', onScroll, { capture: true })
    window.removeEventListener('pointermove', onPointerMove)
    window.removeEventListener('pointerdown', onPointerDown)
    window.removeEventListener('touchstart', onTouchStart)
    if (frame) {
      cancelAnimationFrame(frame)
      frame = 0
    }
    clearHover()
    root.classList.remove(SCROLL_CLASS)
  }
}
