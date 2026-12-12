import { defineStore } from 'pinia'
import { computed, shallowRef, ref } from 'vue'
import { getAnnouncement, type Announcement } from '@/api/announcement'

// 公告的全局状态：当前那份 + 弹窗开关。
//
// 与其它 store 不同，它没有 onLogout 清理：公告是给所有访客看的公开内容，
// 跟是谁登录着没有关系，退出登录后还该能再打开看一遍。

// SEEN_KEY 记「这个浏览器看过哪一版公告」。
//
// 只在 localStorage 里存一个版本号，不存内容：内容以服务端为准，
// 本地存一份就有两份真相，管理员改了公告而本地还拿着旧文案的情况迟早发生。
const SEEN_KEY = 'announcement:seen:v1'

// readSeen 读本地记录，读不出来一律按 0 处理。
// localStorage 在隐私模式、被禁用、配额满时都会抛异常，
// 这里吞掉：大不了每次进站都弹一次，不该让首页因为读存储失败而白屏。
function readSeen(): number {
  try {
    const raw = window.localStorage.getItem(SEEN_KEY)
    if (!raw) {
      return 0
    }
    const n = Number(raw)
    return Number.isFinite(n) ? n : 0
  } catch {
    return 0
  }
}

function writeSeen(version: number): void {
  try {
    window.localStorage.setItem(SEEN_KEY, String(version))
  } catch {
    // 写不进去的后果只是「下次进来还会弹」，可以接受。
  }
}

export const useAnnouncementStore = defineStore('announcement', () => {
  // shallowRef 而不是 ref：Announcement 是纯展示数据，没人会去改它的字段，
  // 交给 Vue 递归做响应式只是白白多一层 Proxy。
  const current = shallowRef<Announcement | null>(null)
  // loaded 表示「拉过一次且成功了」。
  // 失败时保持 false，顶栏图标再点会重试；用 null 判断的话
  // 「还没有公告」和「没拉成功」会混成同一种状态。
  const loaded = ref(false)
  const loading = ref(false)
  // visible 是弹窗开关。进站自动弹与点图标手动打开都走它。
  const visible = ref(false)
  // seen 是本地记录的版本，close() 之后更新，用来控制「这次要不要自动弹」。
  const seen = ref(readSeen())

  // hasUnseen 决定顶栏图标上要不要点一个小红点。
  // 只有「有公告」且「这一版没看过」时为真。
  const hasUnseen = computed(() => {
    if (!current.value) {
      return false
    }
    return current.value.version > seen.value
  })

  // fetch 拉当前公告。force=false 时已有数据就不重复请求。
  //
  // 失败不抛给调用方：公告拉不到只影响「弹窗弹不出来」，
  // 不该让首页的其它请求跟着显示错误。
  async function fetch(force = false) {
    if (loading.value) {
      return current.value
    }
    if (loaded.value && !force) {
      return current.value
    }
    loading.value = true
    try {
      current.value = await getAnnouncement()
      loaded.value = true
      return current.value
    } catch {
      return null
    } finally {
      loading.value = false
    }
  }

  // maybeShow 是「进站自动弹」：还没看过这一版才弹。
  // 看过之后刷新页面不会反复打扰，要看可以点顶栏图标。
  async function maybeShow() {
    const data = await fetch()
    if (data && data.version > readSeen()) {
      visible.value = true
    }
  }

  // open 是点图标手动打开：先保证数据在手上，再开弹窗。
  async function open() {
    const data = await fetch()
    if (data) {
      visible.value = true
    }
  }

  // close 关弹窗并记下「这一版看过了」。
  //
  // 用当前版本号而不是时间戳：关掉的是哪一版就记哪一版，
  // 万一关弹窗的这一刻管理员刚好发了新版，下次进来还会弹（正确）。
  function close() {
    visible.value = false
    if (current.value) {
      seen.value = current.value.version
      writeSeen(current.value.version)
    }
  }

  return {
    current,
    loaded,
    loading,
    visible,
    hasUnseen,
    fetch,
    maybeShow,
    open,
    close,
  }
})
