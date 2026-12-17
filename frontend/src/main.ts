import { createApp } from 'vue'
import '@wailsio/runtime' // 副作用导入：启用 --wails-draggable 拖拽/边缘 resize
import App from './App.vue'

createApp(App).mount('#app')
