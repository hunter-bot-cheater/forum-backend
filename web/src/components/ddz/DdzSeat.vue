<template>
  <!-- 一个座位：头像 + 剩几张 + 名字 + 身份标记 + 读秒 + 聊天气泡。
       版式按斗地主牌桌的惯例竖着排：头像在上、名字在下，
       张数单独做成一张立着的小白牌贴在头像内侧（右家贴左边）。
       对手与自己在用同一个组件，靠 is-me 只改尺寸，不改结构。 -->
  <div
    class="ds"
    :class="{
      'is-active': active,
      'is-me': isMe,
      'is-empty': !taken,
      'is-offline': offline,
      'is-from-left': from === 'left',
      'is-from-right': from === 'right',
      'is-from-top': from === 'top',
    }"
    :style="{ '--ds-hue': hue }"
  >
    <div class="ds__top">
      <div class="ds__avatar">
        <span class="ds__initial">{{ initial }}</span>

        <!-- 读秒环压在头像外面，从 12 点顺时针走完一圈。
             用 SVG 而不是 conic-gradient：圆环要描边露出来才有「计时」的感觉，
             conic-gradient 只能画实心扇形。 -->
        <svg v-if="active && totalMs > 0" class="ds__ring" viewBox="0 0 100 100" aria-hidden="true">
          <circle class="ds__ring-bg" cx="50" cy="50" r="46" />
          <circle
            class="ds__ring-fg"
            cx="50"
            cy="50"
            r="46"
            :stroke-dasharray="CIRCUMFERENCE"
            :stroke-dashoffset="offset"
          />
        </svg>

        <span v-if="active && totalMs > 0" class="ds__secs">{{ secs }}</span>
      </div>

      <!-- 剩几张：一张立着的小白牌，数字写在上面。
           不再画一叠牌背：17 张要渲染 17 个元素，手机上又小又糊，
           而这行数字才是真正要看的东西。自己的座位不画——手牌就在下面摊着。 -->
      <span v-if="!isMe && count > 0" class="ds__count">{{ count }}</span>
    </div>

    <div class="ds__info">
      <span class="ds__name">{{ name }}</span>
      <span class="ds__meta">
        <!-- 只标地主。另外两家按规则必然都是农民，多贴一个「农民」不区分任何东西，
             反而在叫地主之前就把身份写死了（那会儿谁都还不是）。 -->
        <span v-if="landlord" class="ds__badge ds__badge--landlord">地主</span>
        <span v-if="player && player.bot" class="ds__flag">机器人</span>
        <span v-if="offline" class="ds__flag ds__flag--warn">离线</span>
      </span>
    </div>

    <Transition name="ds-pop">
      <div v-if="note" class="ds__note">{{ note }}</div>
    </Transition>

    <Transition name="ds-bubble-pop">
      <div v-if="bubble" class="ds__bubble" :class="{ 'is-emoji': emojiOnly }">{{ bubble }}</div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
// 座位卡。只做展示，不发任何请求：
// 「你能不能准备、能不能出牌」由牌桌页按阶段判断，组件不该知道规则。
import { computed } from 'vue'
import type { DdzPlayer } from '@/game/ddz/types'

const props = withDefaults(
  defineProps<{
    player: DdzPlayer | null
    seat: number
    // active 表示轮到他，画读秒环。
    active?: boolean
    // remainMs / totalMs 是本手的剩余与总时长，用来算环的比例。
    remainMs?: number
    totalMs?: number
    isMe?: boolean
    // note 是座位旁的一行短标注：叫了几分、是否已准备。
    note?: string
    // bubble 是聊天气泡，几秒后由父级清掉。
    bubble?: string
    // from 是这张座位卡在牌桌上的位置。气泡按它决定朝哪边长：
    // 左家往右、右家往左、对家往下、自己往上，全都朝桌心说话。
    from?: 'left' | 'right' | 'top' | 'me'
  }>(),
  { active: false, remainMs: 0, totalMs: 0, isMe: false, note: '', bubble: '', from: 'me' },
)

// 圆周长按半径 46 算（viewBox 是 100×100），与模板里的 r 必须一致。
const CIRCUMFERENCE = 2 * Math.PI * 46

// 头像底色按座位号取色相：同一桌里三个人一眼能分开，
// 又不至于每次进入同一桌就换一套颜色。
const hue = computed(() => [8, 205, 145, 268][props.seat % 4])

