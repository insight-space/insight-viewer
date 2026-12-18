import * as THREE from 'three'
import { GLTFLoader, type GLTF } from 'three/addons/loaders/GLTFLoader.js'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { LoadGLB } from '../../bindings/insight/viewer/internal/asset/service'
import type { SceneTwin } from './types'
import { FlowPipe } from './FlowPipe'
import { FlowLine } from './FlowLine'
import { PacketLayer } from './PacketLayer'
import type { PacketEvent } from './PacketLayer'

const DEG = Math.PI / 180

/** base64 字符串 → ArrayBuffer（wails []byte 桥接契约） */
function decodeBase64(b64: string): ArrayBuffer {
  const bin = atob(b64)
  const bytes = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i)
  return bytes.buffer
}

export interface ViewerCallbacks {
  onSelect?(id: string | null): void
  onError?(msg: string): void
  onProgress?(loaded: number, total: number): void
}

/**
 * 大屏 3D 内核（只读）：深色驾驶舱主题、轨道浏览、射线拾取高亮、
 * GLB 经 wails 绑定（LoadGLB base64 → GLTFLoader.parse）缓存克隆多实例、
 * 流动组件与回放脉冲层。
 */
export class Viewer3D {
  private container: HTMLElement
  private cb: ViewerCallbacks
  private renderer: THREE.WebGLRenderer
  private scene = new THREE.Scene()
  private camera: THREE.PerspectiveCamera
  private orbit: OrbitControls
  private entries = new Map<string, THREE.Object3D>()
  private gltfCache = new Map<string, GLTF>()
  private flows = new Map<string, FlowPipe | FlowLine>()
  private packets = new PacketLayer(this.scene)
  private packetsPaused = false
  private clock = new THREE.Clock()
  private loader = new GLTFLoader()
  private rafId = 0
  private ro: ResizeObserver | null = null
  private disposed = false
  private helper: THREE.Box3Helper | null = null
  private selectedId: string | null = null
  private downX = 0
  private downY = 0

  constructor(container: HTMLElement, cb: ViewerCallbacks) {
    this.container = container
    this.cb = cb

    const w = container.clientWidth
    const h = Math.max(container.clientHeight, 1)
    this.scene.background = new THREE.Color(0x0b1220)
    this.scene.fog = new THREE.Fog(0x0b1220, 60, 160)
    this.camera = new THREE.PerspectiveCamera(50, w / h, 0.1, 2000)
    this.camera.position.set(24, 18, 26)

    this.renderer = new THREE.WebGLRenderer({ antialias: true })
    this.renderer.setPixelRatio(window.devicePixelRatio)
    this.renderer.setSize(w, h)
    container.appendChild(this.renderer.domElement)

    this.scene.add(new THREE.HemisphereLight(0x8899bb, 0x11151d, 1.1))
    const dir = new THREE.DirectionalLight(0xffffff, 1.4)
    dir.position.set(5, 10, 7)
    this.scene.add(dir)

    const grid = new THREE.GridHelper(50, 50, 0x1d2b42, 0x141d2e)
    this.scene.add(grid)
    const ground = new THREE.Mesh(
      new THREE.PlaneGeometry(400, 400),
      new THREE.MeshStandardMaterial({ color: 0x0d1523 })
    )
    ground.rotation.x = -Math.PI / 2
    ground.position.y = -0.02
    this.scene.add(ground)

    this.orbit = new OrbitControls(this.camera, this.renderer.domElement)
    this.orbit.enableDamping = true

    const dom = this.renderer.domElement
    dom.addEventListener('pointerdown', e => {
      this.downX = e.clientX
      this.downY = e.clientY
    })
    dom.addEventListener('pointerup', e => {
      if (Math.abs(e.clientX - this.downX) > 4 || Math.abs(e.clientY - this.downY) > 4) return
      this.pick(e)
    })

    const tick = () => {
      this.rafId = requestAnimationFrame(tick)
      const dt = this.clock.getDelta()
      for (const fp of this.flows.values()) fp.update(dt)
      if (!this.packetsPaused) this.packets.update(dt)
      this.orbit.update()
      this.renderer.render(this.scene, this.camera)
    }
    tick()

    this.ro = new ResizeObserver(() => {
      if (this.disposed) return
      const cw = this.container.clientWidth
      const ch = Math.max(this.container.clientHeight, 1)
      this.renderer.setSize(cw, ch)
      this.camera.aspect = cw / ch
      this.camera.updateProjectionMatrix()
    })
    this.ro.observe(container)
  }

