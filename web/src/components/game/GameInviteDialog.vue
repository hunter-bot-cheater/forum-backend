<template>
  <!-- 对局邀请弹层。台球与斗地主共用这一份：
       两边都是「有人叫你打一局」，只有标题、说明与接受后的去处不一样。
       只做展示与按钮，接受/拒绝/稍后都由调用方发请求——
       组件里再存一份邀请状态，就会与页面的那份分叉。 -->
  <div v-if="nickname" class="gi" role="dialog" aria-modal="true" aria-labelledby="gi-title">
    <div class="gi__mask" @click="emit('later')"></div>

    <div class="gi__card">
      <div class="gi__accent" aria-hidden="true"></div>

      <p id="gi-title" class="gi__kicker">{{ kicker }}</p>

      <div class="gi__who">
        <el-avatar :size="52" :src="avatar || undefined" :style="{ backgroundColor: avatarColor(nickname) }">
          {{ initial }}
        </el-avatar>
        <div class="gi__meta">
          <span class="gi__name">{{ nickname }}</span>
          <span class="gi__desc">{{ desc }}</span>
        </div>
      </div>

      <dl class="gi__facts">
        <div class="gi__fact">
          <dt>房号</dt>
          <dd class="gi__code">{{ code }}</dd>
        </div>
        <div class="gi__fact">
          <dt>有效</dt>
          <!-- 倒计时由调用方按本地截止时刻算好再传进来：
               协议里的 expires_in 只是服务端发帧那一刻的值。 -->
          <dd>{{ remain }} 秒</dd>
        </div>
      </dl>

      <div class="gi__actions">
        <button class="gi__btn gi__btn--ghost" type="button" :disabled="acting !== ''" @click="emit('decline')">
          {{ acting === 'decline' ? '已拒绝' : '拒绝' }}
        </button>
        <button class="gi__btn gi__btn--primary" type="button" :disabled="acting !== ''" @click="emit('accept')">
          {{ acting === 'accept' ? '处理中…' : acceptLabel }}
        </button>
      </div>

      <button class="gi__later" type="button" @click="emit('later')">稍后再说</button>
    </div>
  </div>
</template>

<script setup lang="ts">
// 邀请弹层的外观与交互。两个游戏共用，因此颜色一律走全站变量，
// 不写死任何一方的桌布绿或台呢蓝。
import { computed } from 'vue'
import { avatarColor } from '@/utils/avatar'

const props = withDefaults(
  defineProps<{
    // kicker 是卡片顶部那行小字：对局邀请 / 斗地主邀请。
    kicker: string
    // desc 是「邀请你打一局……」那句。
    desc: string
    nickname: string
    avatar?: string
    code: string
    // remain 是还剩几秒，由调用方每秒重算。
    remain: number
    // acting 标记正在处理哪一边，两个按钮一起锁住。
    acting: '' | 'accept' | 'decline'
    // acceptLabel 是接受按钮上的字，两边的去处不一样。
    acceptLabel: string
  }>(),
  { avatar: '', acting: '' },
)

const emit = defineEmits<{
  (event: 'accept'): void
  (event: 'decline'): void
  (event: 'later'): void
}>()

// 头像只放一个字：昵称可能很长，字号一缩就看不清了。
const initial = computed(() => props.nickname.slice(0, 1))
</script>

<style scoped>
/* 固定铺满整屏，z-index 高于顶栏（100）但低于 Element Plus 的弹窗（2000+），
   这样对局中弹出的确认框不会被邀请卡盖住。 */
.gi {
  position: fixed;
  inset: 0;
  z-index: 1200;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
}

.gi__mask {
  position: absolute;
  inset: 0;
  background: rgba(9, 12, 18, 0.42);
  backdrop-filter: blur(2px);
}

.gi__card {
  position: relative;
  width: 100%;
  max-width: 320px;
  padding: 26px 22px 14px;
  overflow: hidden;
  background: var(--fs-surface);
  border-radius: 18px;
  box-shadow: 0 18px 50px rgba(9, 12, 18, 0.32);
  animation: gi-in 0.18s ease-out;
}

/* 顶部一条主色渐变：这张卡是打断性的，
   和站内其它白卡长得一样会让人以为是可以忽略的提示条。 */
.gi__accent {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  height: 3px;
  background: linear-gradient(90deg, var(--fs-primary), #7aa3ff);
}

.gi__kicker {
  margin: 0 0 16px;
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 2px;
  color: var(--fs-text-3);
}

.gi__who {
  display: flex;
  align-items: center;
  gap: 12px;
}

.gi__meta {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.gi__name {
  overflow: hidden;
  font-size: 16px;
  font-weight: 600;
  color: var(--fs-text-1);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.gi__desc {
  font-size: 13px;
  color: var(--fs-text-2);
}

.gi__facts {
  display: flex;
  gap: 10px;
  margin: 18px 0 20px;
}

.gi__fact {
  flex: 1;
  padding: 8px 10px;
  background: var(--fs-primary-weak);
  border-radius: 10px;
}

.gi__fact dt {
  font-size: 11px;
  color: var(--fs-text-3);
}

.gi__fact dd {
  margin: 2px 0 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--fs-text-1);
}

/* 房号用等宽字体并拉开字距：这串数字是要念给对面听的，
   常规字体的 0 与 6、1 与 7 在小字号下容易读错。 */
.gi__code {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  letter-spacing: 2px;
}

.gi__actions {
  display: flex;
  gap: 10px;
}

.gi__btn {
  flex: 1;
  height: 42px;
  font-size: 15px;
  font-weight: 600;
  border: none;
  border-radius: 12px;
  cursor: pointer;
  transition:
    opacity 0.15s,
    background-color 0.15s;
}

.gi__btn:disabled {
  opacity: 0.6;
  cursor: default;
}

.gi__btn--ghost {
  color: var(--fs-text-2);
  background: var(--fs-surface-hover);
}

.gi__btn--primary {
  color: #fff;
  background: var(--fs-primary);
}

.gi__later {
  width: 100%;
  margin-top: 10px;
  padding: 8px 0;
  font-size: 13px;
  color: var(--fs-text-3);
  background: none;
  border: none;
  cursor: pointer;
}

@keyframes gi-in {
  from {
    opacity: 0;
    transform: translateY(10px) scale(0.98);
  }
  to {
    opacity: 1;
    transform: none;
  }
}
</style>
