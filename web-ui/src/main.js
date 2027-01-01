import { createApp } from 'vue'
import { createPinia } from 'pinia'
// 必须先于 tokens.css 引入：懒加载页面会再次注入 base.css（:root 里的默认主色），
// 提前引入后 Vite 会去重，保证 tokens.css 的主色覆盖不被 Element Plus 默认蓝覆盖。
import 'element-plus/theme-chalk/base.css'
import './styles/tokens.css'
import './styles/transitions.css'
import router from './router'
import App from './App.vue'

const app = createApp(App)
const pinia = createPinia()

app.use(pinia)
app.use(router)

app.mount('#app')
