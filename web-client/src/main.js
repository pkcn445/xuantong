import { createApp } from 'vue'
import ElementPlus from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import 'element-plus/dist/index.css'
import 'element-plus/theme-chalk/dark/css-vars.css'
import '@/styles/element-dark.css'
import '@/styles/global.css'
import App from './App.vue'
import router from './router'
import store from './store'
import { installIcons } from './icons'

const app = createApp(App)

app.use(ElementPlus, { size: 'small', zIndex: 3000, locale: zhCn })
installIcons(app)
app.use(router)
app.use(store)

app.mount('#app')
