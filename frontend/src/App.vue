<script setup lang="ts">
import { computed, ref, onMounted, onBeforeUnmount, nextTick } from 'vue'
import * as echarts from 'echarts'
import { Events } from '@wailsio/runtime'
import * as SceneService from '../bindings/insight/viewer/internal/scene/service'
import * as ImportSceneService from '../bindings/insight/viewer/importsceneservice'
import * as LogReplay from '../bindings/insight/viewer/internal/logreplay/service'
import { ToggleFullscreen } from '../bindings/insight/viewer/windowservice'
import type { SceneMeta } from '../bindings/insight/viewer/internal/scene/models'
import { clockText, isQuery, recordText, sourceDetails } from './replay'
import type { BatchStats, FeedInfo, SpecChoice, State } from '../bindings/insight/viewer/internal/logreplay/models'
import type { SceneDoc, SceneTwin } from './runtime/types'
import type { PacketEvent } from './runtime/PacketLayer'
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
const renderError = ref('')
let savedCamera: SceneDoc['camera']
const selectedName = ref('')

// ---------- 回放状态与统计 ----------
const feedInfo = ref<FeedInfo | null>(null)
const specChoices = ref<SpecChoice[]>([])
const specId = ref('')
const queryFeed = computed(() => isQuery(feedInfo.value))
const record = ref('')
const durationMs = computed(() => {
  const feed = feedInfo.value
  return feed ? (feed.endTimeMs ?? feed.endTime * 1000) - (feed.startTimeMs ?? feed.startTime * 1000) : 0
})
const playing = ref(false)
const done = ref(false)
const loop = ref(false)
const speed = ref(300)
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
let sceneEpoch = 0
let generation = 0
let cursorIndex = 0
let cursorTime = 0
let replayQueue = Promise.resolve()

// 渠道 → 料仓 twin（联动聚焦用），场景加载后建立
const channelTwin = new Map<string, string>()
const nameTwin = new Map<string, string>()

/** 导入展示包（.iscene）：解包入数据根后刷新列表并切换到新场景（成功以切换场景为反馈，失败走 sceneError） */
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
    sceneError.value = '展示包导入失败：' + (e as Error).message
  } finally {
    importingScene.value = false
  }
}

// ---------- 场景加载 ----------
onMounted(async () => {
  viewer = new Viewer3D(el3d.value!, { onSelect: onViewerSelect })
  // Go 每 100ms 推送本拍全量统计和有限的可视化样本。
  offTick = Events.On('logreplay:tick', ev => {
    void runReplay(() => onBatch(ev.data as TickPayload), true)
  })
  await loadInitialScene()
})

async function loadInitialScene(): Promise<void> {
  try {
    const list = (await SceneService.List()) ?? []
    sceneList.value = list
    if (!list.length) {
      specChoices.value = await LogReplay.ReplaySpecs() ?? []
      sceneError.value = '暂无场景，请导入 .iscene 展示包'
      if (!chartFlushTimer) initCharts()
      return
    }
    const saved = localStorage.getItem(SCENE_KEY) ?? ''
    sceneId.value = list.some(s => s.id === saved) ? saved : list[0].id
    await switchScene(sceneId.value)
  } catch (e) {
    sceneError.value = '场景加载失败：' + (e as Error).message
  }
}

onBeforeUnmount(() => {
  offTick?.()
  sceneEpoch++
  void unloadFeed()
  if (chartFlushTimer) clearInterval(chartFlushTimer)
  viewer?.dispose()
})

