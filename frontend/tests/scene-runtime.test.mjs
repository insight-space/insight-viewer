import { after, test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createServer } from 'vite'
import * as T from 'three'

const doc = JSON.parse(readFileSync(new URL('station.json', import.meta.url)))
const server = await createServer({
  configFile: false, server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  optimizeDeps: { noDiscovery: true }
})
after(() => server.close())
const { SceneObjects } = await server.ssrLoadModule('/src/runtime/SceneObjects.ts')
const { setView, readCamera, setupEnvironment } = await server.ssrLoadModule('/src/runtime/view.ts')

// 只替代纹理画布。网格、矩阵、路径、射线、材质和释放事件均由 Three.js 执行。
globalThis.document = { createElement: () => ({ getContext: () => ({
  save() {}, restore() {}, clearRect() {}, fillRect() {}, beginPath() {}, moveTo() {}, lineTo() {}, stroke() {}
}) }) }

test('静态同材质重复件共享实例，模型选择、局部命中和资源释放保持独立', async () => {
  const source = new T.Group()
  const geom = new T.BoxGeometry(), mat = new T.MeshStandardMaterial()
  for (let i = 0; i < 6; i++) {
    const node = new T.Mesh(geom, mat)
    node.name = 'rail_' + i
    node.position.x = i * 2
    if (i !== 3) node.userData.sculta = { watertight: true }
    if (i === 4) node.scale.x = -1
    if (i === 5) node.material = new T.MeshStandardMaterial({ transparent: true })
    source.add(node)
  }
  const scene = new T.Scene()
  const runtime = new SceneObjects(scene, async () => source)
  const twin = { component: 'model', assetId: 'sample', id: 'a', transform: {p:[2,1,3], r:[0,0,0], s:[1,1,1]} }
  await runtime.add(twin, 1)
  const root = runtime.entries.get('a')
  assert.equal(root.children.length, 4)
  assert.equal(source.children.length, 6)
  const batch = root.children.find(c => c.isInstancedMesh)
  assert.equal(batch.count, 3)
  assert.equal(batch.geometry, geom)
  scene.updateMatrixWorld()
  const [hit] = new T.Raycaster(new T.Vector3(6,1,8), new T.Vector3(0,0,-1)).intersectObject(root)
  assert.equal(runtime.owner(hit.object), 'a')
  assert.equal(hit.object.userData.partNames[hit.instanceId], 'rail_2')
  let disposed = 0
  batch.addEventListener('dispose', () => disposed++)
  runtime.clear()
  assert.equal(disposed, 1)
})

function mesh() {
  const group = new T.Group()
  const mat = new T.MeshStandardMaterial({ map: new T.Texture() })
  const part = new T.Mesh(new T.BoxGeometry(1, 1, 1), mat)
  part.name = 'p2'
  part.position.y = 0.5
  group.add(part, part.clone())
  return group
}
function close(a, b) {
  assert.ok(a.distanceTo(b) < 1e-6, a.toArray() + ' != ' + b.toArray())
}

test('同一修订只解码一次，两个实例独立，管线面与锚点处于同一世界坐标系', async () => {
  const scene = new T.Scene()
  const calls = []
  const runtime = new SceneObjects(scene, async id => { calls.push(id); return mesh() })
  const progress = []
  assert.deepEqual(await runtime.load(doc, (n, total) => progress.push([n,total])), [])
  assert.deepEqual(calls, ['sample'])
  assert.deepEqual(progress, Array.from({ length: 6 }, (_, i) => [i, 5]))
  assert.equal(runtime.entries.size, 5)
  assert.equal(runtime.flows.size, 3)
  const [a, b, pipe, line, surface] = doc.twins.map(t => runtime.entries.get(t.id))
  assert.equal(a.children[0].geometry, b.children[0].geometry)
  assert.notEqual(a, b)
  assert.equal(runtime.owner(a.children[0]), 'p1')
  assert.equal(runtime.owner(surface.children[0]), 'surface')
  close(a.localToWorld(new T.Vector3(1,0,0)), new T.Vector3(-2,0,-.2))
  for (const [model, index] of [[a, 0], [b, 3]]) {
    const port = model.localToWorld(new T.Vector3(...doc.assets[0].anchors[0].position))
    close(port, pipe.localToWorld(new T.Vector3(...doc.twins[2].pipe.points[index])))
  }
  assert.equal(pipe.children.length, 2)
  for (const [root, width, opacity] of [[line,.4,.9], [surface,1.1,.75]]) {
    const { geometry, material } = root.children[0]
    const pos = geometry.getAttribute('position')
    const distance = new T.Vector3().fromBufferAttribute(pos, 0).distanceTo(new T.Vector3().fromBufferAttribute(pos, 1))
    assert.ok(Math.abs(distance - width) < 1e-5)
    assert.equal(material.opacity, opacity)
    assert.equal(material.map.offset.x, -.125)
    runtime.flows.get(root.name).update(.25)
    assert.equal(material.map.offset.x, -.375)
  }
  runtime.clear()
  assert.equal(scene.children.length, 0)
})

test('同一修订最后一个实例删除时才释放，共用几何、材质、纹理各释放一次', async () => {
  const group = mesh(), released = []
  const part = group.children[0]
  for (const obj of [part.geometry, part.material, part.material.map]) obj.addEventListener('dispose', () => released.push(obj))
  const runtime = new SceneObjects(new T.Scene(), async () => group)
  await runtime.load(doc)
  runtime.remove('p1')
  assert.equal(released.length, 0)
  runtime.remove('p2')
  runtime.clear()
  assert.equal(released.length, 3)
  assert.equal(new Set(released).size, 3)
})

