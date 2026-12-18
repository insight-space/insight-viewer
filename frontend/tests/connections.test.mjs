import { after, test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createServer } from 'vite'
import * as T from 'three'

const server = await createServer({
  configFile: false, server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  optimizeDeps: { noDiscovery: true }
})
after(() => server.close())
const { SceneObjects } = await server.ssrLoadModule('/src/runtime/SceneObjects.ts')
const station = () => JSON.parse(readFileSync(new URL('station.json', import.meta.url)))
const drawn = []
globalThis.document = { createElement: () => ({ getContext: () => ({
  save() {}, restore() {}, clearRect() {}, fillRect() {}, beginPath() {}, moveTo() {}, lineTo() {}, stroke() {},
  measureText: text => ({ width: text.length * 30 }), fillText: text => drawn.push(text)
}) }) }
const near = (a, b) => assert.ok(a.distanceTo(b) < 1e-5, a.toArray() + ' != ' + b.toArray())

test('按实例引用解算过期端点，变换预览与标牌同步，固定折点和另一端不动', async () => {
  const doc = station()
  const [a, , pipe] = doc.twins
  a.label = { anchorId: 'outlet', text: '循环泵 01', offset: [-1,2,.5] }
  doc.assets[0].anchors[0].position = [.75,1,-.25]
  pipe.transform = {p:[2,0,5], r:[10,45,30], s:[1,2,3]}
  const before = structuredClone(pipe.pipe.points)
  const scene = new T.Scene()
  const runtime = new SceneObjects(scene, async () => new T.Group())
  assert.deepEqual(await runtime.load(doc), [])
  const path = runtime.flows.get('pipe')
  const first = runtime.entries.get('p1')
  const other = runtime.entries.get('p2')
  const label = scene.getObjectByName('label:p1')
  const sprite = label.children.find(x => x.isSprite)
  const leader = label.children.find(x => x.isLine)
  const anchor = model => model.localToWorld(new T.Vector3(.75,1,-.25))
  const check = () => {
    const pts = path.getPoints()
    near(path.root.localToWorld(new T.Vector3(...pts[0])), anchor(first))
    near(path.root.localToWorld(new T.Vector3(...pts.at(-1))), anchor(other))
    assert.deepEqual(pts.slice(1,-1), before.slice(1,-1))
    near(leader.localToWorld(new T.Vector3().fromBufferAttribute(leader.geometry.attributes.position,0)), anchor(first))
    near(sprite.getWorldPosition(new T.Vector3()), anchor(first).add(new T.Vector3(...a.label.offset)))
    near(leader.localToWorld(new T.Vector3().fromBufferAttribute(leader.geometry.attributes.position,1)), sprite.getWorldPosition(new T.Vector3()))
  }
  check()
  first.position.set(6,2,3)
  first.rotation.set(.2,.3,.5)
  first.scale.set(2,3,.5)
  runtime.previewConnections('p1')
  check()
  assert.deepEqual(pipe.pipe.points, before)
  assert.deepEqual(drawn,['循环泵 01'])
  // 编辑命令先提交文档，视口下一步才放置模型。标牌不能残留上一次拖动的位置。
  const changed = structuredClone(doc)
  changed.twins[0].transform.p = [9,3,1]
  runtime.syncConnections(changed)
  near(label.position, new T.Vector3(8.75,4.5,.1))
  runtime.setVisible('p1',false)
  assert.equal(label.visible, false)
  let disposed = 0
  for (const o of [sprite.material.map,sprite.material,leader.material,leader.geometry]) o.addEventListener('dispose', () => disposed++)
  runtime.clear()
  assert.equal(disposed,4)
  assert.equal(scene.children.length,0)
})

test('直角路径在变换后的管、线、面几何上仍逐段平行世界轴，经过每个固定折点', async () => {
  const doc = station()
  doc.twins = doc.twins.slice(2)
  const scene = new T.Scene()
  const runtime = new SceneObjects(scene, async () => new T.Group())
  for (const t of doc.twins) {
    delete t.start
    delete t.end
    t.transform = {p:[2,0,5],r:[5,35,10],s:[.8,2,1.1]}
    const data = t.pipe ?? t.line ?? t.surface
    data.points = [[-2,0,1],[.4,1,.3],[2,.5,-1]]
    data.orthogonal = true
  }
  assert.deepEqual(await runtime.load(doc), [])
  for (const t of doc.twins) {
    const path = runtime.flows.get(t.id)
    const geom = path.root.children[0].geometry
    const pos = geom.attributes.position
    const ring = t.pipe ? 17 : 2
    const centers = []
    for (let i = 0; i < pos.count; i += ring) {
      const a = new T.Vector3().fromBufferAttribute(pos,i)
      const b = new T.Vector3().fromBufferAttribute(pos,i + (t.pipe ? 8 : 1))
      const p = path.root.localToWorld(a.lerp(b,.5))
      if (centers.length) {
        const delta = p.clone().sub(centers.at(-1)).toArray()
        assert.equal(delta.filter(v => Math.abs(v)>1e-5).length,1, t.id + ' ' + delta)
      }
      centers.push(p)
    }
    for (const pt of path.getPoints()) {
      const expected = path.root.localToWorld(new T.Vector3(...pt))
      assert.ok(centers.some(p => p.distanceTo(expected)<1e-5))
    }
    const data = t.pipe ?? t.line ?? t.surface
    path.sync({...data, orthogonal:false})
    assert.notEqual(path.root.children[0].geometry, geom)
  }
  runtime.clear()
})
