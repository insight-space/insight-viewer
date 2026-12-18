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
      if (id.startsWith('../bindings/') || id === './viewer/Viewer3D' || id.endsWith('/WindowControls.vue')) return '\0desktop'
    },
    load(id) {
      if (id === '\0desktop') return 'export const Viewer3D = {}, ToggleFullscreen = () => {}; export default { render: () => null }'
    }
  }]
})
after(() => server.close())
const { default: App } = await server.ssrLoadModule('/src/App.vue')

async function replay(batches) {
  const charts = {}
  const samples = []
  const html = await renderToString(h({
    ...App,
    setup(props, context) {
      const app = App.setup(props, context)
      app.viewer = { feedPackets: events => samples.push(events.length) }
      for (const ref of ['pieRef', 'gaugeRef', 'trendRef', 'custRef']) {
        app[ref].value = { setOption: opt => { charts[ref] = opt.series[0] } }
      }
      for (const { stats, events } of batches) {
        app.onBatch({ stats, events, virtualTime: 1800000000, index: stats.total, total: stats.total, playing: true, done: false })
      }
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
