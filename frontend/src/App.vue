<script setup lang="ts">
import WindowControls from './components/WindowControls.vue'
</script>

<template>
  <div class="shell">
    <header class="head" style="--wails-draggable: drag">
      <span class="logo">◈</span>
      <span class="title">Insight Viewer</span>
      <span class="sub">数字孪生大屏</span>
      <span class="spacer"></span>
      <WindowControls />
    </header>
    <main class="body">大屏建设中……（骨架阶段）</main>
  </div>
</template>

<style>
html, body, #app { height: 100%; margin: 0; }
* { box-sizing: border-box; }
.shell {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #081020;
  color: #cfe3f5;
  font-family: 'Segoe UI', 'Microsoft YaHei', sans-serif;
  overflow: hidden;
}
.head {
  flex: none;
  height: 48px;
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 0 16px;
  background: linear-gradient(180deg, rgba(20, 33, 56, 0.9), rgba(13, 21, 36, 0.6));
  border-bottom: 1px solid rgba(53, 208, 255, 0.2);
}
.logo { color: #35d0ff; font-size: 18px; }
.title { font-size: 17px; font-weight: 700; letter-spacing: 2px; }
.sub { font-size: 12px; color: #7d93ad; letter-spacing: 2px; }
.spacer { flex: 1; }
.body {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  letter-spacing: 2px;
  color: rgba(165, 190, 215, 0.45);
}
</style>