test('同名实例切场景后拒收迟到的成功和错误，不污染新进度，旧解码产物释放', async () => {
  for (const fail of [false,true]) {
    const slow = Promise.withResolvers()
    const old = mesh()
    let freed = 0
    old.children[0].material.map.addEventListener('dispose', () => freed++)
    let reads = 0, changes = 0
    const scene = new T.Scene()
    const runtime = new SceneObjects(scene, async () => ++reads === 1 ? slow.promise : mesh())
    const input = { ...doc, twins: doc.twins.slice(0,1) }
    const first = runtime.load(input, () => changes++)
    await Promise.resolve()
    assert.deepEqual(await runtime.load(input), [])
    const current = runtime.entries.get('p1')
    const count = changes
    if (fail) slow.reject(Error('旧错误'))
    else slow.resolve(old)
    assert.equal(await first, null)
    assert.equal(changes, count)
    assert.equal(freed, fail ? 0 : 1)
    assert.deepEqual(scene.children, [current])
    runtime.clear()
  }
})

test('缺件错误含实例、资产和修订，保留其他对象，失败后可重试', async () => {
  let reads = 0
  const runtime = new SceneObjects(new T.Scene(), async () => {
    if (++reads === 1) throw Error('文件不存在')
    return mesh()
  })
  const errors = await runtime.load(doc)
  assert.equal(reads, 1)
  assert.equal(errors.length, 2)
  assert.match(errors[0], /p1.*sample.*3.*文件不存在/)
  assert.match(errors[1], /p2.*sample/)
  assert.equal(runtime.entries.size, 3)
  await runtime.add(doc.twins[0], 3)
  await runtime.add(doc.twins[1], 4)
  assert.equal(reads, 3)
  runtime.clear()
})

test('镜头采用工程的 position、target、fov，预设能容纳竖屏下的全部流动组件', () => {
  const scene = new T.Scene()
  const dispose = setupEnvironment(scene)
  assert.equal(scene.background.getHex(), 0x0b1220)
  assert.equal(scene.children.filter(c => c.isLight).length, 2)
  const camera = new T.PerspectiveCamera(50, .6, .1, 2000)
  const orbit = { target: new T.Vector3(), update: () => camera.lookAt(orbit.target), enableDamping: true }
  const box = new T.Box3(new T.Vector3(-9,0,-2), new T.Vector3(9,3,2))
  setView(camera, orbit, box, doc.camera)
  assert.deepEqual(readCamera(camera, orbit), doc.camera)
  for (const preset of ['iso','top','front']) {
    setView(camera, orbit, box, preset)
    camera.updateMatrixWorld()
    for (const x of [-9,9]) for (const y of [0,3]) for (const z of [-2,2]) {
      const p = new T.Vector3(x,y,z).project(camera)
      assert.ok(Math.max(Math.abs(p.x), Math.abs(p.y), Math.abs(p.z)) <= 1)
    }
  }
  dispose()
  assert.equal(scene.children.length, 0)
})

test('模型加载中隐藏或删除不被迟到的结果覆盖，替换时保留当前可见性', async () => {
  const slow = Promise.withResolvers()
  const runtime = new SceneObjects(new T.Scene(), async id => id === 'sample' ? slow.promise : mesh())
  const [one, two] = doc.twins
  const a = runtime.add(one, 3), b = runtime.add(two, 3)
  runtime.setVisible('p1', false)
  runtime.remove('p2')
  slow.resolve(mesh())
  assert.deepEqual(await Promise.all([a, b]), [true, false])
  assert.equal(runtime.entries.get('p1').visible, false)
  assert.equal(runtime.bounds().isEmpty(), true)
  runtime.replace({ ...one, assetId: 'next' }, await runtime.prepare('next', 1))
  assert.equal(runtime.entries.get('p1').visible, false)
  runtime.setVisible('p1', true)
  assert.equal(runtime.bounds().isEmpty(), false)
  runtime.clear()
  await runtime.add(one, 3)
  assert.equal(runtime.entries.get('p1').visible, true)
  runtime.clear()
})

test('路径改宽和更换折点释放旧网格，清场时释放材质和纹理', async () => {
  const runtime = new SceneObjects(new T.Scene(), async () => mesh())
  const twin = doc.twins[4]
  await runtime.add(twin)
  const flow = runtime.flows.get('surface')
  const counts = { geometry: 0, material: 0, map: 0 }
  const { geometry, material } = flow.root.children[0]
  geometry.addEventListener('dispose', () => counts.geometry++)
  material.addEventListener('dispose', () => counts.material++)
  material.map.addEventListener('dispose', () => counts.map++)
  flow.sync({ ...twin.surface, width: 2, speed: 0, beginPercent: .5 })
  assert.equal(material.map.offset.x, -.5)
  assert.deepEqual(counts, {geometry: 1, material: 0, map: 0})
  flow.setPoints([[0,0,0],[0,2,0]])
  assert.deepEqual(flow.getPoints(), [[0,0,0],[0,2,0]])
  runtime.clear()
  runtime.clear()
  assert.deepEqual(counts, {geometry: 1, material: 1, map: 1})
})
