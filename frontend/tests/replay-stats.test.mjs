import assert from 'node:assert/strict'
import { after, test } from 'node:test'
import vue from '@vitejs/plugin-vue'
import { createServer } from 'vite'
import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'

// 在 Node 中运行实际的 App 批次处理和指标卡模板，不启动原生窗口或 WebGL。
const server = await createServer({
  configFile: false,
  server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  optimizeDeps: { noDiscovery: true },
  plugins: [vue(), {
    name: 'stub-desktop',
    enforce: 'pre',
    resolveId(id) {
      if (id.startsWith('../bindings/') || id === './viewer/Viewer3D' || id.endsWith('/WindowControls.vue') || id === 'virtual:desktop') return '\0desktop'
    },
    load(id) {
      if (id === '\0desktop') return `
        export const Viewer3D = {}, ToggleFullscreen = () => {}
        export const api = {}, List = () => [], ReplaySpecs = () => [{id:'pump-state',name:'泵站遥测'}]
        export const Start = () => api.start(), Pause = () => api.pause(), Seek = f => api.seek(f)
        export const Unload = () => api.unload(), Get = id => api.get(id), GetState = () => api.state()
        export default { render: () => null }
      `
    }
  }]
})
after(() => server.close())
const { default: App } = await server.ssrLoadModule('/src/App.vue')
const { api } = await server.ssrLoadModule('virtual:desktop')
const base = 1800000000
const feed = { source: 'sample-A.jsonl', count: 6, startTime: base, endTime: base + 61 }

async function replay(batches, actions) {
  const charts = {}
  const samples = []
  const html = await renderToString(h({
    ...App,
    async setup(props, context) {
      const app = App.setup(props, context)
      app.feedInfo.value = feed
      app.playing.value = true
      app.viewer = {
        feedPackets: events => samples.push(events.length),
        clearPackets: () => { samples.length = 0 },
        clearScene() {},
        setPacketsPaused: paused => { app.viewer.paused = paused }
      }
      for (const ref of ['pieRef', 'gaugeRef', 'trendRef', 'custRef']) {
        app[ref].value = { setOption: opt => { charts[ref] = opt.series[0] } }
      }
      let index = 0
      for (const { stats, events, ...rest } of batches) {
        index += stats.total
        app.onBatch({ stats, events, generation: 0, virtualTime: base, index, total: index, playing: true, done: false, ...rest })
      }
      if (actions) await actions(app)
      app.updateCharts()
      return app
    }
  }))
  return { text: html.replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' '), charts, samples }
}

function burst(n) {
  const events = Array.from({ length: Math.min(300, n) }, (_, i) => ({
    time: 1800000000, queryNo: 'Q' + i, status: 'SUCCESS', amount: 1, channel: 'XUNFENG', customerId: 1
  }))
  return { events, stats: {
    total: n, success: n, fail: 0, pending: 0, cache: 0, amountCents: n * 100,
    channels: { XUNFENG: n }, customers: { 1: n }, minutes: [{ minute: 30000000, count: n }]
  } }
}

for (const n of [299, 300, 301, 1000]) {
  test(`同秒 ${n} 条查询按全量显示`, async () => {
    const { text, charts, samples } = await replay([burst(n)])
    assert.ok(text.includes(`总查询 ${n.toLocaleString('zh-CN')} `), text)
    assert.ok(text.includes(`成功金额 (¥) ${n}.00 `), text)
    assert.match(text, /失败 \/ 超时 0 /)
    assert.deepEqual(charts.pieRef.data, [{ name: '迅风', value: n }])
    assert.deepEqual(charts.trendRef.data, [n])
    assert.notEqual(charts.trendRef.symbol, 'none', '单个分钟桶需要显示数据点')
    assert.deepEqual(charts.custRef.data, [n])
    assert.deepEqual(samples, [Math.min(n, 300)])
  })
}

test('跨批合并同一分钟，处理中与失败单列，动画样本不参与统计', async () => {
  const { text, charts } = await replay([burst(301), { events: [], stats: {
    total: 4, success: 1, fail: 2, pending: 1, cache: 1, amountCents: 25,
    channels: { XUNFENG: 3, __CACHE__: 1 }, customers: { 1: 2, 2: 2 },
    minutes: [{ minute: 30000000, count: 2 }, { minute: 30000001, count: 2 }]
  } }])
  assert.match(text, /总查询 305 /)
  assert.match(text, /成功金额 \(¥\) 301\.25 /)
  assert.match(text, /成功查询 302 /)
  assert.match(text, /失败 \/ 超时 2 /)
  assert.match(text, /处理中 1 /)
  assert.deepEqual(charts.pieRef.data, [{ name: '迅风', value: 304 }, { name: '缓存命中', value: 1 }])
  assert.deepEqual(charts.gaugeRef.data, [{ value: 0.3 }])
  assert.deepEqual(charts.trendRef.data, [303, 2])
  assert.deepEqual(charts.custRef.data, [2, 303])
})

