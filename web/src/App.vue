<template>
  <!-- 同一个路由换参数时要重建页面，否则组件会被复用：「再约一局」跳到新的一局，
       路由还是 /pool/match/:id，Vue 会认为是同一个页面、只更新 props，
       而球台、WebSocket、读秒全都在挂载时一次性建好，结果人停在新局的地址上、
       画面还是上一局的结算卡。

       只对这两个全屏页加 key（对局与回放）：其它页面的查询参数是给页面自己
       响应式处理的，一律重建反而会丢状态。 -->
  <router-view v-slot="{ Component }">
    <component :is="Component" :key="routeKey" />
  </router-view>

  <!-- 邀请弹层挂在根上，不挂在 Layout 里。
       对局页与回放页走的是裸路由（不套 Layout，否则球台会被侧栏挤窄），
       挂在 Layout 里的结果是：正在打球时收到邀请，弹层根本不存在，
       用户既看不到也拒绝不了，邀请就这么挂到 60 秒过期。
       这两个页面自己的 onMounted 已经补过 pool.initWS()，推送进得来，
       缺的只是这一层渲染。 -->
  <InviteRequest />
  <!-- 斗地主的邀请卡片同样是全局的：邀请到达时用户可能在任何页面，
       包括不套 Layout 的牌桌与回放页。 -->
  <DdzInviteToast />

  <!-- 公告弹窗挂在根上：进来的人可能落在分享出来的文章链接、板块页，
       这些页面不套 Layout，挂在首页里就弹不出来。
       但登录页与注册页不弹：还没进站就先拦一层公告，是注册流程里最多余的一步。
       「要不要弹」由下面这段 watch 判：已登录、不在登录注册页、这个账号一小时内
       没点过「知道了」。想再看随时点顶栏的喇叭图标。 -->
  <AnnouncementDialog />

  <!-- 发版提示挂在根上：任何一页都可能是「发版前就开着的那一页」。
       没有它的话，新功能上线后用户看到的还是旧界面，只会觉得「没生效」。 -->
  <UpdateNotice />
</template>

<script setup lang="ts">
import { computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import InviteRequest from '@/components/pool/InviteRequest.vue'
import DdzInviteToast from '@/components/ddz/DdzInviteToast.vue'
import AnnouncementDialog from '@/components/AnnouncementDialog.vue'
import UpdateNotice from '@/components/UpdateNotice.vue'
import { useAnnouncementStore } from '@/store/modules/announcement'
import { useUserStore } from '@/store/modules/user'
import { AUTH_ROUTE_NAMES, shouldAutoShowAnnouncement } from '@/utils/announcementGate'

const route = useRoute()
const announcement = useAnnouncementStore()
const user = useUserStore()

// 登录页与注册页不弹公告：人还没进站，先挡一层公告是注册流程里最没用的一步，
// 而且这两页本来就不套 Layout，弹出来还会盖住表单。
// 判断本身在 utils/announcementGate.ts，那边有单测。
function shouldAutoShow(): boolean {
  return shouldAutoShowAnnouncement({ token: user.token, routeName: route.name })
}

// 三个时机都要照顾到，所以看的是「token + 当前路由」这一对值：
//
//  1. 已登录用户刷新/直接打开任意页面 → immediate 这一次；
//  2. 刚登录成功 → token 从空变成有值，但那一刻路由可能还在 /login，
//     等 router 跳完、name 变了再弹；
//  3. 换了账号登录 → token 变了，免打扰是按账号存的，新号该重新弹。
//
// 退出登录（token 变空）不弹。
watch(
  () => ({ token: user.token, name: route.name }),
  (cur, prev) => {
    if (!shouldAutoShow()) {
      return
    }
    const switchedAccount = cur.token !== prev?.token
    const leftAuthPage = prev !== undefined && AUTH_ROUTE_NAMES.has(String(prev.name))
    // 名字从空变成有值，说明首条路由刚落定，这一次也算「进站」。
    const routeJustResolved = prev === undefined || prev.name === undefined
    if (routeJustResolved || switchedAccount || leftAuthPage) {
      void announcement.maybeShow(true)
    }
  },
  { immediate: true },
)

// routeKey 只在「同一条路由、不同参数」有意义的那几页给出值。
// 其它页面返回 undefined，等同不加 key，保持原来的复用行为。
const routeKey = computed(() => {
  if (route.name === 'PoolMatch' || route.name === 'PoolReplay') {
    return route.fullPath
  }
  // 斗地主「再来一局」仍然停在同一张桌上，但换桌（从链接进另一桌）
  // 会换 :id 而沿用同一个组件——不重建的话连接还指着上一桌的牌。
  if (route.name === 'DdzTable') {
    return route.fullPath
  }
  return undefined
})
</script>
