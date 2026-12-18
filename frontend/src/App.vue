<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import * as echarts from 'echarts'
import { Events } from '@wailsio/runtime'
import * as SceneService from '../bindings/insight/viewer/internal/scene/service'
import * as ImportSceneService from '../bindings/insight/viewer/importsceneservice'
import * as LogReplay from '../bindings/insight/viewer/internal/logreplay/service'
import { ToggleFullscreen } from '../bindings/insight/viewer/windowservice'
import type { SceneMeta } from '../bindings/insight/viewer/internal/scene/models'
import type { BatchStats, FeedInfo } from '../bindings/insight/viewer/internal/logreplay/models'
import type { SceneTwin } from './viewer/types'
import type { PacketEvent } from './viewer/PacketLayer'
import { Viewer3D } from './viewer/Viewer3D'
import ChartPanel from './components/ChartPanel.vue'
import KpiCards from './components/KpiCards.vue'
import TimeBar from './components/TimeBar.vue'
import LogTicker from './components/LogTicker.vue'
import WindowControls from './components/WindowControls.vue'

const CHANNEL_NAMES: Record<string, string> = {
  XUNFENG: '迅风',
  LANJING: '蓝鲸',
  FEIYU: '飞羽',
  QIANLI: '千里',
  SELF: '自营'
}
const SCENE_KEY = 'insight-viewer:scene'

const el3d = ref<HTMLDivElement>()
const pieRef = ref<InstanceType<typeof ChartPanel>>()
const gaugeRef = ref<InstanceType<typeof ChartPanel>>()
const trendRef = ref<InstanceType<typeof ChartPanel>>()
const custRef = ref<InstanceType<typeof ChartPanel>>()

let viewer: Viewer3D | null = null
let offTick: (() => void) | null = null

const sceneList = ref<SceneMeta[]>([])
const sceneId = ref('')
const sceneName = ref('场景加载中…')
const sceneError = ref('')
const selectedName = ref('')

// ---------- 回放状态与统计 ----------
const feedInfo = ref<FeedInfo | null>(null)
const playing = ref(false)
const done = ref(false)
const loop = ref(false)
const progress = ref(0)
const vtimeText = ref('--:--:--')
const indexText = ref('0/0')
const emptyKpi = () => ({ total: 0, success: 0, cache: 0, amountCents: 0, fail: 0, pending: 0 })
const kpi = ref(emptyKpi())
const tickerEvents = ref<PacketEvent[]>([])

const channelCount = new Map<string, number>() // 渠道 → 查询数（含缓存命中归"缓存"）
const qpmBuckets: [number, number][] = [] // [minuteUnix, count] 事件顺序到达，增量累计
const customerStat = new Map<string, number>()
let chartsDirty = false
let chartFlushTimer: ReturnType<typeof setInterval> | null = null

// 渠道 → 料仓 twin（联动聚焦用），场景加载后建立
const channelTwin = new Map<string, string>()
const nameTwin = new Map<string, string>()

/** 导入场景包（.iscene）：解包入数据根后刷新列表并切换到新场景（成功以切换场景为反馈，失败走 sceneError） */
const importingScene = ref(false)
async function importScene(): Promise<void> {
  importingScene.value = true
  sceneError.value = ''
  try {
    const sceneID = await ImportSceneService.Import()
    if (sceneID) {
      const list = (await SceneService.List()) ?? []
      sceneList.value = list
      if (list.some(s => s.id === sceneID)) await switchScene(sceneID)
    }
  } catch (e) {
    sceneError.value = '场景导入失败：' + (e as Error).message
  } finally {
    importingScene.value = false
  }
}

