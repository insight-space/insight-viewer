import * as THREE from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { LoadGLB } from '../../bindings/insight/viewer/internal/asset/service'
import type { SceneDoc } from '../runtime/types'
import { PacketLayer, type PacketEvent } from '../runtime/PacketLayer'
import { LayoutLayer } from '../runtime/LayoutLayer'
import { SceneObjects } from '../runtime/SceneObjects'
import { glbReader } from '../runtime/models'
import { setupEnvironment, setView, focusObject, type ViewPreset } from '../runtime/view'

export interface ViewerCallbacks {
  onSelect?(id: string | null): void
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
  private objects = new SceneObjects(this.scene, glbReader(LoadGLB))
  private site = new LayoutLayer(this.scene)
  private disposeEnvironment = setupEnvironment(this.scene)
  private listeners = new AbortController()
  private packets = new PacketLayer(this.scene)
  private packetsPaused = false
  private clock = new THREE.Clock()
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

    const w = Math.max(1, container.clientWidth)
    const h = Math.max(container.clientHeight, 1)
    this.camera = new THREE.PerspectiveCamera(50, w / h, 0.1, 2000)
    this.camera.position.set(12, 10, 12)

    this.renderer = new THREE.WebGLRenderer({ antialias: true })
    this.renderer.setPixelRatio(window.devicePixelRatio)
    this.renderer.setSize(w, h)
    container.appendChild(this.renderer.domElement)

    this.orbit = new OrbitControls(this.camera, this.renderer.domElement)
    this.orbit.enableDamping = true

    const dom = this.renderer.domElement
    dom.addEventListener('pointerdown', e => {
      this.downX = e.clientX
      this.downY = e.clientY
    }, { signal: this.listeners.signal })
    dom.addEventListener('pointerup', e => {
      if (Math.abs(e.clientX - this.downX) > 4 || Math.abs(e.clientY - this.downY) > 4) return
      this.pick(e)
    }, { signal: this.listeners.signal })

    const tick = () => {
      this.rafId = requestAnimationFrame(tick)
      const dt = this.clock.getDelta()
      for (const fp of this.objects.flows.values()) fp.update(dt)
      if (!this.packetsPaused) this.packets.update(dt)
      this.orbit.update()
      this.renderer.render(this.scene, this.camera)
    }
    tick()

    this.ro = new ResizeObserver(() => {
      if (this.disposed) return
      const cw = Math.max(1, this.container.clientWidth)
      const ch = Math.max(this.container.clientHeight, 1)
      this.renderer.setSize(cw, ch)
      this.camera.aspect = cw / ch
      this.camera.updateProjectionMatrix()
    })
    this.ro.observe(container)
  }

  async loadScene(doc: SceneDoc): Promise<string[]> {
    this.select(null)
    this.packets.clear()
    this.site.set(doc.layout)
    const errors = await this.objects.load(doc, this.cb.onProgress)
    if (errors && !this.disposed) this.restoreCamera(doc.camera)
    return errors ?? []
  }

  clearScene(): void {
    this.select(null)
    this.site.clear()
    this.objects.clear()
    this.packets.clear()
  }

  restoreCamera(view?: SceneDoc['camera'] | ViewPreset): void {
    setView(this.camera, this.orbit, this.objects.bounds().union(this.site.bounds()), view ?? 'iso')
  }

  /** 选中高亮（Box3Helper 描边） */
  select(id: string | null): void {
    this.clearHelper()
    this.selectedId = id
    if (!id) return
    const obj = this.objects.entries.get(id)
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

  focus(id: string): void {
    const obj = this.objects.entries.get(id)
    if (obj) focusObject(this.camera, this.orbit, obj)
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
    const roots = [...this.objects.entries.values()].filter(root => root.visible)
    const hit = ray.intersectObjects(roots, true)[0]
    const id = hit ? this.objects.owner(hit.object) : null
    if (id !== this.selectedId) {
      this.select(id)
      this.cb.onSelect?.(id)
    }
  }

  dispose(): void {
    this.disposed = true
    cancelAnimationFrame(this.rafId)
    this.ro?.disconnect()
    this.listeners.abort()
    this.clearScene()
    this.packets.dispose()
    this.disposeEnvironment()
    this.orbit.dispose()
    this.renderer.dispose()
    this.renderer.domElement.remove()
  }
}
