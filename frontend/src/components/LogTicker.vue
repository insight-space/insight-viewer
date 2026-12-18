<script setup lang="ts">
import type { PacketEvent } from '../runtime/PacketLayer'

const props = defineProps<{ events: PacketEvent[]; timeZone?: string }>()

const CHANNEL_NAMES: Record<string, string> = {
  XUNFENG: '迅风',
  LANJING: '蓝鲸',
  FEIYU: '飞羽',
  QIANLI: '千里',
  SELF: '自营'
}

function timeOf(ev: PacketEvent): string {
  return new Date(ev.time * 1000).toLocaleTimeString('zh-CN', { hour12: false, timeZone: props.timeZone })
}

function channelName(ev: PacketEvent): string {
  return CHANNEL_NAMES[ev.channel] ?? (ev.cacheHit ? '缓存' : '未知')
}
</script>

<template>
  <div class="ticker">
    <div class="ticker-title">实时事件</div>
    <transition-group name="tick" tag="div" class="list">
      <div v-for="ev in events" :key="ev.queryNo || ev.time" class="row" :class="ev.status">
        <span class="t">{{ timeOf(ev) }}</span>
        <span class="no">{{ ev.queryNo }}</span>
        <span class="ch">{{ channelName(ev) }}</span>
        <span class="prod">{{ ev.product }}</span>
        <span class="rt">{{ ev.responseTime }}ms</span>
        <span class="amt">¥{{ ev.amount.toFixed(2) }}</span>
      </div>
    </transition-group>
  </div>
</template>

<style scoped>
.ticker {
  display: flex;
  gap: 12px;
  padding: 6px 14px;
  min-height: 0;
  align-items: stretch;
}
.ticker-title {
  writing-mode: vertical-lr;
  font-size: 12px;
  color: #7d93ad;
  letter-spacing: 4px;
  flex: none;
}
.list {
  flex: 1;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.row {
  display: grid;
  grid-template-columns: 76px 150px 56px 150px 70px 70px;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: #a8c2dc;
  white-space: nowrap;
}
.row.FAILED,
.row.TIMEOUT {
  color: #ff5a6e;
}
.t { color: #5a7a96; }
.no { color: #7d93ad; overflow: hidden; text-overflow: ellipsis; }
.ch { color: #4da3ff; }
.row.FAILED .ch, .row.TIMEOUT .ch { color: #ff5a6e; }
.rt { text-align: right; }
.amt { text-align: right; color: #ffc94d; }
.tick-enter-active { transition: all 0.3s; }
.tick-enter-from { opacity: 0; transform: translateX(20px); }
</style>
