<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import * as echarts from 'echarts'

const props = defineProps<{ title: string }>()
const emit = defineEmits<{ (e: 'chartClick', params: unknown): void }>()

const el = ref<HTMLDivElement>()
let chart: echarts.ECharts | null = null

onMounted(() => {
  chart = echarts.init(el.value!)
  chart.on('click', (params: unknown) => emit('chartClick', params))
  window.addEventListener('resize', onResize)
})
onBeforeUnmount(() => {
  window.removeEventListener('resize', onResize)
  chart?.dispose()
  chart = null
})

function onResize(): void {
  chart?.resize()
}

defineExpose({
  setOption: (opt: echarts.EChartsOption) => chart?.setOption(opt),
  resize: onResize,
  highlight: (name: string) =>
    chart?.dispatchAction({ type: 'select', name } as never)
})
</script>

<template>
  <div class="panel">
    <div class="panel-title">{{ title }}</div>
    <div ref="el" class="chart"></div>
  </div>
</template>

<style scoped>
.panel {
  flex: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
  background: rgba(13, 21, 36, 0.72);
  border: 1px solid rgba(53, 208, 255, 0.18);
  border-radius: 6px;
  overflow: hidden;
}
.panel-title {
  font-size: 13px;
  color: #9fd8ff;
  padding: 8px 12px 4px;
  letter-spacing: 1px;
  flex: none;
}
.chart {
  flex: 1;
  min-height: 0;
}
</style>
