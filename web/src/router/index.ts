import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { getToken } from '@/utils/auth'
import Layout from '@/layout/index.vue'
import { guardTarget } from './guard'

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'Login',
    component: () => import('@/views/login/index.vue'),
    meta: { title: '登录', public: true },
  },
  {
    path: '/register',
    name: 'Register',
    component: () => import('@/views/register/index.vue'),
    meta: { title: '注册', public: true },
  },
  {
    path: '/',
    component: Layout,
    redirect: '/articles',
    children: [
      {
        path: 'articles',
        name: 'ArticleList',
        component: () => import('@/views/article/index.vue'),
        meta: { title: '文章', public: true },
      },
      {
        path: 'articles/:id',
        name: 'ArticleDetail',
        component: () => import('@/views/article/detail.vue'),
        meta: { title: '文章详情' , public: true},
        props: true,
      },
      {
        // 编辑文章。与 /write 共用同一个组件：页面上会读 :id 判断是新建还是编辑。
        // 段数比 /articles/:id 多一段，路由匹配不会互相抢。
        path: 'articles/:id/edit',
        name: 'ArticleEdit',
        component: () => import('@/views/article/edit.vue'),
        meta: { title: '编辑文章' },
      },
      {
        // 写作页单独占一个一级路径，不塞进 /articles/:id 下面：
        // 静态段虽然优先级更高，但 /articles/new 这种地址会让人误以为是一篇 id 叫 new 的文章。
        path: 'write',
        name: 'ArticleWrite',
        component: () => import('@/views/article/edit.vue'),
        meta: { title: '写文章' },
      },
      {
        path: 'hot',
        name: 'Hot',
        component: () => import('@/views/hot/index.vue'),
        // 后端 GET /api/articles/hot 挂在 OptionalJWTAuth 上，游客也能看榜。
        // 前端守卫若不放行，就会出现「接口公开、页面却要登录」的错配。
        meta: { title: '热榜', public: true },
      },
      {
        // 资料板块列表。公开：资料给所有人看，游客也能下载。
        path: 'resources',
        name: 'ResourceBoards',
        component: () => import('@/views/resource/index.vue'),
        meta: { title: '资料', public: true },
      },
      {
        // 板块详情（板块里的资料列表 + 上传入口）。
        // 段数与 /resources/item/:id 相同，靠静态段 item 优先匹配区分：
        // /resources/12 是板块，/resources/item/5 是某一条资料。
        path: 'resources/:id',
        name: 'ResourceBoard',
        component: () => import('@/views/resource/board.vue'),
        meta: { title: '资料板块', public: true },
        props: true,
      },
      {
        // 单条资料：预览与下载。
        // 用 item 这个静态段而不是再套一层数字：一条资料的 id 和板块 id 是两套自增，
        // 只靠 id 分不清 /resources/3 指的是板块 3 还是资料 3。
        path: 'resources/item/:id',
        name: 'ResourceItem',
        component: () => import('@/views/resource/item.vue'),
        meta: { title: '资料详情', public: true },
        props: true,
      },
      {
        path: 'notifications',
        name: 'Notifications',
        component: () => import('@/views/notification/index.vue'),
        meta: { title: '通知' },
      },
      {
        // 管理后台。路由守卫只做「有没有 token」这一件事，不在这里判断管理员：
        // 刷新页面时 profile 还没拉回来，isAdmin 一定是 false，
        // 那样的守卫会把真正的管理员也弹回列表页。页面内部等资料到了再决定显示什么，
        // 真正的权限边界在后端 /api/admin 的 RequireAdmin。
        path: 'admin',
        name: 'Admin',
        component: () => import('@/views/admin/index.vue'),
        meta: { title: '管理后台' },
      },
      {
        // 用户主页。id 用 props 之外的 route.params 读，所以不禁用 props。
        // 放在一级路径而不是 /users/me：同一个人只有一个地址，自己看自己也是这条，
        // 顶栏与详情页都只需要拼 id，不用判断「是不是我」再换地址。
        path: 'users/:id',
        name: 'UserProfile',
        component: () => import('@/views/user/index.vue'),
        // 用户主页公开，后端 GET /api/users/:id 同样挂 OptionalJWTAuth。
        // 游客看得到资料与关注数，只是拿不到「我关注了没」。
        meta: { title: '用户主页', public: true },
      },
      {
        // 编辑资料。没有塞进 /users/:id 下面：那是一组「账号设置」的第一个页面，
        // 以后加改密码、通知偏好都往 settings/ 里放，地址不用再挪。
        path: 'settings/profile',
        name: 'ProfileSettings',
        component: () => import('@/views/user/settings.vue'),
        meta: { title: '编辑资料' },
      },
      {
        // userId 可选：/messages 只看会话列表，/messages/12 直接进入与 12 的聊天页。
        // 做成同一个组件的两个路径，是为了让「从别人主页点私信」只需要 push 一个地址，
        // 不必先创建会话再跳转——没聊过的人也能直接进来。
        path: 'messages/:userId?',
        name: 'Messages',
        component: () => import('@/views/message/index.vue'),
        // fullBleed：布局层去掉 el-main 的内边距，让聊天窗口铺满可用区域。
        // 带 20px 内边距的话，顶部标题和左栏会各缩进一块，看起来不像沉浸式私信页。
        meta: { title: '私信', fullBleed: true },
      },
      {
        // 台球大厅：从关注列表里挑一个人约球。
        // 不设 public：后端所有 pool 接口都要求登录，游客进得来也只是满屏报错。
        path: 'pool',
        name: 'PoolLobby',
        component: () => import('@/views/pool/lobby.vue'),
        meta: { title: '台球对战' },
      },
      {
        // 分享链接：/pool/join/123456。
        // 落在同一个大厅组件上，挂载时拿 :code 自动进房——从微信里点开的人
        // 不该再手抄六位数字。没有 :code 时它和 /pool 完全一样。
        path: 'pool/join/:code',
        name: 'PoolJoin',
        component: () => import('@/views/pool/lobby.vue'),
        meta: { title: '加入球房' },
      },
      {
        // 旧的房间页已经并进大厅（大厅就是我的房间）。
        // 这条重定向留着是为了旧链接与旧推送不落到 404 上——
        // 那些链接里带的 match_id 现在也不需要了：房间归属由服务端按人查。
        path: 'pool/room/:id',
        redirect: '/pool',
      },
      {
        // 战绩页已经下线（2026-11-26）：一局打完就过去了，没人回头翻历史。
        // 留成重定向而不是删干净，是为了旧链接、旧推送不落到 404 上——
        // 回放页的「返回」也是打到这条路径上的。
        path: 'pool/records',
        redirect: '/pool',
      },
      {
        // 斗地主大厅：开一桌或按房号进桌。
        // 不设 public：建桌、进桌都要求登录，游客进来只会满屏报错。
        path: 'ddz',
        name: 'DdzLobby',
        component: () => import('@/views/ddz/lobby.vue'),
        meta: { title: '斗地主' },
      },
      {
        // 分享链接：/ddz/join/123456。落在大厅组件上，挂载时自动进桌，
        // 从微信里点开的人不用再手抄六位数字。
        path: 'ddz/join/:code',
        name: 'DdzJoin',
        component: () => import('@/views/ddz/lobby.vue'),
        meta: { title: '加入牌桌' },
      },
    ],
  },
  {
    // 对局页不套 Layout：顶栏与内容区留白在全屏球台里都是干扰，
    // 页面自己画一条窄操作栏就够了。
    //
    // 不设 public：对局连接要带 token 认人，游客连不上只会看到一片黑。
    path: '/pool/match/:id',
    name: 'PoolMatch',
    component: () => import('@/views/pool/match.vue'),
    meta: { title: '台球对局' },
    props: true,
  },
  {
    // 回放页与对局页同理：全屏球台，不套 Layout。
    path: '/pool/replay/:id',
    name: 'PoolReplay',
    component: () => import('@/views/pool/replay.vue'),
    meta: { title: '对局回放' },
    props: true,
  },
  {
    // 观战页：也是全屏球台。与对局页分开一条路由而不是复用它，
    // 因为「能不能操作」决定了整个页面的形态，混在一起每处判断都要多一个分支。
    path: '/pool/watch/:id',
    name: 'PoolWatch',
    component: () => import('@/views/pool/watch.vue'),
    meta: { title: '观战' },
    props: true,
  },
  {
    // 斗地主牌桌：同样不套 Layout。牌桌要占满视口，
    // 顶栏与 20px 内边距都会把桌子挤小，还会让手牌超出可视高度。
    // 观战与坐下是同一个页面：状态里 you = -1 就是观战，
    // 分成两页的话「坐下之后要跳一次地址」，看起来像换了一局。
    path: '/ddz/table/:id',
    name: 'DdzTable',
    component: () => import('@/views/ddz/table.vue'),
    meta: { title: '斗地主牌桌' },
    props: true,
  },
  { path: '/:pathMatch(.*)*', redirect: '/articles' },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  // 后退 / 前进回到上次离开时的高度，打开新页面回顶部。
  // 少了前半条，从详情页返回列表会被甩回列表最顶上，
  // 远看就像整页重新加载了一次——用户说的「大框架也跳转」多半是这个。
  scrollBehavior(_to, _from, savedPosition) {
    if (savedPosition) {
      return savedPosition
    }
    return { top: 0 }
  },
})

// 守卫规则在 guard.ts 里，这里只负责把当前 token 喂给它。
router.beforeEach((to) => guardTarget(to, getToken()))

export default router