// ---------- 场景加载 ----------
onMounted(async () => {
  viewer = new Viewer3D(el3d.value!, {
    onSelect: onViewerSelect,
    onError: msg => (sceneError.value = msg)
  })
  // Go 每 100ms 推送本拍全量统计和有限的可视化样本。
  offTick = Events.On('logreplay:tick', ev => {
    onBatch(ev.data as TickPayload)
  })
  try {
    const list = (await SceneService.List()) ?? []
    sceneList.value = list
    if (!list.length) throw new Error('insight-data/scenes 下无可用场景')
    const saved = localStorage.getItem(SCENE_KEY) ?? ''
    sceneId.value = list.some(s => s.id === saved) ? saved : list[0].id
    await switchScene(sceneId.value)
  } catch (e) {
    sceneError.value = '场景加载失败：' + (e as Error).message
  }
})

onBeforeUnmount(() => {
  offTick?.()
  if (chartFlushTimer) clearInterval(chartFlushTimer)
  viewer?.dispose()
})

/** 切换场景：重载 twins 并停掉当前回放 */
async function switchScene(id: string): Promise<void> {
  sceneId.value = id
  localStorage.setItem(SCENE_KEY, id)
  try {
    const detail = await SceneService.Get(id)
    sceneName.value = detail.doc.project || detail.meta.name
    const twins = (detail.doc.twins ?? []) as SceneTwin[]
    channelTwin.clear()
    nameTwin.clear()
    registerTwinNames(twins)
    for (const t of twins) {
      for (const [code, name] of Object.entries(CHANNEL_NAMES)) {
        if (t.name.includes(name)) channelTwin.set(code, t.id)
      }
    }
    await viewer!.loadScene(twins)
    viewer!.fitAll()
    if (!chartFlushTimer) initCharts()
    await LogReplay.Unload()
    feedInfo.value = null
    playing.value = false
    done.value = false
    progress.value = 0
    resetStats()
    sceneError.value = ''
  } catch (e) {
    sceneError.value = '场景加载失败：' + (e as Error).message
  }
}

// ---------- 日志导入（原生对话框 / 演示数据） ----------
async function pickAndLoad(): Promise<void> {
  try {
    const path = await LogReplay.PickFile()
    if (!path) return // 用户取消
    await applyFeed(await LogReplay.LoadFile(path))
  } catch (e) {
    sceneError.value = '日志加载失败：' + (e as Error).message
  }
}

async function demoFeed(): Promise<void> {
  try {
    await applyFeed(await LogReplay.DemoFeed())
  } catch (e) {
    sceneError.value = '演示数据失败：' + (e as Error).message
  }
}

async function applyFeed(info: FeedInfo): Promise<void> {
  resetStats()
  feedInfo.value = info
  vtimeText.value = fmtTime(info.startTime)
  await LogReplay.SetSpeed(300)
  await LogReplay.Start()
}

function resetStats(snapshot?: BatchStats | null): void {
  kpi.value = emptyKpi()
  channelCount.clear()
  qpmBuckets.length = 0
  customerStat.clear()
  tickerEvents.value = []
  viewer?.clearPackets()
  done.value = false
  if (snapshot) accumulate(snapshot)
  updateCharts()
}

// ---------- 回放批次：3D 脉冲 + 统计增量 ----------
interface TickPayload {
  stats: BatchStats
  events?: PacketEvent[] | null
  virtualTime: number
  index: number
  total: number
  playing: boolean
  done: boolean
  looped?: boolean
}

function onBatch(p: TickPayload): void {
  playing.value = p.playing
  done.value = p.done
  if (p.looped) {
    // 循环回绕：尾批脉冲照放（自然消散），累计统计清零重新累计
    resetStats()
    viewer?.feedPackets(p.events ?? [])
  } else {
    progress.value = p.total > 0 ? p.index / p.total : 0
    vtimeText.value = fmtTime(p.virtualTime)
    indexText.value = `${p.index}/${p.total}`
    if (p.stats.total) {
      accumulate(p.stats)
      chartsDirty = true
    }
    viewer?.feedPackets(p.events ?? [])
    if (p.events?.length) {
      tickerEvents.value = [...p.events.slice(-8), ...tickerEvents.value].slice(0, 8)
    }
  }
}

function mergeCounts(target: Map<string, number>, counts: Partial<Record<string, number>>): void {
  for (const [key, count] of Object.entries(counts)) {
    if (count) target.set(key, (target.get(key) ?? 0) + count)
  }
}

