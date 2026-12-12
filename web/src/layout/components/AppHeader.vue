<template>
  <header class="hdr">
    <div class="hdr__inner">
      <router-link to="/articles" class="hdr__brand">
        <!-- 品牌标记与 favicon 同源，30px 方块里只保留两个元素。
             实测三元素版本在这个尺寸下屋顶与楼身会糊成一块，简化后轮廓才清楚。 -->
        <span class="hdr__logo">
          <svg viewBox="0 0 32 32" width="20" height="20" aria-hidden="true">
            <path d="M16 4 L27.5 14 L4.5 14 Z" fill="currentColor" />
            <rect x="8" y="17.5" width="16" height="6" rx="1.5" fill="currentColor" opacity="0.75" />
          </svg>
        </span>
        <span class="hdr__name">楼顶</span>
      </router-link>

      <!-- 主导航放三个内容入口。私信和通知做成右侧图标：
           它们有未读数、需要常驻可见，但不像「文章/热榜」那样是浏览主线，
           平铺成四个导航项会让主次不分。 -->
      <nav class="hdr__nav">
        <!-- data-label 是给 CSS 的「加粗占位」用的，见 .hdr__link::after。
             没有它，选中项一加粗就变宽几像素，后面的链接被顶着横移，
             切一次页顶栏就「动一下」。 -->
        <router-link
          v-for="item in navs"
          :key="item.path"
          :to="item.path"
          class="hdr__link"
          :class="{ 'is-active': isActive(item.path) }"
          :data-label="item.label"
        >
          {{ item.label }}
        </router-link>
      </nav>

      <div class="hdr__actions">
        <!-- 写文章是社区里唯一的「生产」动作，做成主色按钮常驻：
             藏进头像下拉菜单里，新用户永远找不到入口，
             论坛就只剩下「看」。 -->
        <el-button type="primary" class="hdr__write" title="写文章" @click="goWrite">
          <el-icon class="hdr__write-icon"><EditPen /></el-icon>
          <span class="hdr__write-text">写文章</span>
        </el-button>

        <router-link to="/messages" class="hdr__icon" title="私信">
          <el-badge :value="im.totalUnread" :max="99" :hidden="im.totalUnread === 0">
            <el-icon :size="20"><ChatDotRound /></el-icon>
          </el-badge>
        </router-link>

        <!-- 公告常驻而不是只弹一次：新来的人看过弹窗，过两天想再看「怎么发文章、
             有问题找谁」时，需要一个随时能点开的地方。
             不放小红点：公告每趟到访都会自动弹一次，看过之后再点图标是「我想再看看」，
             再标一个未读点只会让顶栏一直挂着红点。 -->
        <button class="hdr__icon hdr__icon--btn" title="公告" @click="openAnnouncement">
          <el-icon :size="20"><Promotion /></el-icon>
        </button>

        <router-link to="/notifications" class="hdr__icon" title="通知">
          <el-badge :value="notification.summary.total" :max="99" :hidden="notification.summary.total === 0">
            <el-icon :size="20"><Bell /></el-icon>
          </el-badge>
        </router-link>

        <!-- 未登录时不放下拉菜单。菜单里三项（我的主页、编辑资料、退出登录）
             对游客全是无效入口，点开只会看到三个点了没反应的地址。
             这里直接给一个登录按钮，点一下带上当前页面去登录。 -->
        <el-button v-if="!userStore.token" class="hdr__login" @click="goLogin">登录</el-button>
        <el-dropdown v-else trigger="click" @command="onCommand">
          <div class="hdr__user">
            <el-avatar
              :size="28"
              :src="avatar"
              :style="{ backgroundColor: avatarColor(shownName) }"
            >{{ initial }}</el-avatar>
            <span v-if="shownName" class="hdr__user-name">{{ shownName }}</span>
            <el-icon :size="12" class="hdr__caret"><ArrowDown /></el-icon>
          </div>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="profile">我的主页</el-dropdown-item>
              <el-dropdown-item command="settings">编辑资料</el-dropdown-item>
              <!-- 只有白名单里的账号才看到这一项。isAdmin 来自 /users/me 的
                   is_admin，未加载完时是 false，所以刷新后这一项会晚几百毫秒出现。 -->
              <el-dropdown-item v-if="userStore.isAdmin" command="admin">管理后台</el-dropdown-item>
              <el-dropdown-item command="logout" divided>退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { ElMessage } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import { useUserStore } from '@/store/modules/user'
