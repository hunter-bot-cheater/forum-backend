<template>
  <div class="office">
    <div class="office__bar">
      <span class="office__hint">{{ barHint }}</span>
      <a :href="url" target="_blank" rel="noopener">新窗口打开</a>
      <a :href="downloadUrl">下载</a>
    </div>

    <div v-if="state === 'loading'" class="office__loading">
      <el-skeleton :rows="6" animated />
      <p class="office__loading-text">{{ loadingText }}</p>
    </div>

    <div v-else-if="state === 'error'" class="office__fail">
      <p class="office__fail-title">这份文件在浏览器里没能解析出来</p>
      <p class="office__fail-desc">
        可能是加密文档、文件损坏，或者版式太复杂，超出了浏览器解析的能力。下载后用 Office / WPS 打开是完好的。
      </p>
      <a class="office__fail-btn" :href="downloadUrl">下载文件</a>
    </div>

    <!-- 渲染容器始终留在 DOM 里：pptx-preview 是往这个节点里追加内容的，
         用 v-if 拆掉再建，实例就指向了已经不存在的节点，翻页按钮会失效。 -->
    <div ref="stage" class="office__stage" :class="{ 'is-hidden': state !== 'done' }"></div>
  </div>
</template>

<script setup lang="ts">
// 浏览器内解析 Office 文档（docx / pptx）。
//
// 为什么不在服务端转 PDF：
//   1. 这台 ECS 只有 2 核 1.7G，LibreOffice 单次转换常吃 500MB 以上，
//      有人传课件时整站接口都会跟着卡；镜像还要多 700MB。
//   2. 转出来的 PDF 要落盘、要过期清理、要跟着原文件一起删，
//      为了一个「先扫一眼是不是这份」的功能，多一条存储链路不划算。
// 代价是还原度：字体、图表、动画都会走样，所以失败时明确告诉用户
// 「下载后用 Office 打开是完整的」，不假装自己看得准。
//
// 两个库都按需动态加载：不打开 Office 资料的人，一个字节都不会下载。
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ElSkeleton } from 'element-plus'
import { extLabel, officeFlavor } from '@/views/resource/filetype'

const props = defineProps<{
  url: string
  downloadUrl: string
  ext: string
  size: number
}>()

const stage = ref<HTMLElement>()
const state = ref<'loading' | 'done' | 'error'>('loading')

const flavor = computed(() => officeFlavor(props.ext))
const hintExt = computed(() => extLabel(props.ext))

const barHint = computed(() =>
  flavor.value === 'pptx'
    ? '页面内是近似还原，字体与动画可能和 PowerPoint 里不同'
    : '页面内是近似还原，分页与页边距可能和 Word 里不同',
)

const loadingText = computed(
  () => `正在下载并解析 ${hintExt.value}（${formatSize(props.size)}），大文件要等几秒…`,
)

// 已经下过的字节留在内存里：改窗口宽度要按新宽度重排，重排不该再下一次。
// 只有换了一份资料（url 变了）才重新拉。
let buffer: ArrayBuffer | null = null
let loadedURL = ''
let renderWidth = 0
let disposed = false
let controller: AbortController | null = null
let resizeTimer: ReturnType<typeof setTimeout> | null = null
let pptxViewer: { destroy: () => void } | null = null

function formatSize(bytes: number): string {
  if (bytes >= 1024 * 1024) {
    return (bytes / 1024 / 1024).toFixed(1) + ' MB'
  }
  if (bytes >= 1024) {
    return Math.round(bytes / 1024) + ' KB'
  }
  return String(bytes) + ' B'
}

// stageWidth 取容器当前可用的内容宽度（扣掉左右内边距），卡在 280~920 之间：
// pptx-preview 需要显式的像素宽度（它按这个宽度算缩放比），
// 920 是内容区最大宽度，再宽只会让两侧留白越来越大。
//
// 量的必须是内容宽度而不是 clientWidth：clientWidth 含内边距，
// 拿它当幻灯片宽度会让每张幻灯片比容器宽出两个 padding，凭空多一条横向滚动条。
function stageWidth(): number {
  const el = stage.value
  if (!el) {
    return 720
  }
  const style = getComputedStyle(el)
  const pad = parseFloat(style.paddingLeft || '0') + parseFloat(style.paddingRight || '0')
  const inner = el.clientWidth - pad
  const raw = inner > 0 ? inner : 720
  return Math.max(280, Math.min(920, raw))
}

async function loadBuffer(): Promise<ArrayBuffer> {
  if (buffer && loadedURL === props.url) {
    return buffer
  }
  controller?.abort()
  controller = new AbortController()
  const resp = await fetch(props.url, { signal: controller.signal })
  if (!resp.ok) {
    throw new Error('下载失败：' + String(resp.status))
  }
  const data = await resp.arrayBuffer()
  buffer = data
  loadedURL = props.url
  return data
}