  /** 加载场景 twins：模型 GLB 经绑定读取；流动组件程序化构建。重复调用先清空（切场景）。 */
  async loadScene(twins: SceneTwin[]): Promise<void> {
    this.clearScene()
    let loaded = 0
    const total = twins.length
    this.cb.onProgress?.(0, total)
    const onOne = () => {
      loaded++
      this.cb.onProgress?.(loaded, total)
    }
    await Promise.all(
      twins.map(async twin => {
        if (twin.pipe || twin.line) {
          const fp = twin.pipe
            ? new FlowPipe(twin.pipe)
            : new FlowLine(twin.line!)
          this.place(fp.root, twin)
          this.scene.add(fp.root)
          this.flows.set(twin.id, fp)
          onOne()
          return
        }
        // 旧包的 asset 可能是相对路径，LoadGLB 需要与清单一致的模型 ID。
        const modelId = twin.assetId || twin.asset
        if (!modelId) {
          this.cb.onError?.(twin.surface ? `对象 ${twin.id} 尚不支持流动面` : `对象 ${twin.id} 缺少 assetId`)
          onOne()
          return
        }
        try {
          const gltf = await this.loadGLB(modelId)
          if (this.disposed) return
          const root = gltf.scene.clone(true)
          root.name = twin.id
          this.place(root, twin)
          this.scene.add(root)
          this.entries.set(twin.id, root)
        } catch (e) {
          this.cb.onError?.(`模型 ${modelId} 加载失败：${e}`)
        }
        onOne()
      })
    )
  }

  private loadGLB(modelId: string): Promise<GLTF> {
    const cached = this.gltfCache.get(modelId)
    if (cached) return Promise.resolve(cached)
    return LoadGLB(modelId)
      .then(b64 => {
        if (!b64) throw new Error('绑定返回空数据')
        return new Promise<GLTF>((resolve, reject) => {
          this.loader.parse(decodeBase64(b64), '', resolve, reject)
        })
      })
      .then(gltf => {
        this.gltfCache.set(modelId, gltf)
        return gltf
      })
  }

  /** 清空当前场景内容（切换场景用；GLB 缓存保留供复用） */
  clearScene(): void {
    this.clearHelper()
    this.selectedId = null
    for (const obj of this.entries.values()) this.scene.remove(obj)
    this.entries.clear()
    for (const fp of this.flows.values()) {
      this.scene.remove(fp.root)
      fp.dispose()
    }
    this.flows.clear()
    this.packets.clear()
  }

  private place(root: THREE.Object3D, twin: SceneTwin): void {
    root.position.set(twin.transform.p[0], twin.transform.p[1], twin.transform.p[2])
    root.rotation.set(twin.transform.r[0] * DEG, twin.transform.r[1] * DEG, twin.transform.r[2] * DEG)
    root.scale.set(twin.transform.s[0], twin.transform.s[1], twin.transform.s[2])
  }

  /** 选中高亮（Box3Helper 描边） */
  select(id: string | null): void {
    this.clearHelper()
    this.selectedId = id
    if (!id) return
    const obj = this.entries.get(id)
    if (!obj) return
    const box = new THREE.Box3().setFromObject(obj)
    if (box.isEmpty()) return
    this.helper = new THREE.Box3Helper(box, 0x35d0ff)
    const material = this.helper.material as THREE.LineBasicMaterial
    material.transparent = true
    material.opacity = 0.9
    this.scene.add(this.helper)
  }

