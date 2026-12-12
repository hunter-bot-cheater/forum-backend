// 滚动时把「跟随鼠标」的视觉状态整体停掉。
//
// 起因：鼠标不动、只滚滚轮时，卡片会一直保持上一次的浮起/高亮，
// 而光标其实已经落到别的卡片上。
//
// 原因是浏览器把滚动放在合成线程上做，主线程不参与，也就不会重新判断
// 「光标下面是哪个元素」——`:hover` 于是停在滚动前的那一张上。
// 这不是某个组件写错了，全站所有 :hover 都有同样的问题（只是浮起最扎眼）。
//
// 这里不做逐像素 hit test（那要在每个组件里记鼠标坐标），只做一件更简单的事：
// 一滚动就给 <html> 挂上 is-scrolling，让那些「会动、会亮」的 :hover 规则失效；
// 等鼠标真的动了一下再摘掉——那一刻浏览器才会自己重算 hover，落点也就对了。
// 结果是滚动过程中界面是安静的，而不是亮错一张。
const CLASS = 'is-scrolling'

export function installScrollHoverGuard(): () => void {
  const root = document.documentElement
  let active = false

  function onScroll() {
    if (active) {
      return
    }
    active = true
    root.classList.add(CLASS)
  }

  // release 只在「真的有新的指针输入」时调用：移动、按下、触摸。
  // 不能在 scroll 结束时自动摘——那时 :hover 还是旧的，摘了就等于让亮错的那张回来。
  function release() {
    if (!active) {
      return
    }
    active = false
    root.classList.remove(CLASS)
  }

  // capture: true —— 内层滚动容器的 scroll 不会冒泡到 window。
  window.addEventListener('scroll', onScroll, { capture: true, passive: true })
  window.addEventListener('pointermove', release, { passive: true })
  // 按下也要放开：滚完直接用触控板点一下（没有移动过程）时，
  // 不放开的话这一下点击之后 hover 还是灰的。
  window.addEventListener('pointerdown', release, { passive: true })
  // 触摸屏与键盘翻页都没有 pointermove：不兜住的话 class 会一直挂着，
  // hover 从此再也不亮（手机上无所谓，接了鼠标的平板会中招）。
  window.addEventListener('touchstart', release, { passive: true })
  window.addEventListener('keydown', release)

  return () => {
    window.removeEventListener('scroll', onScroll, { capture: true })
    window.removeEventListener('pointermove', release)
    window.removeEventListener('pointerdown', release)
    window.removeEventListener('touchstart', release)
    window.removeEventListener('keydown', release)
    root.classList.remove(CLASS)
  }
}