import { useImStore } from '@/store/modules/im'
import { useNotificationStore } from '@/store/modules/notification'
import { avatarColor } from '@/utils/avatar'
import { initials } from '@/utils/format'
import { useAnnouncementStore } from '@/store/modules/announcement'
import { Promotion } from '@element-plus/icons-vue'

const route = useRoute()
const router = useRouter()
// 未读数来自登录用户自己的会话与通知；登录页没有这个顶栏，所以不必判空。
const userStore = useUserStore()
const im = useImStore()
const notification = useNotificationStore()
const announcement = useAnnouncementStore()

// 主导航五项。台球与斗地主放在最后而不是塞进右侧图标区：
// 它们是两条独立的玩法主线（约人、开局、打完一局），
// 和「私信/通知」那种「有未读才去看」的入口不是一类东西。
//
// 「资料」紧跟在「文章」后面：两者都是内容板块（文章是写出来的，资料是传上来的），
// 放最后的话在 390px 手机上会被挤到需要横向滑动才能看见。
const navs = [
  { path: '/articles', label: '文章' },
  { path: '/resources', label: '资料' },
  { path: '/hot', label: '热榜' },
  { path: '/pool', label: '台球' },
  { path: '/ddz', label: '斗地主' },
]

// 详情页 /articles/:id 也要让「文章」保持选中：
// 只比全等的话，点进详情后导航会全部变成未选中，像离开了这个栏目。
function isActive(path: string): boolean {
  return route.path === path || route.path.startsWith(path + '/')
}

// 昵称优先：profile 还没拉回来时退回用户名。
//
// 两者都没有时返回空串，让名字整段不渲染。这一瞬间是「已登录但资料在路上」，
// 写成「未登录」会让用户看到闪一下掉线再自动重登。
// 真的没 token 时整个头像块都不渲染，这里不需要给游客准备文案。
const shownName = computed(() => {
  if (userStore.displayName) {
    return userStore.displayName
  }
  if (userStore.username) {
    return userStore.username
  }
  return ''
})

const avatar = computed(() => {
  if (userStore.profile && userStore.profile.avatar_url) {
    return userStore.profile.avatar_url
  }
  return undefined
})

// 名字为空时头像里也不放字：放个「?」比空白更像出错。
const initial = computed(() => {
  if (!shownName.value) {
    return ''
  }
  return initials(shownName.value)
})

function onCommand(command: string) {
  if (command === 'logout') {
    logout()
    return
  }
  if (command === 'profile') {
    goProfile()
    return
  }
  if (command === 'settings') {
    goSettings()
  }
  if (command === 'admin') {
    goAdmin()
  }
}

// 下拉里的「我的主页」要拼自己的 id。profile 还没拉回来时 userId 是 0，
// 这时点了也拼不出正确地址，直接忽略——这一瞬间只有几百毫秒，
// 比跳到 /users/0 再吃一个 404 好。
function goProfile() {
  if (userStore.userId === 0) {
    return
  }
  void router.push('/users/' + String(userStore.userId))
}

// 编辑资料页自己从 store / 接口取资料，不需要 id，任何时候都能进。
function goSettings() {
  void router.push('/settings/profile')
}

// 管理后台。菜单项已经按 isAdmin 过滤，这里不再判一次：
// 就算有人手动敲 /admin，页面会显示「只有管理员能打开」，
// 后端接口也会 403，前端这层判断只是为了不让入口出现在普通用户面前。
function goAdmin() {
  void router.push('/admin')
}

// 写文章是登录后才能做的事。这里不自己判 token，交给路由守卫：
// 统一的「没 token 就跳登录」只有一处逻辑，页面里再判一遍会出现两套口径。
function goWrite() {
  void router.push('/write')
}

