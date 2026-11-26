<template>
  <!-- 斗地主邀请弹层。外观与台球同一份组件，只有标题、说明与去处不同。
       只弹最前面那一条：一个人同时收到两条邀请时，先把一条处理完，
       下一条再接着弹，而不是叠两张卡盖住半屏。 -->
  <GameInviteDialog
    v-if="current"
    kicker="斗地主邀请"
    desc="邀请你打一局斗地主"
    accept-label="接受，进牌桌"
    :nickname="current.from.nickname || '有人'"
    :avatar="current.from.avatar"
    :code="current.code"
    :remain="left(current)"
    :acting="acting"
    @accept="onAccept(current)"
    @decline="onDecline(current)"
    @later="onLater(current)"
  />
</template>

<script setup lang="ts">
// 斗地主的邀请弹层。
//
// 两条到达路径都要有：
//   - 实时推送 ddz_invite（用户在别的页面时也能立刻弹出来）；
//   - 每 20 秒拉一次 pending（推送只在全局 WS 连着时有效，而牌桌页走的是
//     裸路由，那条连接不一定在）。
// 接受之后直接跳牌桌页：服务端已经把座位占好了，WS 连上去就是坐在那儿。
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import GameInviteDialog from '@/components/game/GameInviteDialog.vue'
import {
  acceptDdzInvite,
  declineDdzInvite,
  listPendingDdzInvites,
  type DdzPendingInvite,
} from '@/api/ddz'
import { onFrame, onReconnect } from '@/utils/ws'
import { getToken } from '@/utils/auth'

// Tracked 是带本地截止时刻的邀请：协议里的 expires_in 只在到手那一刻准。
type Tracked = DdzPendingInvite & { expires_at: number }

const router = useRouter()
const items = ref<Tracked[]>([])
// acting 标记正在处理哪一边，两个按钮一起锁住，避免连点拿到 404。
const acting = ref<'' | 'accept' | 'decline'>('')
let timer: ReturnType<typeof setInterval> | null = null
let clock: ReturnType<typeof setInterval> | null = null
const now = ref(Date.now())

// current 是当前要弹的那一条。排队按到达顺序，处理完自然轮到下一条。
const current = computed<Tracked | null>(() => {
  if (items.value.length === 0) {
    return null
  }
  return items.value[0]
})

// upsert 收一条邀请，重复的不再插一遍（推送与轮询可能同时到）。
function upsert(invite: DdzPendingInvite) {
  const exists = items.value.some((item) => item.invite_id === invite.invite_id)
  if (exists) {
    return
  }
  items.value = [...items.value, { ...invite, expires_at: Date.now() + invite.expires_in * 1000 }]
}

// drop 把一条从列表里摘掉。
function drop(inviteId: string) {
  items.value = items.value.filter((item) => item.invite_id !== inviteId)
}

// refresh 拉一次待接受邀请。已经过期的顺手清掉。
async function refresh() {
  // 没登录就别拉：这一发只会拿到 401，而拦截器对游客的 401 会弹一句
  // 「请先登录」。登录页上这句话每 20 秒冒出来一次，像在催人。
  if (!getToken()) {
    items.value = []
    return
  }
  try {
    const list = await listPendingDdzInvites()
    const alive: Tracked[] = []
    for (const invite of list) {
      const known = items.value.find((item) => item.invite_id === invite.invite_id)
      if (known) {
        alive.push(known)
        continue
      }
      alive.push({ ...invite, expires_at: Date.now() + invite.expires_in * 1000 })
    }
    items.value = alive
  } catch {
    // 拉不到就保持现状：卡片自己会按时失效，不需要额外报错。
  }
}

// left 返回还剩几秒，用来渲染倒计时。
function left(item: Tracked): number {
  return Math.max(0, Math.ceil((item.expires_at - now.value) / 1000))
}

// onAccept 接受邀请并进桌。失败时把这条摘掉：
// 「人满 / 已失效」的说明由拦截器弹，留着卡片只会诱导再点一次。
async function onAccept(item: Tracked) {
  if (acting.value !== '') {
    return
  }
  acting.value = 'accept'
  try {
    const result = await acceptDdzInvite(item.invite_id)
    drop(item.invite_id)
    void router.push({ path: '/ddz/table/' + result.table_id, query: { code: result.code } })
  } catch {
    drop(item.invite_id)
  } finally {
    acting.value = ''
  }
}

// onDecline 拒绝：先在界面上收起，再通知服务端。
async function onDecline(item: Tracked) {
  if (acting.value !== '') {
    return
  }
  acting.value = 'decline'
  drop(item.invite_id)
  try {
    await declineDdzInvite(item.invite_id)
  } catch {
    // 拒绝失败无所谓：邀请会自然过期。
  } finally {
    acting.value = ''
  }
}

// onLater 先放一放：本地收起，不通知服务端。
// 邀请 60 秒后自然过期，发起人那边仍会看到「等待中」直到超时。
function onLater(item: Tracked) {
  drop(item.invite_id)
}

let offFrame: (() => void) | null = null
let offCancel: (() => void) | null = null
let offReconnect: (() => void) | null = null

onMounted(() => {
  void refresh()

  // 回调拿到的是帧里的 data 本身（见 utils/ws.ts 的 FrameHandler）。
  offFrame = onFrame('ddz_invite', (data) => {
    upsert(data as DdzPendingInvite)
  })
  // 别人撤回之后把自己的卡片收掉，别让它挂到超时。
  offCancel = onFrame('ddz_invite_cancelled', (data) => {
    const payload = data as { invite_id?: string }
    if (payload.invite_id) {
      drop(payload.invite_id)
    }
  })
  offReconnect = onReconnect(() => {
    void refresh()
  })

  timer = setInterval(() => {
    void refresh()
  }, 20000)

  // 倒计时每秒刷一次；过期的直接摘掉。
  clock = setInterval(() => {
    now.value = Date.now()
    const alive = items.value.filter((item) => item.expires_at > now.value)
    if (alive.length !== items.value.length) {
      items.value = alive
    }
  }, 1000)
})

onBeforeUnmount(() => {
  offFrame?.()
  offCancel?.()
  offReconnect?.()
  if (timer) {
    clearInterval(timer)
    timer = null
  }
  if (clock) {
    clearInterval(clock)
    clock = null
  }
})
</script>
