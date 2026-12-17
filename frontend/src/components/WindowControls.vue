<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { Window, Events } from '@wailsio/runtime'

/**
 * Windows/Linux 自定义窗口控制按钮（mac 保留原生交通灯，不渲染）。
 * 最大化状态经 common:WindowMaximise / WindowUnMaximise / WindowRestore 事件同步。
 */
const isMac = navigator.userAgent.includes('Mac')
const maximised = ref(false)
const offs: Array<() => void> = []

onMounted(async () => {
  try {
    maximised.value = await Window.IsMaximised()
  } catch {
    /* 非 wails 环境（纯浏览器调试）忽略 */
  }
  offs.push(
    Events.On('common:WindowMaximise', () => (maximised.value = true)),
    Events.On('common:WindowUnMaximise', () => (maximised.value = false)),
    Events.On('common:WindowRestore', () => (maximised.value = false)),
  )
})
onBeforeUnmount(() => offs.forEach(off => off()))
</script>

<template>
  <div v-if="!isMac" class="win-controls">
    <button class="wc" title="最小化" @click="Window.Minimise()">
      <span class="ic ic-min" />
    </button>
    <button class="wc" :title="maximised ? '还原' : '最大化'" @click="Window.ToggleMaximise()">
      <span class="ic" :class="maximised ? 'ic-restore' : 'ic-max'" />
    </button>
    <button class="wc wc-close" title="关闭" @click="Window.Close()">
      <span class="ic ic-close" />
    </button>
  </div>
</template>

<style scoped>
.win-controls {
  display: flex;
  align-items: stretch;
  align-self: stretch;
  margin-left: 6px;
  margin-right: -16px; /* 吃掉 header 右侧 padding，按钮贴窗口右缘 */
  --wails-draggable: no-drag;
}
.wc {
  width: 46px;
  border: 0;
  background: transparent;
  cursor: default;
  display: flex;
  align-items: center;
  justify-content: center;
  color: #a8c2dc;
}
.wc:hover {
  background: rgba(53, 208, 255, 0.12);
}
.wc-close:hover {
  background: #c42b1c;
  color: #fff;
}
.ic {
  width: 12px;
  height: 12px;
  background-color: currentColor;
}
.ic-min {
  -webkit-mask: url('../assets/icons/minimize.svg') center / contain no-repeat;
  mask: url('../assets/icons/minimize.svg') center / contain no-repeat;
}
.ic-max {
  -webkit-mask: url('../assets/icons/maximize.svg') center / contain no-repeat;
  mask: url('../assets/icons/maximize.svg') center / contain no-repeat;
}
.ic-restore {
  -webkit-mask: url('../assets/icons/restore.svg') center / contain no-repeat;
  mask: url('../assets/icons/restore.svg') center / contain no-repeat;
}
.ic-close {
  -webkit-mask: url('../assets/icons/close.svg') center / contain no-repeat;
  mask: url('../assets/icons/close.svg') center / contain no-repeat;
}
</style>
