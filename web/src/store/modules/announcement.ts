import { defineStore } from 'pinia'
import { shallowRef, ref } from 'vue'
import { getAnnouncement, type Announcement } from '@/api/announcement'
import { getToken } from '@/utils/auth'

// 点过「知道了」之后的一小时免打扰。
//
// 太短（十分钟）意味着边看文章边被反复打断；太长（一天）又会让
// 「公告刚改过」这件事没人知道。一小时是「这趟看完了，下次再说」的量级。
export const SNOOZE_MS = 60 * 60 * 1000
// 记录键带版本号：以后要改结构直接升到 v2，旧记录自然失效，不用写迁移。
export const SNOOZE_KEY = 'announcement:snooze:v1'

// accountKey 是免打扰记录的归属人——「该账号 1 小时内不再弹」里的那个账号。
//
// 用 access token 里的 user_id，而不是 user store 的 userId：进站那一刻
// store 的 profile 还是空的（要等 /users/me 回来），按它算只会得到 0，
// 「刷新后 1 小时内不弹」就永远对不上号。token 是同步就有的，且同一个账号
// 换多少个 access token 都是同一个 id。读不出来就退化成 anon——后果只是
// 同一浏览器上的账号共用一条记录，不是功能坏掉。
function accountKey(): string {
  const token = getToken()
  if (!token) {
    return 'anon'
  }
  const id = userIdOf(token)
  return id ? 'u' + String(id) : 'anon'
}

function userIdOf(token: string): number {
  const payload = token.split('.')[1]
  if (!payload) {
    return 0
  }
  try {
    // JWT 是 base64url：换回标准字母表并补齐 '=' 的个数，atob 才肯认。
    const base64 = payload.replace(/-/g, '+').replace(/_/g, '/')
    const padded = base64 + '='.repeat((4 - (base64.length % 4)) % 4)
    const claims = JSON.parse(atob(padded)) as { user_id?: unknown }
    return typeof claims.user_id === 'number' ? claims.user_id : 0
  } catch {
    return 0
  }
}

// readSnooze 读记录。localStorage 会抛（无痕模式下的配额限制、被策略禁用），
// 这里一律当成「没有记录」，退回「这一趟关过就不弹」的内存版本。
function readSnooze(): { who: string; until: number } | null {
  try {
    const raw = localStorage.getItem(SNOOZE_KEY)
    if (!raw) {
      return null
    }
    const parsed = JSON.parse(raw) as { who?: unknown; until?: unknown }
    if (typeof parsed.who !== 'string' || typeof parsed.until !== 'number') {
      return null
    }
    return { who: parsed.who, until: parsed.until }
  } catch {
    return null
  }
}

function snooze(): void {
  try {
    localStorage.setItem(
      SNOOZE_KEY,
      JSON.stringify({ who: accountKey(), until: Date.now() + SNOOZE_MS }),
    )
  } catch {
    // 存不下就只靠内存里的 dismissed：刷新之后会再弹一次，但没有别的办法。
  }
}

// isSnoozed 判断当前账号是否还在免打扰期内。
// 换了账号（who 不同）不算——新登录的人本来就该看到公告。
function isSnoozed(): boolean {
  const record = readSnooze()
  if (!record) {
    return false
  }
  return record.who === accountKey() && record.until > Date.now()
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
  // dismissed 记「这一趟已经关过一次」。
  //
  // 它是 snooze 的内存兜底：localStorage 不可用时，至少同一趟不会再弹。
  // 不参与跨刷新的判断——那件事交给带时间戳的 snooze 记录。
  const dismissed = ref(false)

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

  // maybeShow 是「进站自动弹」。
  //
  // 两道闸：这个账号还在免打扰期 → 不弹；这一趟已经关过 → 不弹。
  // refresh=true 给登录成功用：重拉一次数据（管理员可能在你登录前刚改过公告），
  // 但它不再绕过免打扰——「点了知道了，一小时内刷新、重登都别再弹」是用户定的规矩。
  async function maybeShow(refresh = false) {
    if (isSnoozed()) {
      return
    }
    if (dismissed.value) {
      if (!refresh) {
        return
      }
      dismissed.value = false
    }
    const data = await fetch(refresh)
    if (data) {
      visible.value = true
    }
  }

  // open 是点图标手动打开：手动要看的愿望优先于免打扰，先保证数据在手上再开窗。
  // 返回当前公告（没有则 null），由调用方决定要不要提示「还没发公告」——
  // 点了没反应是最难排查的一种交互。
  async function open() {
    const data = await fetch()
    if (data) {
      dismissed.value = false
      visible.value = true
    }
    return data
  }

  // close 关弹窗，并开始一小时的免打扰。
  // 点叉号也走这里：两种关法在「我不想现在看」这一点上没有区别。
  function close() {
    visible.value = false
    dismissed.value = true
    snooze()
  }

  return {
    current,
    loaded,
    loading,
    visible,
    fetch,
    maybeShow,
    open,
    close,
  }
})
