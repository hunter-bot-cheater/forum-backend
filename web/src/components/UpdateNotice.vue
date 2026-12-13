<template>
  <!-- 一条贴底的细条，不抢焦点、不遮正文。
       只在「线上已经换了包、这页还在跑旧包」时出现，点一下就是硬刷新。 -->
  <transition name="upd">
    <div v-if="stale" class="upd">
      <span class="upd__text">站点已更新，刷新后才能用上新功能</span>
      <button class="upd__btn" type="button" @click="reload">刷新</button>
      <button class="upd__x" type="button" title="先不刷新" @click="dismiss">
        <el-icon><Close /></el-icon>
      </button>
    </div>
  </transition>
</template>

<script setup lang="ts">
// 版本探测：每 5 分钟（以及每次切回这个标签页时）取一次首页 HTML，
// 比对入口脚本名，发现线上换包了就提示刷新。
//
// 只在生产构建里启用：开发期 Vite 的入口是 /src/main.ts，
// 每次改代码都「变」一次没有意义，HMR 自己会处理。
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Close } from '@element-plus/icons-vue'
import { ElIcon } from 'element-plus'
import { entryFromHtml, entryOfDocument, isStale } from '@/utils/versionCheck'

const CHECK_INTERVAL = 5 * 60 * 1000

const stale = ref(false)
let timer: ReturnType<typeof setInterval> | null = null
// 用户点了「先不刷新」就安静下来：他已经知道自己在一个旧页面上，
// 每五分钟再弹一次只会变成骚扰。
let dismissed = false
let checking = false

async function check() {
  if (checking || dismissed || stale.value) {
    return
  }
  checking = true
  try {
    const resp = await fetch('/', { cache: 'no-store' })
    if (!resp.ok) {
      return
    }
    const latest = entryFromHtml(await resp.text())
    if (isStale(entryOfDocument(document), latest)) {
      stale.value = true
    }
  } catch {
    // 网络抖一下就下次再说：这个提示不是关键路径，失败要静默。
  } finally {
    checking = false
  }
}

function reload() {
  window.location.reload()
}

function dismiss() {
  dismissed = true
  stale.value = false
}

// 切回标签页时查一次：绝大多数人是从别的窗口切回来才发现「刚才没生效」的，
// 那一刻提示比定时器准时。
function onVisible() {
  if (document.visibilityState === 'visible') {
    void check()
  }
}

onMounted(() => {
  if (!import.meta.env.PROD) {
    return
  }
  timer = setInterval(() => void check(), CHECK_INTERVAL)
  document.addEventListener('visibilitychange', onVisible)
})

onBeforeUnmount(() => {
  if (timer) {
    clearInterval(timer)
  }
  document.removeEventListener('visibilitychange', onVisible)
})
</script>

<style scoped>
.upd {
  position: fixed;
  left: 50%;
  bottom: 18px;
  z-index: 3000;
  display: flex;
  align-items: center;
  gap: 10px;
  max-width: calc(100vw - 24px);
  padding: 8px 10px 8px 14px;
  font-size: 13px;
  color: var(--fs-text-1);
  background: var(--fs-surface);
  border: 1px solid var(--fs-line);
  border-radius: 999px;
  box-shadow: var(--fs-shadow);
  transform: translateX(-50%);
}

.upd__text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.upd__btn {
  flex: none;
  padding: 4px 12px;
  font-size: 12px;
  color: #fff;
  background: var(--fs-primary);
  border: none;
  border-radius: 999px;
  cursor: pointer;
}

.upd__btn:hover {
  background: var(--fs-primary-hover);
}

.upd__x {
  flex: none;
  display: inline-flex;
  align-items: center;
  padding: 4px;
  font-size: 12px;
  color: var(--fs-text-3);
  background: transparent;
  border: none;
  cursor: pointer;
}

.upd__x:hover {
  color: var(--fs-text-1);
}

.upd-enter-active,
.upd-leave-active {
  transition: opacity 0.18s, transform 0.18s;
}

.upd-enter-from,
.upd-leave-to {
  opacity: 0;
  transform: translate(-50%, 8px);
}
</style>