// 点公告图标：数据还没拉过（比如首页渲染失败）时先补拉一次再开窗。
// 没有公告时明确说一句，而不是点了没反应——按钮点了没动静是最难判断的一种状态，
// 用户只会以为功能坏了。
async function openAnnouncement() {
  const data = await announcement.open()
  if (!data) {
    ElMessage.info('还没有发布公告')
  }
}

// 未登录时顶栏只有一个登录入口。带上当前地址，登录完回到原页面，
// 而不是让每个游客登录后都从文章列表重新找起。
function goLogin() {
  void router.push({ path: '/login', query: { redirect: route.fullPath } })
}

async function logout() {
  // 先让服务端撤销 refresh（store.logout 内部完成），再跳登录页。
  // 私信、通知、文章列表这些账号级 store 由 utils/auth 的回调表统一清理，
  // 这里不再逐个 store 手动 reset：漏掉一个的表现是「下一个人登录看到上一个人的数据」。
  // 接口失败也照样退出，所以不用 try/catch 拦住跳转。
  await userStore.logout()
  void router.replace('/login')
}
</script>

<style scoped>
.hdr {
  /* 吸顶而不是固定定位：固定定位要额外给内容区补等高的 padding，
     漏了就有一块内容被顶栏压住。sticky 参与文档流，高度自动让出来。 */
  position: sticky;
  top: 0;
  z-index: 100;
  height: var(--fs-header-h);
  background: rgba(255, 255, 255, 0.88);
  /* 半透明加模糊：滚动时内容从顶栏下面透出来一点，不至于像被切断。 */
  backdrop-filter: saturate(180%) blur(8px);
  border-bottom: 1px solid var(--fs-line);
}

.hdr__inner {
  display: flex;
  align-items: center;
  gap: 36px;
  height: 100%;
  max-width: var(--fs-content-max);
  margin: 0 auto;
  padding: 0 24px;
}

.hdr__brand {
  display: flex;
  align-items: center;
  gap: 10px;
  flex: none;
}

/* 品牌标记用一块主色圆角方块：整站只有一个强调色，
   标志用同一支蓝，视觉上自然连成一套。 */
.hdr__logo {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border-radius: 9px;
  background: var(--fs-primary);
  color: #fff;
  font-size: 16px;
  font-weight: 700;
}

.hdr__name {
  font-size: 17px;
  font-weight: 700;
  letter-spacing: 1px;
  color: var(--fs-text-1);
}

.hdr__nav {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: 1;
}

.hdr__link {
  padding: 6px 12px;
  border-radius: var(--fs-radius-sm);
  font-size: 15px;
  /* 不许换行：390px 的手机上导航被挤窄时，中文链接会一字一行地竖起来。 */
  white-space: nowrap;
  /* 也不许被压缩：允许 shrink 的话五个链接会一起变窄，
     文字还在但内边距被压到底，点击热区几乎连成一片。 */
  flex: none;
  color: var(--fs-text-2);
  transition: color 0.15s, background-color 0.15s;
}

/* 选中态要加粗，但中文加粗后字宽会变：
   「文章」变成加粗时大约宽出 1px，紧跟着的「资料」就被往右顶一下，
   切一次页顶栏就横向抖一下（用户说的「元素跳动」）。
   这里放一条 0 高度的隐形加粗文本（display: block 却 height: 0），
   宽度照常参与撑开，高度不占位——链接宽度恒等于「加粗版」的宽度，
   选中与不选中都一样宽，后面几项就不会再被推动。
   用 inline-grid 叠两层也行，但那样得给两个格子显式定位，改起来更绕。 */
.hdr__link::after {
  content: attr(data-label);
  display: block;
  height: 0;
  overflow: hidden;
  visibility: hidden;
  font-weight: 600;
  pointer-events: none;
}

.hdr__link:hover {
  background: var(--fs-surface-hover);
  color: var(--fs-text-1);
}

/* 选中态用「加粗 + 主色」，不加下划线：
   下划线会和顶栏底边线凑成两条平行线，看着像错位。 */
.hdr__link.is-active {
  color: var(--fs-primary);
  font-weight: 600;
}

.hdr__actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: none;
}

/* 写文章按钮压到 34px 高，和两侧 36px 的图标按钮视觉齐平：
   el-button 默认 32px 高、字号 14px，在 60px 顶栏里会显得偏小。 */
