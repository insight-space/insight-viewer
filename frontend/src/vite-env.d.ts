/// <reference types="vite/client" />

// tsc（不含 vue-tsc）无法解析 .vue 单文件组件，提供最小模块声明
declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent<{}, {}, any>
  export default component
}