/** 切换场景：重载 twins 并停掉当前回放 */
async function switchScene(id: string): Promise<void> {
  const epoch = ++sceneEpoch
  viewer?.clearScene()
  savedCamera = undefined
  renderError.value = sceneError.value = selectedName.value = ''
  channelTwin.clear()
  nameTwin.clear()
  feedInfo.value = null
  specId.value = record.value = ''
  specChoices.value = []
  cursorIndex = cursorTime = 0
  playing.value = done.value = false
  progress.value = 0
  indexText.value = '0/0'
  vtimeText.value = '--:--:--'
  resetStats()
  sceneId.value = id
  try {
    await unloadFeed()
    if (epoch !== sceneEpoch) return
    const detail = await SceneService.Get(id)
    if (epoch !== sceneEpoch) return
    localStorage.setItem(SCENE_KEY, id)
    sceneName.value = detail.doc.project || detail.meta.name
    const doc = detail.doc as unknown as SceneDoc
    const choices = await LogReplay.ReplaySpecs()
    if (epoch !== sceneEpoch) return
    specChoices.value = choices ?? []
    const matches = specChoices.value.filter(c => doc.specs?.some(s => s.id === c.id))
    if (matches.length === 1) specId.value = matches[0].id
    const twins = doc.twins ?? []
    savedCamera = doc.camera
    registerTwinNames(twins)
    for (const t of twins) {
      for (const [code, name] of Object.entries(CHANNEL_NAMES)) {
        if (t.name.includes(name)) channelTwin.set(code, t.id)
      }
    }
    const errors = await viewer!.loadScene(doc)
    if (epoch !== sceneEpoch) return
    renderError.value = errors.join('；')
    if (!chartFlushTimer) initCharts()
  } catch (e) {
    if (epoch === sceneEpoch) sceneError.value = '场景加载失败：' + (e as Error).message
  }
}

// ---------- 日志导入（原生对话框 / 演示数据） ----------
async function pickAndLoad(): Promise<void> {
  const epoch = sceneEpoch
  try {
    const path = await LogReplay.PickFile()
    if (!path || epoch !== sceneEpoch) return
    const id = specId.value
    await loadFeed(() => id ? LogReplay.LoadSpecFile(path, id) : LogReplay.LoadFile(path))
  } catch (e) {
    sceneError.value = '日志加载失败：' + (e as Error).message
  }
}

function demoFeed(): Promise<void> {
  return loadFeed(() => LogReplay.DemoFeed())
}

function unloadFeed(): Promise<void> {
  // Unload 没有回放快照，忽略桌面绑定返回的占位值。
  return runReplay(async () => { await LogReplay.Unload() })
}

function loadFeed(load: () => Promise<FeedInfo | null>): Promise<void> {
  const epoch = sceneEpoch
  return runReplay(async () => {
    const info = await load()
    if (!info || epoch !== sceneEpoch) return
    sceneError.value = ''
    return LogReplay.Start()
  }, true)
}

function resetStats(snapshot?: BatchStats | null, clearSamples = true): void {
  kpi.value = emptyKpi()
  channelCount.clear()
  qpmBuckets.length = 0
  customerStat.clear()
  if (clearSamples) {
    tickerEvents.value = []
    viewer?.clearPackets()
  }
  if (snapshot && queryFeed.value) accumulate(snapshot)
  chartsDirty = false
  updateCharts()
}

// ---------- 回放批次：3D 脉冲 + 统计增量 ----------
interface TickPayload {
  generation: number
  stats: BatchStats
  events?: PacketEvent[] | null
  current?: State['current']
  virtualTimeMs: number
  virtualTime: number
  index: number
  total: number
  playing: boolean
  done: boolean
  looped?: boolean
}

function displayCursor(p: TickPayload | State): void {
  generation = p.generation
  cursorIndex = p.index
  cursorTime = p.virtualTimeMs ?? p.virtualTime * 1000
  playing.value = p.playing
  done.value = p.done
  const feed = feedInfo.value!
  const start = feed.startTimeMs ?? feed.startTime * 1000
  progress.value = durationMs.value > 0 ? (cursorTime - start) / durationMs.value : Number(p.index === p.total)
  vtimeText.value = clockText(cursorTime, feed.timeZone)
  record.value = recordText(p.current)
  indexText.value = `${p.index}/${p.total}`
  viewer?.setPacketsPaused(!p.playing && !p.done)
}

