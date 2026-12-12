import { defineStore } from 'pinia'
import { shallowRef, ref } from 'vue'
import { getAnnouncement, type Announcement } from '@/api/announcement'

// 公告的全局状态：当前那份 + 弹窗开关。
//
// 与其它 store 不同，它没有 onLogout 清理：公告是给所有访客看的公开内容，
// 跟是谁登录着没有关系，退出登录后还该能再打开看一遍。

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
  // 故意只放在内存里，不写 localStorage：每次打开或刷新页面、每次登录成功
  // 都算一趟新的到访，公告就再弹一次——这正是「点进来的人都能立刻看到」的意思。
  // 存进本地存储的话，看过一次之后换个人登录、或者隔天再来都看不到，
  // 而公告恰恰是写给「刚进来、还不知道这里怎么用」的人。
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

  // maybeShow 是「进站自动弹」：这一趟还没关过就弹。
  //
  // force=true 给登录成功用：登录页上可能刚关过一次公告，
  // 但「登录进来」是一次新的到访，应该再弹一次；同时重拉一次数据，
  // 免得登录前缓存到的是管理员刚改掉的旧版。
  async function maybeShow(force = false) {
    if (dismissed.value && !force) {
      return
    }
    dismissed.value = false
    const data = await fetch(force)
    if (data) {
      visible.value = true
    }
  }

  // open 是点图标手动打开：先保证数据在手上，再开弹窗。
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

  // close 关弹窗，并记下「这一趟看过了」。
  // 只影响本次页面生命周期：刷新、重开、重新登录都会重新弹。
  function close() {
    visible.value = false
    dismissed.value = true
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