// taken 表示这个座位真的坐了人。
//
// 服务端对空座位也发一条 PlayerView（只有 seat 与 bid=-1，user_id 为 0），
// 所以「player 不是 null」不等于「有人坐」。只判 null 的话空位会显示成
// 「玩家 / 离线」——看着像有人掉线走了，实际上是在等人进来。
const taken = computed(() => {
  if (!props.player) {
    return false
  }
  return props.player.user_id > 0 || props.player.bot
})

const name = computed(() => {
  if (!taken.value || !props.player) {
    return '空位'
  }
  return props.player.nickname || '玩家'
})

// 头像只放一个字：昵称可能很长，字号一缩就看不清了。
// 机器人用「机」，空位用问号。
const initial = computed(() => {
  if (!taken.value || !props.player) {
    return '?'
  }
  if (props.player.bot) {
    return '机'
  }
  return name.value.slice(0, 1)
})

const landlord = computed(() => props.player?.landlord === true)
const offline = computed(() => taken.value && !!props.player && !props.player.online && !props.player.bot)

// count 是头像旁那张小白牌上的数字。没有手牌（准备阶段、观战）时不画。
const count = computed(() => {
  if (!taken.value || !props.player) {
    return 0
  }
  return props.player.count
})

const secs = computed(() => Math.max(0, Math.ceil(props.remainMs / 1000)))

// emojiOnly 判断这条聊天是不是「只发了一个表情」。
// 表情也是文本，用同一套字号只有指甲盖大，放大成一张贴纸才看得见。
// 判据是「没有字母、数字、汉字」：表情与标点都不算字，一句话里只要有字就不放大。
const emojiOnly = computed(() => {
  const text = props.bubble
  if (!text) {
    return false
  }
  if (/[\p{L}\p{N}]/u.test(text)) {
    return false
  }
  return Array.from(text).length <= 4
})

// 剩余比例。夹在 0~1 之间：快照到得晚一点时 remainMs 可能比总时长还大，
// 不夹的话环会「倒着长」。
const ratio = computed(() => {
  if (props.totalMs <= 0) {
    return 0
  }
  const value = props.remainMs / props.totalMs
  if (value < 0) {
    return 0
  }
  if (value > 1) {
    return 1
  }
  return value
})

const offset = computed(() => CIRCUMFERENCE * (1 - ratio.value))
</script>

<style scoped>
/* 座位是竖着的一列：头像（旁边贴张数）在上，名字与身份在下。
   不再用胶囊底：牌桌中间的白牌、金边、气泡已经够花，
   再给座位加一层底板，三家的卡会连成一条挡在出牌区前面的横带。 */
.ds {
  position: relative;
  /* 抬一层：气泡会伸到出牌区上头，不抬的话会被后画的牌盖住半截。 */
  z-index: 3;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;
  min-width: 84px;
}

/* 右家的张数贴到头像左边，跟自己对视的方向相反：
   头像永远朝桌心，数字永远夹在头像与桌心之间。
   gap 给到 12px：贴太近时头像与张数牌会连成一块，看着像一个宽方块。 */
.ds__top {
  display: flex;
  align-items: flex-end;
  gap: 12px;
}

.ds.is-from-right .ds__top {
  flex-direction: row-reverse;
}

.ds.is-empty,
.ds.is-offline {
  opacity: 0.72;
}

/* 头像：自己是 64、对手也是 64。以前自己小一圈，结果左下角那块看着像
   一个「附注」，电脑端尤其明显——牌桌上四个人的头像是同一层级的信息。 */
.ds__avatar {
  position: relative;
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 64px;
  height: 64px;
  border-radius: 50%;
  background: radial-gradient(circle at 35% 30%, hsl(var(--ds-hue) 62% 58%) 0%, hsl(var(--ds-hue) 58% 38%) 100%);
  color: #fff;
  font-size: 26px;
  font-weight: 700;
  box-shadow:
    inset 0 0 0 1px rgba(255, 255, 255, 0.28),
    0 3px 10px rgba(0, 0, 0, 0.32);
}

/* 轮到他：头像亮一圈金边。牌桌上「该谁了」是最重要的一条信息。 */
.ds.is-active .ds__avatar {
  box-shadow:
    inset 0 0 0 1px rgba(255, 255, 255, 0.4),
    0 0 0 2px rgba(255, 214, 143, 0.9),
    0 0 18px rgba(255, 194, 82, 0.45),
    0 3px 10px rgba(0, 0, 0, 0.32);
}

