import assert from 'node:assert/strict'
import { after, test } from 'node:test'
import { createServer } from 'vite'
import * as T from 'three'

const server = await createServer({
  configFile: false, server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  optimizeDeps: { noDiscovery: true }
})
after(() => server.close())
const { LayoutLayer } = await server.ssrLoadModule('/src/runtime/LayoutLayer.ts')

test('编辑底图默认不在展示端渲染，按尺寸、中心与角度显示，隐藏后释放纹理', () => {
  const scene = new T.Scene()
  const owner = new LayoutLayer(scene)
  const plan = {image:'data:image/png;base64,QQ==',x:3,z:2,width:10,depth:5,rotation:90,opacity:0.4}
  const load = T.TextureLoader.prototype.load
  let loads=0, freed=0
  T.TextureLoader.prototype.load = () => {
    loads++
    const map = new T.Texture()
    map.addEventListener('dispose', () => freed++)
    return map
  }
  try {
    owner.set({plan})
    assert.equal(loads,0)
    owner.set({plan},true)
    const bounds = owner.bounds()
    assert.ok(Math.abs(bounds.min.x - 0.5) < 1e-6)
    assert.ok(Math.abs(bounds.min.z + 3) < 1e-6)
    assert.equal(loads,1)
    owner.set({plan:{...plan,hidden:true}},true)
    assert.ok(owner.bounds().isEmpty())
    assert.equal(freed,1)
    owner.set({plan:{...plan,publish:true}})
    assert.equal(loads,2)
    owner.clear()
    assert.equal(freed,2)
    assert.equal(scene.children.length,0)
  } finally { T.TextureLoader.prototype.load = load }
})

test('米制地面与多边形区域使用 XZ 坐标，高度可测，清空释放所有几何', () => {
  const scene = new T.Scene()
  const owner = new LayoutLayer(scene)
  owner.set({floor:{width:16,depth:8,color:'#123456'},zones:[
    {name:'东区',color:'#abcdef',height:0.5,points:[[1,0,1],[3,0,1],[3,0,3],[1,0,3]]}
  ]})
  const box=owner.bounds()
  assert.ok(Math.abs(box.max.y-0.5)<1e-6)
  assert.equal(box.min.x,-8)
  assert.ok(Math.abs(box.max.z-4)<1e-6)
  const hit=owner.hit(new T.Raycaster(new T.Vector3(2,7,2),new T.Vector3(0,-1,0)))
  assert.ok(Math.abs(hit.y-0.5)<1e-6)
  let total=0, freed=0
  scene.traverse(obj=>{ if(obj.geometry){total++;obj.geometry.addEventListener('dispose',()=>freed++)} })
  owner.clear()
  assert.ok(total>=3)
  assert.equal(freed,total)
})
