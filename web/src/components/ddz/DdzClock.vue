<template>
  <!-- 读秒：一个圆圈，数字写在圈里，圈本身是一条随时间走完的金环。
       对手的挂在张数牌旁边（见 DdzSeat），自己的挂在操作行右侧（见 table.vue）：
       同一套外观，两处位置，所以做成组件而不是各画一份。 -->
  <span class="dc-clock" :class="{ 'is-urgent': secs <= 5 }" :style="{ '--dc-clock-size': size + 'px' }">
    <svg class="dc-clock__ring" viewBox="0 0 100 100" aria-hidden="true">
      <!-- 底环是一直有的暗色圈，前景环按剩余比例描出来：
           只有前景环的话，最后几秒会细成一根针，看不出「还有多久」。 -->
      <circle class="dc-clock__bg" cx="50" cy="50" r="46" />
      <circle
        class="dc-clock__fg"
        cx="50"
        cy="50"
        r="46"
        :stroke-dasharray="CIRCUMFERENCE"
        :stroke-dashoffset="offset"
      />
    </svg>
    <span class="dc-clock__num">{{ secs }}</span>
  </span>
</template>

<script setup lang="ts">
// 只负责画：比例、秒数、偏移都在 game/ddz/clock.ts 里算好并测过。
import { computed } from 'vue'
import { CLOCK_CIRCUMFERENCE, clockOffset, clockSecs } from '@/game/ddz/clock'

const props = withDefaults(
  defineProps<{
    // remainMs 是这一手还剩多少毫秒，totalMs 是这一手的整个时长。
    remainMs?: number
    totalMs?: number
    // size 是圆的直径。对手那边跟张数牌等高（44），自己那边稍大一点。
    size?: number
  }>(),
  { remainMs: 0, totalMs: 0, size: 44 },
)

const CIRCUMFERENCE = CLOCK_CIRCUMFERENCE
const secs = computed(() => clockSecs(props.remainMs))
const offset = computed(() => clockOffset(props.remainMs, props.totalMs))
</script>

<style scoped>
.dc-clock {
  position: relative;
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: var(--dc-clock-size, 44px);
  height: var(--dc-clock-size, 44px);
  border-radius: 50%;
  /* 半透明深底：圈里还得看清数字，纯透明会被后面那张白牌顶掉对比。 */
  background: rgba(6, 32, 25, 0.82);
  box-shadow:
    inset 0 0 0 1px rgba(255, 255, 255, 0.08),
    0 2px 6px rgba(0, 0, 0, 0.35);
}

.dc-clock__ring {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  /* SVG 的起点在 3 点，整体转 -90 度之后从 12 点开始走。 */
  transform: rotate(-90deg);
}

.dc-clock__bg,
.dc-clock__fg {
  fill: none;
  stroke-width: 7;
}

.dc-clock__bg {
  stroke: rgba(255, 255, 255, 0.18);
}

.dc-clock__fg {
  stroke: #ffc452;
  stroke-linecap: round;
  /* 每收到一条快照会跳一次，给一段短过渡让圈走得顺一点，而不是一格一格跳。 */
  transition: stroke-dashoffset 0.25s linear;
}

/* 最后 5 秒转红：牌桌上唯一需要「快点」的信号。 */
.dc-clock.is-urgent .dc-clock__fg {
  stroke: #ff7a5c;
}

.dc-clock__num {
  position: relative;
  color: #fff3d6;
  font-size: calc(var(--dc-clock-size, 44px) * 0.4);
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  text-shadow: 0 1px 2px rgba(0, 0, 0, 0.6);
}

.dc-clock.is-urgent .dc-clock__num {
  color: #ffd0c4;
}

/* 系统里关掉动画的人不该看到环在过渡。 */
@media (prefers-reduced-motion: reduce) {
  .dc-clock__fg {
    transition: none;
  }
}
</style>
