<template>
  <!-- 邀请面板：在线的人一列，点一行就发一条邀请。
       盖在牌桌/大厅上而不是跳页：等人开局时最需要它，跳走再回来位置就变了。 -->
  <div class="dis-backdrop" @click.self="emit('close')">
    <div class="dis" role="dialog" aria-label="邀请在线玩家">
      <header class="dis__head">
        <h3 class="dis__title">邀请一个人</h3>
        <button class="dis__close" type="button" aria-label="关闭" @click="emit('close')">×</button>
      </header>

      <div class="dis__list">
        <p v-if="loading && list.length === 0" class="dis__empty">正在拉在线名单…</p>
        <p v-else-if="list.length === 0" class="dis__empty">
          现在没有别人在线，把房号 {{ code }} 发给朋友也行。
        </p>
        <button
          v-for="user in list"
          :key="user.user_id"
          class="dis__row"
          type="button"
          :disabled="invited.includes(user.user_id) || sending === user.user_id"
          @click="onInvite(user)"
        >
          <img v-if="user.avatar" class="dis__avatar" :src="user.avatar" alt="" />
          <span v-else class="dis__avatar dis__avatar--text">{{ initial(user.nickname) }}</span>
          <span class="dis__name">{{ user.nickname || '玩家 ' + user.user_id }}</span>
          <span class="dis__act">
            {{ invited.includes(user.user_id) ? '已邀请' : sending === user.user_id ? '发送中…' : '邀请' }}
          </span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
// 在线邀请面板。牌桌的「邀请」按钮与大厅的「邀请」都复用它。
//
// 内部只做三件事：拉一次在线名单、发邀请、把已发过的行标成「已邀请」。
// 真正的 409（对方已有邀请 / 互相邀请）交给请求拦截器弹说明，
// 这里不重复判断——判断一遍就要把后端那套文案再抄一遍。
import { onMounted, ref } from 'vue'
import { createDdzInvite, listDdzOnline, type DdzOnlineUser } from '@/api/ddz'

const props = defineProps<{ tableId: number; code: string }>()
const emit = defineEmits<{ close: [] }>()

const list = ref<DdzOnlineUser[]>([])
const loading = ref(true)
const invited = ref<number[]>([])
const sending = ref(0)

// initial 取昵称首字符做头像占位，与列表其它位置一致。
function initial(name: string): string {
  return (name || '?').slice(0, 1)
}

onMounted(async () => {
  try {
    list.value = await listDdzOnline()
  } catch {
    // 拉不到就按「没有人」渲染：面板里已经写了「把房号发给他也行」。
  } finally {
    loading.value = false
  }
})

async function onInvite(user: DdzOnlineUser) {
  if (sending.value !== 0 || invited.value.includes(user.user_id)) {
    return
  }
  sending.value = user.user_id
  try {
    await createDdzInvite(user.user_id, props.tableId)
    invited.value = [...invited.value, user.user_id]
  } catch {
    // 失败的说明由拦截器弹（对方不在线、你已有一条待接受邀请等）。
  } finally {
    sending.value = 0
  }
}
</script>

<style scoped>
.dis-backdrop {
  position: fixed;
  inset: 0;
  z-index: 20;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
  background: rgba(2, 14, 11, 0.66);
}

.dis {
  display: flex;
  flex-direction: column;
  width: min(340px, 100%);
  max-height: min(70vh, 460px);
  padding: 14px 16px 12px;
  border: 1px solid rgba(255, 214, 143, 0.3);
  border-radius: 14px;
  background: linear-gradient(180deg, #0d4032 0%, #082a21 100%);
  color: #f4f1e6;
}

.dis__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.dis__title {
  font-size: 16px;
  font-weight: 600;
}

.dis__close {
  width: 30px;
  height: 30px;
  border: none;
  background: transparent;
  color: rgba(244, 241, 230, 0.7);
  font-size: 22px;
  line-height: 1;
  cursor: pointer;
}

.dis__list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 10px;
  overflow-y: auto;
}

.dis__empty {
  padding: 18px 4px;
  color: rgba(244, 241, 230, 0.6);
  font-size: 13px;
  text-align: center;
}

.dis__row {
  display: flex;
  flex: none;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.04);
  color: inherit;
  text-align: left;
  cursor: pointer;
}

.dis__row:hover:not(:disabled) {
  border-color: rgba(255, 214, 143, 0.5);
}

.dis__row:disabled {
  opacity: 0.6;
  cursor: default;
}

.dis__avatar {
  width: 30px;
  height: 30px;
  flex: none;
  border-radius: 50%;
  object-fit: cover;
  background: rgba(255, 255, 255, 0.12);
}

.dis__avatar--text {
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 14px;
}

.dis__name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  font-size: 14px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dis__act {
  flex: none;
  padding: 4px 12px;
  border-radius: 999px;
  background: #ffd67a;
  color: #4a2d00;
  font-size: 13px;
  font-weight: 600;
}
</style>
