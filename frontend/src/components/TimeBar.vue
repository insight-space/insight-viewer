<script setup lang="ts">
const specId = defineModel<string>('specId', { required: true })
const props = defineProps<{
  playing: boolean
  done: boolean
  loop: boolean
  speed: number
  duration: number
  progress: number
  vtimeText: string
  indexText: string
  source: string
  loaded: boolean
  specs: { id: string; name: string }[]
  details: string
  warnings: number
  zone?: string
}>()

const emit = defineEmits<{
  (e: 'toggle'): void
  (e: 'pause'): void
  (e: 'seek', frac: number): void
  (e: 'speed', x: number): void
  (e: 'loop', v: boolean): void
  (e: 'pick'): void
  (e: 'demo'): void
}>()

const speeds = [1, 10, 60, 300, 1200, 6000]

function onInput(ev: Event): void {
  if (props.duration > 0) emit('seek', (ev.target as HTMLInputElement).valueAsNumber / props.duration)
}
</script>

<template>
  <div class="timebar">
    <select v-if="specs.length" v-model="specId" class="speed spec" aria-label="文件数据规范" title="下次打开文件时使用的数据规范">
      <option value="">云港兼容模式</option>
      <option v-for="s in specs" :key="s.id" :value="s.id">{{ s.name }}</option>
    </select>
    <button class="file-btn" :class="{ loaded }" title="选择日志文件（CSV / TSV / JSONL / 文本日志）" @click="emit('pick')">
      {{ loaded ? '↻ 更换日志' : '⬆ 打开日志' }}
    </button>
    <button class="demo-btn" title="内置演示数据（约 3000 条，无需日志文件）" @click="emit('demo')">⚡ 演示数据</button>
    <button class="play" :disabled="!loaded" @click="emit('toggle')">
      {{ playing ? '❚❚ 暂停' : done ? '↻ 重播' : '▶ 播放' }}
    </button>
    <select class="speed" :value="speed" @change="emit('speed', Number(($event.target as HTMLSelectElement).value))">
      <option v-for="s in speeds" :key="s" :value="s">{{ s }}×</option>
    </select>
    <button class="loop" :class="{ on: loop }" :disabled="!loaded" title="播完自动重播" @click="emit('loop', !loop)">
      ↻ 循环
    </button>
    <span class="time">{{ vtimeText }}</span>
    <input
      class="slider"
      type="range"
      min="0"
      :max="Math.max(1, duration)"
      step="1"
      :value="Math.round(progress * Math.max(1, duration))"
      :disabled="!loaded || duration === 0"
      @pointerdown="emit('pause')"
      @input="onInput"
    />
    <span class="index">{{ indexText }}</span>
    <span v-if="zone" class="zone">{{ zone }}</span>
    <span v-if="warnings" class="warnings" :title="details">{{ warnings }} 条提示</span>
    <span class="source" :title="details">{{ source }}</span>
  </div>
</template>

<style scoped>
.timebar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 14px;
  background: rgba(13, 21, 36, 0.85);
  border-top: 1px solid rgba(53, 208, 255, 0.18);
}
.file-btn {
  font-size: 13px;
  color: #9fd8ff;
  background: transparent;
  border: 1px solid rgba(53, 208, 255, 0.4);
  border-radius: 4px;
  padding: 4px 12px;
  cursor: pointer;
  white-space: nowrap;
}
.file-btn:hover {
  background: rgba(53, 208, 255, 0.12);
}
.file-btn.loaded {
  color: #5a7a96;
}
.demo-btn {
  font-size: 13px;
  color: #ffc94d;
  background: transparent;
  border: 1px solid rgba(255, 201, 77, 0.4);
  border-radius: 4px;
  padding: 4px 12px;
  cursor: pointer;
  white-space: nowrap;
}
.demo-btn:hover {
  background: rgba(255, 201, 77, 0.12);
}
.play {
  width: 86px;
  font-size: 13px;
  color: #e6f4ff;
  background: rgba(53, 208, 255, 0.16);
  border: 1px solid rgba(53, 208, 255, 0.4);
  border-radius: 4px;
  padding: 4px 0;
  cursor: pointer;
}
.play:disabled {
  opacity: 0.35;
  cursor: default;
}
.speed {
  width: 76px;
  background: #0d1524;
  color: #9fd8ff;
  border: 1px solid rgba(53, 208, 255, 0.3);
  border-radius: 4px;
  padding: 4px;
}
.loop {
  font-size: 13px;
  color: #7d93ad;
  background: transparent;
  border: 1px solid rgba(53, 208, 255, 0.3);
  border-radius: 4px;
  padding: 4px 10px;
  cursor: pointer;
  white-space: nowrap;
}
.loop.on {
  color: #00e5ff;
  border-color: rgba(0, 229, 255, 0.6);
  background: rgba(0, 229, 255, 0.1);
}
.loop:disabled {
  opacity: 0.35;
  cursor: default;
}
.time {
  font-size: 13px;
  font-variant-numeric: tabular-nums;
  color: #00e5ff;
  min-width: 102px;
  text-align: center;
}
.slider {
  flex: 1;
  accent-color: #35d0ff;
  height: 4px;
  cursor: pointer;
}
.index {
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: #7d93ad;
  white-space: nowrap;
}
.speed.spec { width: 125px; }
.zone, .warnings { font-size: 12px; white-space: nowrap; color: #9fd8ff; }
.warnings { color: #ffc94d; cursor: help; }
.slider { min-width: 64px; }
@media (max-width: 1250px) { .timebar { flex-wrap: wrap; gap: 6px; } }
.source {
  font-size: 12px;
  color: #5a7a96;
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
