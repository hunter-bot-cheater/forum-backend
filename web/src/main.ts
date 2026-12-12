import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import 'element-plus/dist/index.css'
// 对话组件的样式（Conversations / BubbleList / XSender）。
// 这些组件是 vue-element-plus-x 提供的，样式是它自己的一份，不引就只剩裸 DOM。
import 'vue-element-plus-x/styles/index.css'
import * as ElementPlusIconsVue from '@element-plus/icons-vue'

import App from './App.vue'
import router from './router'
import { prefetchRouteChunks } from './router/prefetch'
import { installScrollHoverGuard } from './utils/scrollHover'
import './styles/index.css'

const app = createApp(App)

// vue3-element-admin 的做法：把全部图标全局注册，页面里直接用 <Document/> 等组件名。
for (const [key, component] of Object.entries(ElementPlusIconsVue)) {
  app.component(key, component)
}

app.use(createPinia())
app.use(router)
app.use(ElementPlus)
app.mount('#app')

// 滚动期间压掉 hover 动效：浏览器滚动时不重算「光标下是哪个元素」，
// 悬浮效果会停在滚动前的那张卡片上。见 utils/scrollHover.ts。
installScrollHoverGuard()

// 等首屏这条路由真正落定之后再预取其它页面的 chunk：
// 提前跑会和当前页的请求抢带宽，首屏反而更慢。
// 挂在这里而不是 App.vue 的 onMounted，是因为它属于「应用启动」而不是「页面逻辑」，
// 放进组件里会让人以为和界面渲染有关系。
void router.isReady().then(() => {
  prefetchRouteChunks(router)
})