function accumulate(stats: BatchStats): void {
  kpi.value.total += stats.total
  kpi.value.success += stats.success
  kpi.value.cache += stats.cache
  kpi.value.amountCents += stats.amountCents
  kpi.value.fail += stats.fail
  kpi.value.pending += stats.pending
  mergeCounts(channelCount, stats.channels)
  mergeCounts(customerStat, stats.customers)
  for (const { minute, count } of stats.minutes) {
    const last = qpmBuckets[qpmBuckets.length - 1]
    if (last && last[0] === minute) last[1] += count
    else qpmBuckets.push([minute, count])
  }
}

function fmtTime(unix: number): string {
  return new Date(unix * 1000).toLocaleTimeString('zh-CN', { hour12: false })
}

// ---------- 图表 ----------
const AXIS = { axisLabel: { color: '#7d93ad' }, axisLine: { lineStyle: { color: '#233450' } }, splitLine: { lineStyle: { color: 'rgba(35,52,80,0.6)' } } }

function initCharts(): void {
  updateCharts()
  chartFlushTimer = setInterval(() => {
    if (chartsDirty) {
      chartsDirty = false
      updateCharts()
    }
  }, 400)
}

function updateCharts(): void {
  // 渠道分布饼图
  const pieData = [...channelCount.entries()]
    .filter(([, n]) => n > 0)
    .map(([k, n]) => ({ name: k === '__CACHE__' ? '缓存命中' : k === '__UNKNOWN__' ? '未知渠道' : CHANNEL_NAMES[k] ?? k, value: n }))
  pieRef.value?.setOption({
    color: ['#4da3ff', '#00e5ff', '#6ee7a0', '#ffc94d', '#b58cff', '#ff8f6b'],
    tooltip: { trigger: 'item', textStyle: { color: '#cfe3f5' } },
    series: [
      {
        type: 'pie',
        radius: ['40%', '68%'],
        center: ['50%', '52%'],
        selectedMode: 'single',
        label: { color: '#a8c2dc', fontSize: 11 },
        itemStyle: { borderColor: '#0b1220', borderWidth: 2 },
        data: pieData
      }
    ]
  })

  // 缓存命中率仪表盘
  const rate = kpi.value.total ? kpi.value.cache / kpi.value.total : 0
  gaugeRef.value?.setOption({
    series: [
      {
        type: 'gauge',
        radius: '88%',
        center: ['50%', '58%'],
        startAngle: 200,
        endAngle: -20,
        min: 0,
        max: 100,
        progress: { show: true, width: 10, itemStyle: { color: '#00e5ff' } },
        axisLine: { lineStyle: { width: 10, color: [[1, 'rgba(53,208,255,0.15)']] } },
        axisTick: { show: false },
        splitLine: { show: false },
        axisLabel: { show: false },
        pointer: { show: false },
        detail: {
          valueAnimation: true,
          formatter: '{value}%',
          color: '#00e5ff',
          fontSize: 26,
          offsetCenter: [0, '8%']
        },
        data: [{ value: +(rate * 100).toFixed(1) }]
      }
    ]
  })

  // QPM 每分钟查询量趋势
  trendRef.value?.setOption({
    grid: { left: 10, right: 12, top: 16, bottom: 4, containLabel: true },
    tooltip: { trigger: 'axis', textStyle: { color: '#cfe3f5' } },
    xAxis: {
      type: 'category',
      data: qpmBuckets.map(([m]) => new Date(m * 60000).toLocaleTimeString('zh-CN', { hour12: false, minute: '2-digit', hour: '2-digit' })),
      ...AXIS
    },
    yAxis: { type: 'value', ...AXIS },
    series: [
      {
        type: 'line',
        data: qpmBuckets.map(([, n]) => n),
        smooth: true,
        symbol: qpmBuckets.length === 1 ? 'circle' : 'none',
        symbolSize: 7,
        itemStyle: { color: '#4da3ff' },
        label: { show: qpmBuckets.length === 1, position: 'bottom', color: '#cfe3f5' },
        lineStyle: { color: '#4da3ff', width: 1.5 },
        areaStyle: { color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
          { offset: 0, color: 'rgba(77,163,255,0.35)' },
          { offset: 1, color: 'rgba(77,163,255,0)' }
        ]) }
      }
    ]
  })

  // 客户查询 TOP
  const top = [...customerStat.entries()].sort((a, b) => b[1] - a[1]).slice(0, 6)
  custRef.value?.setOption({
    grid: { left: 40, right: 18, top: 8, bottom: 20 },
    tooltip: { trigger: 'axis', textStyle: { color: '#cfe3f5' } },
    xAxis: { type: 'value', ...AXIS },
    yAxis: { type: 'category', data: top.map(([id]) => `客户${id}`).reverse(), ...AXIS, splitLine: { show: false } },
    series: [
      {
        type: 'bar',
        data: top.map(([, n]) => n).reverse(),
        barWidth: 9,
        itemStyle: { color: '#6ee7a0', borderRadius: 2 }
      }
    ]
  })
}