.hdr__write {
  height: 34px;
  margin-right: 6px;
  padding: 0 14px;
  font-size: 14px;
}

.hdr__write-icon {
  margin-right: 4px;
}

/* 登录按钮与写文章按钮取同一高度，两个并排时不至于一个高一寸一个矮一寸。
   左边的 margin 补出与图标按钮之间的间隙。 */
.hdr__login {
  height: 34px;
  margin-left: 6px;
  padding: 0 16px;
}

/* 图标按钮做成 36px 方形热区：图标本身 20px，直接当点击区域太小，
   鼠标经常点空。 */
.hdr__icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  border-radius: var(--fs-radius-sm);
  color: var(--fs-text-2);
  transition: background-color 0.15s, color 0.15s;
}

.hdr__icon:hover {
  background: var(--fs-surface-hover);
  color: var(--fs-text-1);
}

/* 公告入口用 button 而不是 router-link：它打开弹窗，不换页面。
   button 默认带边框、背景色与内边距，这里全部抹掉，让它和两个链接图标长得一样。 */
.hdr__icon--btn {
  padding: 0;
  border: 0;
  background: none;
  cursor: pointer;
}

/* el-badge 默认是 inline-block，自身带着一行行高和基线对齐，
   塞进 36px 方框后图标会被往上推 4px：实测铃铛中线在 26px，
   而头像、写文章按钮都在 30px，一排看过去像是没对齐。
   改成 flex 让它的高度收缩成图标本身，和两侧元素落在同一条中线上。 */
.hdr__icon :deep(.el-badge) {
  display: flex;
  align-items: center;
}

/* el-badge 的角标默认贴在内容右上角，图标有内边距时会被裁掉一点，
   这里给角标单独推几像素。 */
.hdr__icon :deep(.el-badge__content) {
  top: 2px;
  right: 4px;
}

.hdr__user {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 36px;
  padding: 0 8px 0 4px;
  border-radius: var(--fs-radius-sm);
  cursor: pointer;
  transition: background-color 0.15s;
}

.hdr__user:hover {
  background: var(--fs-surface-hover);
}

.hdr__user-name {
  max-width: 120px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 14px;
  color: var(--fs-text-1);
}

.hdr__caret {
  color: var(--fs-text-3);
}

/* 窄屏：品牌名与用户名让位给导航，只留图标。
   不隐藏导航——论坛的主要动作就是浏览文章。 */
@media (max-width: 720px) {
  .hdr__inner {
    gap: 12px;
    padding: 0 14px;
  }

  .hdr__name,
  .hdr__user-name,
  .hdr__caret {
    display: none;
  }

  /* 窄屏下写文章只留图标：文字宽度加上两边图标会挤掉导航。
     按钮本身保留——它是入口，不因为屏幕窄就消失。 */
  .hdr__write {
    padding: 0 10px;
  }

  .hdr__write-text {
    display: none;
  }

  .hdr__write-icon {
    margin-right: 0;
  }
}

/* 更窄的手机（390px 及以下）：五个导航、写文章、两个图标、头像一共七块，
   默认间距加标题就超过一屏。压紧内边距与间距，让它们落在同一行里。 */
@media (max-width: 480px) {
  .hdr__inner {
    gap: 8px;
    padding: 0 10px;
  }

  /* 导航允许横向滑动。
     五个链接 + 右侧动作区在 390px 上确实放不下，可选的路只有三条：
     隐藏一两个入口（入口就没了）、缩字号（14px 已经偏小）、
     或者让它横向滚。滚动是可逆的，前两条都会真的丢东西。
     隐藏滚动条是因为顶栏里出现一条 3px 的滚动槽比「看起来少一项」更难看。 */
  .hdr__nav {
    gap: 0;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
    -ms-overflow-style: none;
    -webkit-overflow-scrolling: touch;
  }

  .hdr__nav::-webkit-scrollbar {
    display: none;
  }

  .hdr__link {
    padding: 6px 8px;
    font-size: 14px;
  }

  .hdr__actions {
    gap: 2px;
  }
}
</style>