async function render() {
  const host = stage.value
  if (!host) {
    return
  }
  state.value = 'loading'
  try {
    const data = await loadBuffer()
    if (disposed || !stage.value) {
      return
    }
    // 每次重排前清空：两个库都是「往容器里 append」，不清会叠出第二份。
    pptxViewer?.destroy()
    pptxViewer = null
    host.innerHTML = ''
    renderWidth = stageWidth()

    if (flavor.value === 'pptx') {
      const { init } = await import('pptx-preview')
      // 不传 height：传了库会给容器一个固定高度 + overflow-y:auto，
      // 变成「页面里套一个滚动条」，滚动时鼠标一进容器滚动就换轨道了。
      const viewer = init(host, { width: renderWidth, height: 0, mode: 'list' })
      await viewer.preview(data)
      pptxViewer = viewer
    } else {
      const { renderAsync } = await import('docx-preview')
      // ignoreWidth：让正文按容器宽度重排。A4 在 96dpi 下是 794px 宽，
      // 手机上不放开这个开关就只能左右拖着看。
      await renderAsync(data, host, host, {
        className: 'docx',
        inWrapper: true,
        ignoreWidth: true,
        ignoreHeight: false,
        breakPages: true,
        ignoreLastRenderedPageBreak: true,
        experimental: true,
        useBase64URL: true,
      })
    }
    if (disposed) {
      return
    }
    state.value = 'done'
  } catch (err) {
    if (disposed || (err instanceof DOMException && err.name === 'AbortError')) {
      return
    }
    state.value = 'error'
  }
}

// 窗口变宽变窄后按新宽度重排一次。60px 的门槛是为了避开
// 滚动条出现/消失、手机地址栏收起这类几个像素的抖动——每次都重排会闪。
function onResize() {
  if (resizeTimer) {
    clearTimeout(resizeTimer)
  }
  resizeTimer = setTimeout(() => {
    if (state.value !== 'done') {
      return
    }
    if (Math.abs(stageWidth() - renderWidth) > 60) {
      void render()
    }
  }, 250)
}

onMounted(() => {
  void render()
  window.addEventListener('resize', onResize)
})

onBeforeUnmount(() => {
  disposed = true
  controller?.abort()
  if (resizeTimer) {
    clearTimeout(resizeTimer)
  }
  window.removeEventListener('resize', onResize)
  pptxViewer?.destroy()
  pptxViewer = null
  buffer = null
})
</script>

<style scoped>
.office__bar {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 8px 14px;
  font-size: 12px;
  color: var(--fs-text-3);
  border-bottom: 1px solid var(--fs-line-soft);
}

.office__hint {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.office__bar a {
  flex: none;
  color: var(--fs-primary);
}

.office__loading {
  padding: 18px 16px 22px;
}

.office__loading-text {
  margin: 10px 0 0;
  font-size: 12px;
  color: var(--fs-text-3);
}

.office__stage {
  padding: 14px;
  overflow-x: auto;
  background: var(--fs-surface-hover);
}

/* 加载中 / 解析失败时把渲染区收起来，但不能用 display:none：
   隐藏的元素量不到宽度，幻灯片会按兜底值 720px 排，比容器窄一截。
   留 0 高 + 溢出裁剪，既占着位置也量得到宽度。 */
.office__stage.is-hidden {
  height: 0;
  padding-top: 0;
  padding-bottom: 0;
  overflow: hidden;
}

/* pptx-preview 会把容器刷成纯黑（对着 PowerPoint 的深色底看白幻灯片），
   在本站浅色卡片里像块洞。透明掉，让幻灯片的白色自己撑起边界。 */
.office__stage :deep(.pptx-preview-wrapper) {
  background: transparent !important;
}

.office__stage :deep(.pptx-preview-slide-wrapper) {
  box-shadow: var(--fs-shadow-sm);
  border-radius: 2px;
}

/* docx-preview 默认给自己套一层灰底 + 内边距，和外层重复了。 */
.office__stage :deep(.docx-wrapper) {
  padding: 0;
  background: transparent;
}

.office__stage :deep(.docx-wrapper > section.docx) {
  margin-bottom: 10px;
  box-shadow: var(--fs-shadow-sm);
}

.office__fail {
  padding: 26px 18px 30px;
  text-align: center;
}

.office__fail-title {
  margin: 0;
  font-size: 14px;
  font-weight: 600;
  color: var(--fs-text-1);
}

.office__fail-desc {
  max-width: 460px;
  margin: 8px auto 14px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--fs-text-2);
}

.office__fail-btn {
  display: inline-block;
  padding: 7px 16px;
  font-size: 13px;
  color: #fff;
  background: var(--fs-primary);
  border-radius: var(--fs-radius);
}

@media (max-width: 720px) {
  .office__stage {
    padding: 8px;
  }
}
</style>