.ds__ring {
  position: absolute;
  inset: -4px;
  width: calc(100% + 8px);
  height: calc(100% + 8px);
  transform: rotate(-90deg);
  /* 从 12 点开始走：SVG 的起点在 3 点，整体转 -90 度。 */
}

.ds__ring-bg,
.ds__ring-fg {
  fill: none;
  stroke-width: 7;
}

.ds__ring-bg {
  stroke: rgba(255, 255, 255, 0.16);
}

.ds__ring-fg {
  stroke: #ffc452;
  stroke-linecap: round;
  /* 偏移量由脚本算，这里只给过渡：每收到一条快照会跳一次，
     补一个短过渡让圈走得顺一点，而不是一格一格跳。 */
  transition: stroke-dashoffset 0.25s linear;
}

.ds__secs {
  position: absolute;
  right: -5px;
  bottom: -3px;
  min-width: 20px;
  height: 20px;
  padding: 0 4px;
  border-radius: 10px;
  background: #ffc452;
  color: #3b2405;
  font-size: 12px;
  font-weight: 700;
  line-height: 20px;
  text-align: center;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.4);
}

/* 剩几张：一张立着的小牌，底面就是牌背（深红 + 金色菱纹），
   数字压在牌背上。用牌背而不是白牌面，是为了让人一眼看出
   「这是牌的数量」，而不是一张摊开的牌面。
   与头像之间留一段距离（见 .ds__top 的 gap）：贴在一起时两张方形
   色块会连成一块，看不出哪张是头像、哪张是数字。 */
.ds__count {
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 32px;
  height: 44px;
  border: 1px solid rgba(255, 226, 168, 0.65);
  border-radius: 5px;
  background-color: #8d1c1c;
  background-image:
    repeating-linear-gradient(45deg, rgba(255, 214, 143, 0.14) 0 2px, transparent 2px 7px),
    repeating-linear-gradient(-45deg, rgba(255, 214, 143, 0.14) 0 2px, transparent 2px 7px),
    radial-gradient(circle at 50% 45%, #b63030 0%, #7d1717 70%, #5c1010 100%);
  color: #fff3d6;
  font-size: 20px;
  font-weight: 800;
  line-height: 1;
  font-variant-numeric: tabular-nums;
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.75);
  box-shadow:
    inset 0 0 0 1px rgba(0, 0, 0, 0.16),
    0 2px 6px rgba(0, 0, 0, 0.35);
}

.ds__info {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 1px;
  min-width: 0;
  max-width: 108px;
}

/* 名字与身份：字号跟着头像放大一档，电脑端才撑得起这块版面。 */
.ds__name {
  max-width: 100%;
  overflow: hidden;
  color: #f4f1e6;
  font-size: 14px;
  font-weight: 600;
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.6);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ds.is-me .ds__name {
  font-size: 13px;
}

.ds__meta {
  display: flex;
  align-items: center;
  gap: 4px;
  color: rgba(244, 241, 230, 0.62);
  font-size: 11px;
  white-space: nowrap;
}

.ds__badge {
  padding: 0 4px;
  border-radius: 4px;
  background: rgba(255, 255, 255, 0.12);
  color: rgba(244, 241, 230, 0.8);
  font-size: 10px;
  line-height: 15px;
}