// ---------- 2D ↔ 3D 联动 ----------
/** 图表点击渠道名 → 聚焦 3D 对应料仓 */
function onPieClick(params: unknown): void {
  const name = (params as { name?: string }).name ?? ''
  for (const [code, chName] of Object.entries(CHANNEL_NAMES)) {
    if (name === chName) {
      const twinId = channelTwin.get(code)
      if (twinId) {
        viewer?.select(twinId)
        viewer?.focus(twinId)
        selectedName.value = `上游渠道·${chName}`
      }
      return
    }
  }
  if (name === '缓存命中') {
    focusByName('Redis') // 缓存命中聚焦 Redis 缓存节点
  }
}

/** 按站点名关键字聚焦 3D 对象（联动） */
function focusByName(keyword: string): void {
  for (const [name, id] of nameTwin) {
    if (name.includes(keyword)) {
      viewer?.select(id)
      viewer?.focus(id)
      selectedName.value = name
      return
    }
  }
}

/** 3D 点击站点 → 选中态同步 */
function onViewerSelect(id: string | null): void {
  if (!id) {
    selectedName.value = ''
    return
  }
  for (const [name, tid] of nameTwin) {
    if (tid === id) {
      selectedName.value = name
      return
    }
  }
  selectedName.value = `对象 ${id}`
}

/** 记录站点名 → twin id（联动定位） */
function registerTwinNames(twins: SceneTwin[]): void {
  for (const t of twins) nameTwin.set(t.name, t.id)
}

// ---------- 回放控制（Go logreplay 绑定） ----------
async function onToggle(): Promise<void> {
  if (!feedInfo.value) return
  if (playing.value) await LogReplay.Pause()
  else await LogReplay.Start()
}

async function onSeek(frac: number): Promise<void> {
  const state = await LogReplay.Seek(frac)
  resetStats(state.stats)
}

async function onSpeed(x: number): Promise<void> {
  await LogReplay.SetSpeed(x)
}

async function onLoop(v: boolean): Promise<void> {
  loop.value = v
  await LogReplay.SetLoop(v)
}

/** 沉浸全屏（wails 窗口级，无边框） */
function toggleFullscreen(): void {
  ToggleFullscreen()
}
</script>

