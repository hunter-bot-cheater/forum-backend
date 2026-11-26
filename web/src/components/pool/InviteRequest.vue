<template>
  <!-- 邀请弹层。挂在布局里，任何页面收到 pool_invite 都会弹出来。
       不做成路由跳转：把用户从正在读的文章上踢走，只为了问一句「打一局吗」，
       被拒之后还得自己找回来，代价太高。
       外观与斗地主共用 GameInviteDialog，只有标题、说明与接受按钮的字不同。 -->
  <GameInviteDialog
    v-if="current"
    kicker="对局邀请"
    desc="邀请你打一局中式八球"
    accept-label="接受，进房间"
    :nickname="current.from.nickname || '有人'"
    :avatar="current.from.avatar"
    :code="current.room_code"
    :remain="remain"
    :acting="acting"
    @accept="onAccept"
    @decline="onDecline"
    @later="onLater"
  />
</template>

<script setup lang="ts">
// 全局邀请弹层。
//
// 三件事：展示当前该处理的邀请、把「对方接受了」变成一次跳转、把一次性提示弹出来。
// 放在布局里而不是大厅页：邀请到达时用户可能在任何页面，弹层必须到处都在。
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import GameInviteDialog from '@/components/game/GameInviteDialog.vue'
import { usePoolStore } from '@/store/modules/pool'

const router = useRouter()
const pool = usePoolStore()

// current 是当前展示的邀请。用 store 的 computed 而不是本地再存一份：
// 接受一条之后会立刻轮到下一条，本地副本要额外做同步，很容易漏。
const current = computed(() => pool.incoming)

// acting 标记正在处理哪一边。用它而不是一个布尔量：
// 拒绝时按钮要立刻显示「已拒绝」，用户才知道这一下点中了，
// 否则请求往返的几百毫秒里卡片一动不动，看起来就是「点不动」。
// 同时它把两个按钮都锁住，连点两次的第二次会拿到 404（邀请已被标成 declined），
// 拦截器再弹一条红条，反而像出了错。
const acting = ref<'' | 'accept' | 'decline'>('')
const remain = ref(0)

let timer: ReturnType<typeof setInterval> | null = null

// startCountdown 起一支 1Hz 的表，每次按本地截止时刻重算剩余秒数。
//
// 不逐秒减：轮到排队的第二条邀请时，它入队已经过去十几秒了，
// 用推送时刻的 expires_in 重新起表会显示「还剩 55 秒」，而服务端那边已经过期。
function startCountdown() {
  stopCountdown()
  tick()
  if (!current.value) {
    return
  }
  timer = setInterval(tick, 1000)
}

// tick 重算剩余秒数，走到 0 就把这条本地收起。
function tick() {
  const invite = current.value
  if (!invite) {
    stopCountdown()
    remain.value = 0
    return
  }
  const left = Math.max(0, Math.ceil((invite.expires_at - Date.now()) / 1000))
  remain.value = left
  if (left === 0) {
    stopCountdown()
    // 到点就本地收起。服务端此时也已经把它标成过期，
    // 继续留在页面上只会诱使用户点一个必然失败的按钮。
    pool.dismiss(invite.invite_id)
  }
}

function stopCountdown() {
  if (timer) {
    clearInterval(timer)
    timer = null
  }
}

// 邀请换成另一条时重新起表。immediate 让首条到达时也能起上。
watch(
  () => current.value?.invite_id,
  () => {
    if (!current.value) {
      stopCountdown()
      return
    }
    startCountdown()
  },
  { immediate: true },
)

// 对方接受了我的邀请：把人带回大厅，也就是他自己的房间。
//
// 大厅现在就是房间页：进去之后对面已经坐着刚才那个人，房号还是那串数字。
// 用 replace 而不是 push，是为了不把「等待卡」留在历史里——
// 那条邀请已经被接受，退回去看到它只会让人以为又发了一次。
watch(
  () => pool.acceptedRoom,
  (room) => {
    if (!room) {
      return
    }
    pool.acceptedRoom = null
    void router.replace('/pool')
  },
)

// 双方都点了「再约一局」：新局已经开起来，两边同时跳到球台上。
//
// 这里用 match 页而不是 /pool：新局是直接从 playing 开始的，中间没有房间页，
// 跳到大厅只会看到一个和这一局无关的空房间。
watch(
  () => pool.rematchStarted,
  (started) => {
    if (!started) {
      return
    }
    pool.rematchStarted = null
    void router.replace('/pool/match/' + String(started.match_id))
  },
)

// 一次性提示（对方拒绝等）。
watch(
  () => pool.notice,
  () => {
    const text = pool.takeNotice()
    if (text) {
      ElMessage.info(text)
    }
  },
)

// accept 接受邀请：成功后回大厅，也就是那间「已经有对手」的房间。
// 失败交给 request 拦截器弹提示，这里只负责把按钮解锁。
async function accept() {
  if (!current.value || acting.value !== '') {
    return
  }
  acting.value = 'accept'
  const inviteId = current.value.invite_id
  try {
    await pool.accept(inviteId)
    stopCountdown()
    await router.replace('/pool')
  } catch {
    // 不 dismiss：失败可能只是网络抖了一下（限流、超时），这条邀请还活着。
    // 一旦 dismiss 会把它记进 ignored，本会话再也不会弹出来，
    // 用户就只剩下「刷新页面」这一条路。留在原地可以直接再点一次，
    // 真的过期了由倒计时自己收起来。
  } finally {
    acting.value = ''
  }
}

async function onAccept() {
  await accept()
}

// decline 拒绝：通知服务端解散那个房间。
//
// 先把按钮切成「已拒绝」再发请求：卡片会在请求结束后被 store 摘掉，
// 但网络慢的时候这一步可能要等一两秒，中间没有任何反馈最容易被当成没点上。
function onDecline() {
  if (!current.value || acting.value !== '') {
    return
  }
  const inviteId = current.value.invite_id
  acting.value = 'decline'
  stopCountdown()
  void pool.decline(inviteId).finally(() => {
    acting.value = ''
  })
}

// onLater 先放一放：本地收起，不通知服务端。
// 邀请 60 秒后自然过期，用户可以继续读手上的文章。
function onLater() {
  if (!current.value) {
    return
  }
  stopCountdown()
  pool.dismiss(current.value.invite_id)
}

// ESC 等同「稍后再说」。弹层没有关闭按钮，有个键盘出口更贴近系统弹窗的习惯。
function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    onLater()
  }
}

window.addEventListener('keydown', onKeydown)

onBeforeUnmount(() => {
  stopCountdown()
  window.removeEventListener('keydown', onKeydown)
})
</script>