// 命令与推送共用队列，避免暂停、拖动或载入中的异步回包覆盖新游标。
function runReplay(work: () => void | Promise<State | void>, clearSamples = false): Promise<void> {
  const epoch = sceneEpoch
  replayQueue = replayQueue.then(async () => {
    if (epoch !== sceneEpoch) return
    const state = await work()
    if (!state || epoch !== sceneEpoch || state.generation < generation) return
    speed.value = state.speed
    loop.value = state.loop
    if (!state.feed || !state.stats) return
    const changed = queryFeed.value !== isQuery(state.feed)
    feedInfo.value = state.feed
    if (changed) await nextTick()
    if (epoch !== sceneEpoch) return
    // 单次暂停或继续只增加一代。若还跨过了循环首拍，同一游标也属于另一轮。
    const missedRound = state.generation > generation + 1
    resetStats(state.stats, clearSamples || missedRound || state.index < cursorIndex)
    displayCursor(state)
  }).catch(e => {
    if (epoch === sceneEpoch) sceneError.value = '日志回放失败：' + (e as Error).message
  })
  return replayQueue
}

function onBatch(p: TickPayload): Promise<State> | void {
  if (!feedInfo.value || !playing.value || p.generation < generation) return
  const newRound = p.generation > generation
  if (!newRound && ((p.virtualTimeMs ?? p.virtualTime * 1000) < cursorTime || p.index < cursorIndex ||
      (p.index === cursorIndex && p.stats.total > 0))) return
  // 跨过首拍或中间丢拍时，以后端同一游标的完整快照恢复。
  if ((newRound && !p.looped) || p.index !== (newRound ? 0 : cursorIndex) + p.stats.total) {
    return LogReplay.GetState()
  }
  if (!queryFeed.value) {
    displayCursor(p)
    return
  }
  if (newRound) resetStats(p.stats)
  else if (p.stats.total) {
    accumulate(p.stats)
    chartsDirty = true
  }
  displayCursor(p)
  if (p.events?.length) {
    viewer?.feedPackets(p.events)
    tickerEvents.value = [...p.events.slice(-8), ...tickerEvents.value].slice(0, 8)
  }
  if (chartsDirty && p.index === p.total) {
    chartsDirty = false
    updateCharts()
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
  mergeCounts(channelCount, stats.channels ?? {})
  mergeCounts(customerStat, stats.customers ?? {})
  for (const { minute, count } of stats.minutes ?? []) {
    const last = qpmBuckets[qpmBuckets.length - 1]
    if (last && last[0] === minute) last[1] += count
    else qpmBuckets.push([minute, count])
  }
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
      data: qpmBuckets.map(([m]) => new Date(m * 60000).toLocaleTimeString('zh-CN', { timeZone: feedInfo.value?.timeZone, hour12: false, minute: '2-digit', hour: '2-digit' })),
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
function onToggle(): void | Promise<void> {
  if (!feedInfo.value) return
  return runReplay(() => playing.value ? LogReplay.Pause() : LogReplay.Start())
}

function onPause(): void | Promise<void> {
  if (playing.value) return runReplay(() => LogReplay.Pause())
}

let lastSeek = 0
function onSeek(frac: number): Promise<void> {
  const request = ++lastSeek
  return runReplay(async () => {
    if (request !== lastSeek) return
    const state = await LogReplay.Seek(frac)
    return request === lastSeek ? state : undefined
  }, true)
}

function onSpeed(x: number): Promise<void> {
  return runReplay(() => LogReplay.SetSpeed(x))
}

function onLoop(v: boolean): Promise<void> {
  return runReplay(() => LogReplay.SetLoop(v))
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
        <button class="fs import-btn" :disabled="importingScene" title="导入展示包（.iscene）" @click="importScene">
          {{ importingScene ? '…' : '⬒ 导入' }}
        </button>
        <span v-if="selectedName" class="selected">◈ {{ selectedName }}</span>
        <span v-if="sceneError" class="err" role="alert" :title="sceneError">{{ sceneError }}</span>
      </div>
      <div class="spacer"></div>
      <button class="fs" title="全屏" @click="toggleFullscreen">⤢</button>
      <WindowControls />
    </header>
    <main class="body">
      <aside v-if="queryFeed" class="col left">
        <KpiCards v-bind="kpi" />
      </aside>
      <section class="center">
        <div ref="el3d" class="canvas-host"></div>
        <div class="views">
          <button class="fs import-btn" @click="viewer?.restoreCamera(savedCamera)">场景镜头</button>
          <button class="fs import-btn" @click="viewer?.restoreCamera('iso')">全景</button>
        </div>
        <div v-if="renderError" class="render-error" role="alert">{{ renderError }}</div>
        <div v-if="!feedInfo" class="empty-hint">选择数据规范并打开日志，或试试「演示数据」</div>
      </section>
      <aside v-if="queryFeed" class="col right">
        <ChartPanel ref="pieRef" title="渠道分布" @chart-click="onPieClick" />
        <ChartPanel ref="gaugeRef" title="缓存命中率" />
        <ChartPanel ref="trendRef" title="每分钟查询量" />
        <ChartPanel ref="custRef" title="客户查询 TOP" />
      </aside>
    </main>
    <footer v-if="queryFeed" class="foot">
      <LogTicker :events="tickerEvents" :time-zone="feedInfo?.timeZone" />
    </footer>
    <footer v-else class="record">
      <strong>当前记录</strong>{{ record || '等待第一条记录' }}
    </footer>
    <TimeBar
      :playing="playing"
      :done="done"
      :loop="loop"
      :speed="speed"
      :duration="durationMs"
      :progress="progress"
      :vtime-text="vtimeText"
      :index-text="indexText"
      :source="feedInfo?.source ?? ''"
      :loaded="!!feedInfo"
      :zone="feedInfo?.timeZone"
      :details="feedInfo ? sourceDetails(feedInfo) : ''"
      :warnings="feedInfo?.diagnosticCount ?? 0"
      :specs="specChoices"
      v-model:spec-id="specId"
      @toggle="onToggle"
      @pause="onPause"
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
.brand { display: flex; align-items: baseline; gap: 8px; white-space: nowrap; }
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
.fs.import-btn {
  flex: none;
  width: auto;
  padding: 0 10px;
  font-size: 12.5px;
  color: #9fd8ff;
  white-space: nowrap;
}
.import-btn:disabled { opacity: 0.5; cursor: wait; }
.err { --wails-draggable: no-drag; font-size: 12px; color: #ff5a6e; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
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
.views { position: absolute; top: 10px; right: 10px; display: flex; gap: 6px; }
.views button { background: #0b1220cc; }
.render-error {
  position: absolute; top: 50px; left: 10px; right: 10px; max-height: 30%; overflow: auto;
  background: #2e1622ef; border-left: 3px solid #ff5a6e; color: #ffc6ce; font-size: 13px;
  padding: 8px 12px; overflow-wrap: anywhere;
}
.empty-hint {
  position: absolute; bottom: 8px; left: 8px; right: 8px;
  display: flex; align-items: center; justify-content: center;
  font-size: 16px; letter-spacing: 2px;
  pointer-events: none;
  color: rgba(165, 190, 215, 0.45);
  background: rgba(8, 16, 32, 0.35);
}
.record { padding: 12px 16px; background: #0d1524; font-size: 13px; overflow: auto; max-height: 120px; overflow-wrap: anywhere; }
.record strong { color: #9fd8ff; margin-right: 18px; }
.foot {
  flex: none;
  height: 150px;
  border-top: 1px solid rgba(53, 208, 255, 0.12);
  background: rgba(13, 21, 36, 0.6);
  overflow: hidden;
}
</style>