.ds__badge--landlord {
  background: linear-gradient(180deg, #ffd67a 0%, #e8a93a 100%);
  color: #4a2c00;
  font-weight: 700;
}

.ds__flag {
  color: rgba(244, 241, 230, 0.5);
}

.ds__flag--warn {
  color: #ffb4a2;
}

/* 叫分 / 已准备这类短标注贴在座位上边，不带箭头：
   它与聊天气泡的区别是「状态」和「说话」，混在一起会分不清哪句要回。 */
.ds__note {
  position: absolute;
  top: -9px;
  left: 50%;
  padding: 1px 7px;
  transform: translateX(-50%);
  border-radius: 999px;
  background: rgba(0, 0, 0, 0.55);
  color: #ffd67a;
  font-size: 12px;
  line-height: 18px;
  white-space: nowrap;
}

/* 气泡：自己的座位在左下角，气泡往上长（往下就贴到屏幕外了），
   并且从座位左边缘往右长——原来是以座位为中心左右摊开，
   一句话长一点就有一半伸到屏幕外，字被屏幕裁掉了。
   对手三家的定位在下面按 from 覆盖。 */
.ds__bubble {
  position: absolute;
  bottom: calc(100% + 10px);
  left: 0;
  width: max-content;
  /* 从左边缘往右长，宽度上限要扣掉左边那点留白，不然长句会顶出右边界。 */
  max-width: min(340px, calc(100vw - 40px));
  padding: 11px 16px;
  border: 1px solid rgba(255, 214, 143, 0.9);
  border-radius: 12px;
  background: #fffdf5;
  color: #3d3222;
  font-size: 17px;
  font-weight: 600;
  line-height: 1.4;
  /* 长串的英文与数字没有断点，不额外给 anywhere 就会顶出气泡。 */
  word-break: break-word;
  overflow-wrap: anywhere;
  box-shadow:
    0 6px 20px rgba(0, 0, 0, 0.46),
    0 0 0 3px rgba(0, 0, 0, 0.16);
}

/* 只发一个表情时放大成贴纸。表情本身没有笔画粗细，
   跟一段话同字号会被当成一个错字。 */
.ds__bubble.is-emoji {
  padding: 6px 8px;
  font-size: 34px;
  line-height: 1.15;
}

/* 气泡的小尖角：用一个旋转的方块贴在上/下边，指着自己的头像。
   横坐标跟着头像中心走（头像 64 宽，中心在 32），从左边缘算起。 */
.ds__bubble::after {
  position: absolute;
  top: 100%;
  left: 32px;
  width: 8px;
  height: 8px;
  margin-top: -4px;
  margin-left: -4px;
  transform: rotate(45deg);
  background: #fffdf5;
  content: '';
}

/* 左家：气泡从他座位左边往右长（朝桌心），尖角对着头像。 */
.ds.is-from-left .ds__bubble {
  left: 0;
}

.ds.is-from-left .ds__bubble::after {
  left: 32px;
}

/* 对家坐在正中，气泡还是居中挂：他从左边缘往右长会偏到桌子右边去。 */
.ds.is-from-top .ds__bubble {
  left: 50%;
  transform: translateX(-50%);
}

.ds.is-from-top .ds__bubble::after {
  left: 50%;
}

/* 右家：气泡从他座位右边往左长（朝桌心），尖角改到右边。
   不这么做的话一句长话会一直伸到屏幕外去。 */
.ds.is-from-right .ds__bubble {
  right: 0;
  left: auto;
}

.ds.is-from-right .ds__bubble::after {
  right: 32px;
  left: auto;
}

/* 对手的三家都把气泡翻到座位下方：往上长会顶进顶栏
   （实测右家的气泡正好压住全屏与退出两颗按钮，点都点不到）。 */
.ds.is-from-left .ds__bubble,
.ds.is-from-right .ds__bubble,
.ds.is-from-top .ds__bubble {
  top: calc(100% + 8px);
  bottom: auto;
}

/* 尖角翻到上面，指着自己的头像。 */
.ds.is-from-left .ds__bubble::after,
.ds.is-from-right .ds__bubble::after,
.ds.is-from-top .ds__bubble::after {
  top: -4px;
  margin-top: 0;
}

.ds-pop-enter-active,
.ds-pop-leave-active,
.ds-bubble-pop-enter-active,
.ds-bubble-pop-leave-active {
  transition:
    opacity 0.16s ease,
    transform 0.16s ease;
}

/* 短标注是居中定位的（translateX(-50%)），气泡是从左边缘长的：
   两者的入场位移不一样，所以分成两个动画名，否则各自会跳一下。 */
.ds-pop-enter-from,
.ds-pop-leave-to {
  opacity: 0;
  transform: translateX(-50%) translateY(4px);
}

.ds-bubble-pop-enter-from,
.ds-bubble-pop-leave-to {
  opacity: 0;
  transform: translateY(4px);
}

/* 对家的气泡是居中挂的，入场要带上那半个宽度。 */
.ds.is-from-top .ds-bubble-pop-enter-from,
.ds.is-from-top .ds-bubble-pop-leave-to {
  transform: translate(-50%, 4px);
}

.ds.is-from-right .ds-bubble-pop-enter-from,
.ds.is-from-right .ds-bubble-pop-leave-to {
  transform: translateY(4px);
}

/* 系统里关掉了动画的人不该看到任何过渡。 */
@media (prefers-reduced-motion: reduce) {
  .ds-pop-enter-active,
  .ds-pop-leave-active,
  .ds-bubble-pop-enter-active,
  .ds-bubble-pop-leave-active,
  .ds__ring-fg {
    transition: none;
  }
}
</style>
