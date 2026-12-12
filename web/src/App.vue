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

  <!-- 公告弹窗挂在根上：进来的人可能落在登录页、注册页（这两页不套 Layout），
       而「先看清这里的规矩」正是注册之前该做的事。
       拉取与「要不要弹」由 store 判：这个账号一小时内点过「知道了」就不再自动弹，
       想再看随时点顶栏的喇叭图标。 -->
  <AnnouncementDialog />
</template>

<script setup lang="ts">
import { computed, onMounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import InviteRequest from '@/components/pool/InviteRequest.vue'
import DdzInviteToast from '@/components/ddz/DdzInviteToast.vue'
import AnnouncementDialog from '@/components/AnnouncementDialog.vue'
import { useAnnouncementStore } from '@/store/modules/announcement'
import { useUserStore } from '@/store/modules/user'

const route = useRoute()
const announcement = useAnnouncementStore()
const user = useUserStore()

// 进站拉一次公告。放在根组件而不是首页：
// 直接打开 /login、/register、分享出来的文章链接都能看到，不必非要先走到列表页。
// 要不要弹由 store 判断：这个账号一小时内点过「知道了」就安静，否则弹。
onMounted(() => {
  void announcement.maybeShow()
})

// 登录成功（含注册后自动登录）重拉一次公告：
// 管理员可能在你登录前刚改过它，手上那份旧数据不该继续用。
//
// 只重新拉，不强制弹：点过「知道了」的账号在一小时内刷新、重登都不该再被拦一次。
// 换了账号则照弹——免打扰记录是按账号存的。
watch(
  () => user.token,
  (token, previous) => {
    if (token && !previous) {
      void announcement.maybeShow(true)
    }
  },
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