function snapshot(generation, seconds, n, playing = false) {
  return { generation, virtualTime: base + seconds, index: n, total: 6, playing, done: !playing && n === 6,
    feed, speed: 1, loop: false, stats: burst(n).stats }
}

test('暂停、跳转和继续同步时间进度、查询游标和快照，忽略延迟到达的旧拍', async () => {
  api.pause = () => snapshot(1, 3, 4)
  api.seek = frac => frac === 1 ? snapshot(2, 61, 6) : snapshot(3, 3, 4)
  api.start = () => snapshot(4, 3, 4, true)
  const { text } = await replay([burst(1)], async app => {
    await app.onToggle()
    assert.equal(app.playing.value, false)
    assert.equal(app.viewer.paused, true)
    assert.equal(app.indexText.value, '4/6')
    assert.equal(app.progress.value, 3 / 61)
    assert.equal(app.kpi.value.total, 4)
    await app.onSeek(1)
    assert.equal(app.done.value, true)
    assert.equal(app.progress.value, 1)
    await app.onSeek(3 / 61)
    assert.equal(app.done.value, false)
    assert.equal(app.tickerEvents.value.length, 0)
    await app.onToggle()
    assert.equal(app.playing.value, true)
    assert.equal(app.viewer.paused, false)
    app.onBatch({ ...snapshot(0, 61, 6), ...burst(2) })
    assert.equal(app.progress.value, 3 / 61)
  })
  assert.match(text, /总查询 4 /)
  assert.match(text, /4\/6 /)
})

test('三轮循环尾拍完整，下一轮首拍清旧样本再累计，重播从零开始', async () => {
  api.start = () => snapshot(3, 0, 0, true)
  const { samples } = await replay([], async app => {
    for (let i = 0; i < 3; i++) {
      app.onBatch({ ...snapshot(i, 3, 4, true), ...burst(4), looped: i > 0 })
      assert.equal(app.kpi.value.total, 4)
      assert.equal(app.tickerEvents.value.length, 4)
      const tail = { ...snapshot(i, 61, 6, i !== 2), ...burst(2) }
      app.onBatch(tail)
      app.onBatch(tail)
      assert.equal(app.kpi.value.total, 6)
      assert.equal(app.kpi.value.amountCents, 600)
      assert.equal(app.progress.value, 1)
    }
    await app.onToggle()
    assert.equal(app.kpi.value.total, 0)
    assert.equal(app.progress.value, 0)
    assert.equal(app.indexText.value, '0/6')
  })
  assert.deepEqual(samples, [])
})

test('连续拖动只应用最后的时间，切场景使未返回的跳转和旧拍失效', async () => {
  const seeks = []
  api.seek = f => {
    seeks.push(f)
    return snapshot(1, 3, 4)
  }
  let unloaded = false
  api.unload = () => { unloaded = true }
  api.get = () => { throw new Error('新场景未就绪') }
  await replay([burst(2)], async app => {
    await Promise.all([app.onSeek(1), app.onSeek(0), app.onSeek(3 / 61)])
    assert.deepEqual(seeks, [3 / 61])
    assert.equal(app.kpi.value.total, 4)
    let resolveSeek
    api.seek = () => new Promise(resolve => { resolveSeek = resolve })
    const pending = app.onSeek(1)
    await Promise.resolve()
    const switching = app.switchScene('another')
    assert.equal(app.feedInfo.value, null)
    assert.equal(app.indexText.value, '0/0')
    assert.equal(app.vtimeText.value, '--:--:--')
    resolveSeek(snapshot(2, 61, 6))
    await Promise.all([switching, pending])
    app.onBatch({ ...snapshot(3, 3, 4, true), ...burst(4), looped: true })
    assert.equal(unloaded, true)
    assert.equal(app.kpi.value.total, 0)
    assert.equal(app.tickerEvents.value.length, 0)
    assert.equal(app.playing.value, false)
  })
})