  get selected(): string | null {
    return this.selectedId
  }

  /** 相机聚焦到对象（target=中心，距离=尺寸×2.2） */
  focus(id: string): void {
    const obj = this.entries.get(id)
    if (!obj) return
    const box = new THREE.Box3().setFromObject(obj)
    if (box.isEmpty()) return
    const center = box.getCenter(new THREE.Vector3())
    const size = box.getSize(new THREE.Vector3()).length()
    const dir = this.camera.position.clone().sub(this.orbit.target).normalize()
    this.orbit.target.copy(center)
    this.camera.position.copy(center).add(dir.multiplyScalar(Math.max(size * 2.2, 4)))
  }

  /** 全景适配 */
  fitAll(): void {
    const box = new THREE.Box3()
    for (const obj of this.entries.values()) box.expandByObject(obj)
    if (box.isEmpty()) return
    const center = box.getCenter(new THREE.Vector3())
    const size = box.getSize(new THREE.Vector3()).length()
    this.orbit.target.copy(center)
    this.camera.position.set(center.x + size * 0.9, center.y + size * 0.65, center.z + size * 0.9)
  }

  viewPreset(preset: 'iso' | 'top' | 'front'): void {
    const box = new THREE.Box3()
    for (const obj of this.entries.values()) box.expandByObject(obj)
    const center = box.isEmpty() ? new THREE.Vector3() : box.getCenter(new THREE.Vector3())
    const d = box.isEmpty() ? 20 : box.getSize(new THREE.Vector3()).length() * 0.9
    this.orbit.target.copy(center)
    if (preset === 'iso') {
      this.camera.position.set(center.x + d, center.y + d * 0.75, center.z + d)
    } else if (preset === 'top') {
      this.camera.position.set(center.x, center.y + d * 1.6, center.z + 0.01)
    } else {
      this.camera.position.set(center.x, center.y + d * 0.15, center.z + d * 1.6)
    }
  }

  feedPackets(events: PacketEvent[]): void {
    this.packets.feed(events)
  }

  setPacketsPaused(paused: boolean): void {
    this.packetsPaused = paused
  }

  clearPackets(): void {
    this.packets.clear()
  }

  private clearHelper(): void {
    if (this.helper) {
      this.scene.remove(this.helper)
      ;(this.helper.material as THREE.Material).dispose()
      this.helper.geometry.dispose()
      this.helper = null
    }
  }

  private pick(e: PointerEvent): void {
    const rect = this.renderer.domElement.getBoundingClientRect()
    const ndc = new THREE.Vector2(
      ((e.clientX - rect.left) / rect.width) * 2 - 1,
      -((e.clientY - rect.top) / rect.height) * 2 + 1
    )
    const ray = new THREE.Raycaster()
    ray.setFromCamera(ndc, this.camera)
    const hits = ray.intersectObjects([...this.entries.values()], true)
    let id: string | null = null
    for (const h of hits) {
      let o: THREE.Object3D | null = h.object
      while (o && o.name === '') o = o.parent
      if (o && this.entries.has(o.name)) {
        id = o.name
        break
      }
    }
    if (id !== this.selectedId) {
      this.select(id)
      this.cb.onSelect?.(id)
    }
  }

  dispose(): void {
    this.disposed = true
    cancelAnimationFrame(this.rafId)
    this.ro?.disconnect()
    this.clearHelper()
    for (const fp of this.flows.values()) fp.dispose()
    this.flows.clear()
    this.packets.dispose()
    for (const gltf of this.gltfCache.values()) {
      gltf.scene.traverse(o => {
        const m = o as THREE.Mesh
        if (m.geometry) m.geometry.dispose()
        const mat = m.material as THREE.Material | THREE.Material[] | undefined
        if (Array.isArray(mat)) mat.forEach(x => x.dispose())
        else if (mat) mat.dispose()
      })
    }
    this.gltfCache.clear()
    this.renderer.dispose()
  }
}
