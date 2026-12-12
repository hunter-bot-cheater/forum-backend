<template>
  <el-dialog
    :model-value="store.visible"
    :width="dialogWidth"
    :show-close="true"
    align-center
    class="anc"
    @update:model-value="onVisible"
  >
    <template #header>
      <div class="anc__head">
        <span class="anc__badge">公告</span>
        <h2 class="anc__title">{{ store.current?.title }}</h2>
      </div>
    </template>

    <!-- 正文按纯文本渲染：后端存的就是纯文本，用户写的换行由 pre-wrap 保留。
         不用 v-html——公告是管理员写的，但「谁写的内容都不用富文本」是更省心的规则，
         一旦开了 v-html，哪天公告来源变多就是一个存储型 XSS 入口。 -->
    <div class="anc__body">
      <p v-for="(part, index) in parts" :key="index" class="anc__part">
        <!-- 邮箱单独拆出来做成 mailto：让「有问题发邮件」这句话可以直接点，
             而不是让人手抄一串地址。拆分只在文本层做，不碰 innerHTML。 -->
        <a v-if="part.mail" class="anc__mail" :href="'mailto:' + part.text">{{ part.text }}</a>
        <template v-else>{{ part.text }}</template>
      </p>
    </div>

    <template #footer>
      <el-button type="primary" @click="store.close()">知道了</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useAnnouncementStore } from '@/store/modules/announcement'

// 公告弹窗。
//
// 直接读写 store 而不是走 props/emit：它有两个入口（进站自动弹、点顶栏图标），
// 两个入口都只需要「把 visible 置真」，中间再套一层父组件的 v-model 只是多一处状态。
const store = useAnnouncementStore()

// 窄屏上留 12px 边距：固定 520px 在 390 的手机上右侧会被裁掉一块。
const dialogWidth = 'min(520px, calc(100vw - 24px))'

// EMAIL_RE 只认最常见的邮箱形状，够把「有问题发 xxx@yy.com」变成可点的链接。
// 不做完整 RFC 校验：那个正则又长又难读，而这里的目标只是「别把整段文字变成链接」。
const EMAIL_RE = /[\w.%+-]+@[\w.-]+\.[A-Za-z]{2,}/g

// parts 把正文切成「普通文字」与「邮箱」两类片段。
//
// 用 text 层拼接而不是字符串替换成 <a>：后者等于自己拼 HTML，
// 一旦公告里出现 < 或 & 就会把版式弄坏（甚至变成注入点）。
const parts = computed<{ text: string; mail: boolean }[]>(() => {
  const text = store.current?.content ?? ''
  const out: { text: string; mail: boolean }[] = []
  let cursor = 0
  for (const match of text.matchAll(EMAIL_RE)) {
    const at = match.index ?? 0
    if (at > cursor) {
      out.push({ text: text.slice(cursor, at), mail: false })
    }
    out.push({ text: match[0], mail: true })
    cursor = at + match[0].length
  }
  if (cursor < text.length) {
    out.push({ text: text.slice(cursor), mail: false })
  }
  return out
})

// onVisible 处理右上角叉号与遮罩点击（遮罩点击默认关闭）。
// 统一走 close()：它除了关窗还会记下「这一版看过了」，否则下次进站还会弹。
function onVisible(value: boolean) {
  if (!value) {
    store.close()
  }
}
</script>

<style scoped>
/* 角标独占一行、标题在下面另起一行：
   公告标题常常是一句完整的话（「本站使用说明与反馈方式」），
   和角标挤在同一行时会被压到一行末尾、再被省略号截断。 */
.anc__head {
  display: flex;
  flex-direction: column;
  /* 靠左对齐而不是拉伸：flex-direction: column 下 align-items 默认 stretch，
     角标会被拉成整条宽度的色块。 */
  align-items: flex-start;
  gap: 8px;
  min-width: 0;
  /* 给右上角的叉号留位置：标题换行后长度不受控，不加会被压到按钮下面。 */
  padding-right: 28px;
}

.anc__badge {
  flex: none;
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(64, 128, 255, 0.12);
  color: var(--fs-primary);
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 1px;
}

.anc__title {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  /* 标题换到独立一行后允许折行：长标题宁可占两行，也不要被截掉后半句。 */
  line-height: 1.45;
  color: var(--fs-text-1);
  word-break: break-word;
}

/* 正文限高并允许滚动：公告可能写得很长（功能清单 + 反馈方式），
   让弹窗自己长到屏幕外比「内部滚动」难用得多。 */
.anc__body {
  max-height: min(56vh, 460px);
  overflow-y: auto;
  font-size: 14px;
  line-height: 1.85;
  color: var(--fs-text-1);
}

.anc__part {
  margin: 0;
  /* 保留换行与连续空格：公告里的分条说明就靠它们排版。 */
  white-space: pre-wrap;
  word-break: break-word;
}

.anc__mail {
  color: var(--fs-primary);
  text-decoration: underline;
  text-underline-offset: 2px;
}
</style>