<template>
  <div class="screen">
    <header class="head" style="--wails-draggable: drag">
      <div class="brand">
        <span class="logo">◈</span>
        <span class="title">Insight Viewer</span>
        <span class="sub">数字孪生大屏</span>
      </div>
      <div class="mid">
        <select v-model="sceneId" class="scene-select" title="切换场景" @change="switchScene(sceneId)">
          <option v-for="s in sceneList" :key="s.id" :value="s.id">{{ s.name }}（{{ s.twinCount }} 孪生体）</option>
        </select>
        <button class="fs import-btn" :disabled="importingScene" title="导入场景包（.iscene）" @click="importScene">
          {{ importingScene ? '…' : '⬒ 导入' }}
        </button>
        <span v-if="selectedName" class="selected">◈ {{ selectedName }}</span>
        <span v-if="sceneError" class="err">{{ sceneError }}</span>
      </div>
      <div class="spacer"></div>
      <button class="fs" title="全屏" @click="toggleFullscreen">⤢</button>
      <WindowControls />
    </header>
    <main class="body">
      <aside class="col left">
        <KpiCards v-bind="kpi" />
      </aside>
      <section class="center">
        <div ref="el3d" class="canvas-host"></div>
        <div v-if="!feedInfo" class="empty-hint">点击下方「打开日志」选择查询日志开始回放，或试试「演示数据」</div>
      </section>
      <aside class="col right">
        <ChartPanel ref="pieRef" title="渠道分布" @chart-click="onPieClick" />
        <ChartPanel ref="gaugeRef" title="缓存命中率" />
        <ChartPanel ref="trendRef" title="每分钟查询量" />
        <ChartPanel ref="custRef" title="客户查询 TOP" />
      </aside>
    </main>
    <footer class="foot">
      <LogTicker :events="tickerEvents" />
    </footer>
    <TimeBar
      :playing="playing"
      :done="done"
      :loop="loop"
      :progress="progress"
      :vtime-text="vtimeText"
      :index-text="indexText"
      :source="feedInfo?.source ?? ''"
      :loaded="!!feedInfo"
      @toggle="onToggle"
      @seek="onSeek"
      @speed="onSpeed"
      @loop="onLoop"
      @pick="pickAndLoad"
      @demo="demoFeed"
    />
  </div>
</template>

<style>
html, body, #app { height: 100%; margin: 0; }
* { box-sizing: border-box; }
.screen {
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
.brand { display: flex; align-items: baseline; gap: 8px; }
.logo { color: #35d0ff; font-size: 18px; }
.title { font-size: 17px; font-weight: 700; letter-spacing: 2px; }
.sub { font-size: 12px; color: #7d93ad; letter-spacing: 2px; }
.mid { display: flex; gap: 14px; align-items: center; min-width: 0; }
.scene-select {
  --wails-draggable: no-drag;
  max-width: 240px;
  background: #0d1524;
  color: #9fd8ff;
  border: 1px solid rgba(53, 208, 255, 0.3);
  border-radius: 4px;
  padding: 4px 8px;
  font-size: 13px;
  cursor: pointer;
}
.selected { font-size: 13px; color: #00e5ff; white-space: nowrap; }
.import-btn {
  width: auto;
  padding: 0 10px;
  font-size: 12.5px;
  color: #9fd8ff;
  white-space: nowrap;
}
.import-btn:disabled { opacity: 0.5; cursor: wait; }
.err { font-size: 12px; color: #ff5a6e; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.spacer { flex: 1; }
.fs {
  --wails-draggable: no-drag;
  width: 34px; height: 30px;
  color: #9fd8ff; background: transparent;
  border: 1px solid rgba(53, 208, 255, 0.3); border-radius: 4px;
  cursor: pointer;
}
.body { flex: 1; display: flex; min-height: 0; gap: 10px; padding: 10px; }
.col { display: flex; flex-direction: column; gap: 10px; min-height: 0; }
.left { width: 200px; flex: none; }
.right { width: 320px; flex: none; }
.center { flex: 1; position: relative; min-width: 0; border-radius: 6px; border: 1px solid rgba(53, 208, 255, 0.18); overflow: hidden; }
.canvas-host { width: 100%; height: 100%; }
.empty-hint {
  position: absolute; inset: 0;
  display: flex; align-items: center; justify-content: center;
  font-size: 16px; letter-spacing: 2px;
  pointer-events: none;
  color: rgba(165, 190, 215, 0.45);
  background: rgba(8, 16, 32, 0.35);
}
.foot {
  flex: none;
  height: 150px;
  border-top: 1px solid rgba(53, 208, 255, 0.12);
  background: rgba(13, 21, 36, 0.6);
  overflow: hidden;
}
</style>