test('可空的分组统计不影响查询总量和前一批图表', async () => {
  const batch = burst(1)
  Object.assign(batch.stats, { channels: null, customers: null, minutes: null })
  const { text, charts } = await replay([burst(2), batch])
  assert.match(text, /总查询 3 /)
  assert.deepEqual(charts.pieRef.data, [{ name: '迅风', value: 2 }])
  assert.deepEqual(charts.custRef.data, [2])
  assert.deepEqual(charts.trendRef.data, [2])
})

test('切换场景时不把卸载回执当作回放状态，保留倍速和循环设置', async () => {
  api.unload = () => ({})
  api.get = () => { throw new Error('新场景未就绪') }
  await replay([], async app => {
    app.speed.value = 60
    app.loop.value = true
    await app.switchScene('another')
    assert.equal(app.speed.value, 60)
    assert.equal(app.loop.value, true)
  })
})

test('缺少中间拍时按后端快照补齐，已计入快照的拍不再重复', async () => {
  api.state = () => snapshot(0, 60, 5, true)
  const late = { ...snapshot(0, 60, 5, true), ...burst(1) }
  await replay([burst(1)], async app => {
    await app.runReplay(() => app.onBatch(late), true)
    assert.equal(app.kpi.value.total, 5)
    app.onBatch(late)
    assert.equal(app.kpi.value.total, 5)
    assert.equal(app.tickerEvents.value.length, 0)
  })
})

test('高倍循环首拍晚于暂停快照时，即使游标相同也清除旧轮样本', async () => {
  api.pause = () => ({ ...snapshot(2, 61, 6), loop: true })
  const { samples } = await replay([{ ...snapshot(0, 61, 6, true), ...burst(6) }], async app => {
    assert.equal(app.tickerEvents.value.length, 6)
    await app.onPause()
    app.onBatch({ ...snapshot(1, 61, 6, true), ...burst(6), looped: true })
    assert.equal(app.kpi.value.total, 6)
    assert.equal(app.tickerEvents.value.length, 0)
  })
  assert.deepEqual(samples, [])
})

test('完整工程镜头传入渲染器，缺件提示在加载结束后仍可见，下次打开清空', async () => {
  const doc = { version: '1.1', project: '泵站', unit: 'm', revision: 1, twins: [], camera: { position: [7,6,9], target: [0,1,0], fov: 42 } }
  api.unload = () => ({})
  api.get = () => ({ doc, meta: { name: '泵站' } })
  globalThis.localStorage = { setItem() {} }
  await replay([], async app => {
    app.chartFlushTimer = 1
    let input, clears = 0
    app.viewer.clearScene = () => clears++
    app.viewer.loadScene = async received => {
      input = received
      return ['对象 p1 缺件', '对象 p2 缺件']
    }
    await app.switchScene('station')
    assert.deepEqual(input, doc)
    assert.match(app.renderError.value, /p1.*p2/)
    app.viewer.loadScene = async () => []
    await app.switchScene('next')
    assert.equal(app.renderError.value, '')
    assert.equal(clears, 2)
  })
})

test('泵站使用毫秒进度和声明时区，不向查询动画或统计送样本', async () => {
  const { samples, text } = await replay([], async app => {
    const start = base * 1000 + 100
    app.feedInfo.value = {
      ...feed, specId: 'pump-state', mode: 'state', timeZone: 'UTC',
      startTimeMs: start, endTimeMs: start + 500, source: 'B-pump.csv',
      diagnosticCount: 1, diagnostics: [{ line: 3, field: 'state', message: '未知枚举值' }]
    }
    app.onBatch({
      generation: 0, playing: true, done: false, index: 1, total: 6,
      virtualTime: base, virtualTimeMs: start + 125, stats: { ...burst(1).stats, success: 0 },
      current: { timeMs: start, businessKey: 'P01', line: 2, fields: { flow: 0, active: false } },
      events: [{ timeMs: start, businessKey: 'P01' }]
    })
    assert.equal(app.progress.value, 0.25)
    assert.equal(app.vtimeText.value, '08:00:00.225')
    assert.equal(app.kpi.value.total, 0)
    assert.deepEqual(app.tickerEvents.value, [])
  })
  assert.deepEqual(samples, [])
  assert.match(text, /P01/)
  assert.match(text, /flow.*0.*active.*false/)
  assert.doesNotMatch(text, /成功金额|渠道分布/)
  assert.match(text, /UTC/)
  assert.match(text, /1 条提示/)
})

test('空场景目录也可以选择数据规范', async () => {
  await replay([], async app => {
    app.chartFlushTimer = 1
    await app.loadInitialScene()
    assert.equal(app.specChoices.value[0].id, 'pump-state')
    assert.match(app.sceneError.value, /暂无场景/)
  })
})
