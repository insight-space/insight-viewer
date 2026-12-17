<script setup lang="ts">
const props = defineProps<{
  total: number
  cacheRate: number
  amount: number
  fail: number
}>()

function fmt(n: number): string {
  if (n >= 1e6) return (n / 1e6).toFixed(2) + 'M'
  if (n >= 1e3) return (n / 1e3).toFixed(1) + 'k'
  return String(n)
}
</script>

<template>
  <div class="kpis">
    <div class="kpi">
      <div class="label">总查询</div>
      <div class="value blue">{{ fmt(total) }}</div>
    </div>
    <div class="kpi">
      <div class="label">缓存命中率</div>
      <div class="value cyan">{{ (cacheRate * 100).toFixed(1) }}%</div>
    </div>
    <div class="kpi">
      <div class="label">扣费总额 (¥)</div>
      <div class="value gold">{{ amount.toFixed(2) }}</div>
    </div>
    <div class="kpi">
      <div class="label">失败 / 超时</div>
      <div class="value red">{{ fail }}</div>
    </div>
  </div>
</template>

<style scoped>
.kpis {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 0;
}
.kpi {
  flex: 1;
  display: flex;
  flex-direction: column;
  justify-content: center;
  padding: 0 14px;
  background: rgba(13, 21, 36, 0.72);
  border: 1px solid rgba(53, 208, 255, 0.18);
  border-radius: 6px;
}
.label {
  font-size: 12px;
  color: #7d93ad;
  letter-spacing: 1px;
}
.value {
  font-size: 30px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1.3;
  text-shadow: 0 0 18px currentColor;
}
.value.blue { color: #4da3ff; }
.value.cyan { color: #00e5ff; }
.value.gold { color: #ffc94d; }
.value.red { color: #ff5a6e; }
</style>
