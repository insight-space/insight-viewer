import * as THREE from 'three'
import type { Vec3 } from './types'

/**
 * 路径流动组件基类（自 studio/frontend/src/editor/FlowPath.ts 移植，去掉折点编辑能力）：
 * CatmullRom 路径 + Canvas 程序化纹理滚动动画；流动管道/流动线共用。
 */
export interface FlowPathData {
  points: Vec3[]
  speed: number
  color: string
  period: number
  autoreverse?: boolean
  beginPercent?: number
}

export abstract class FlowPathBase<D extends FlowPathData> {
  readonly root = new THREE.Group()
  protected data: D
  protected curve!: THREE.CatmullRomCurve3
  protected canvas = document.createElement('canvas')
  protected flowTex: THREE.CanvasTexture
  protected meshes: THREE.Mesh[] = []
  private raw = 0

  constructor(data: D) {
    this.data = { ...data, points: data.points.map(p => [...p] as Vec3) }
    this.canvas.width = 64
    this.canvas.height = 32
    this.paint(this.data.color)
    this.flowTex = new THREE.CanvasTexture(this.canvas)
    this.flowTex.wrapS = THREE.RepeatWrapping
    this.flowTex.wrapT = THREE.RepeatWrapping
    this.flowTex.colorSpace = THREE.SRGBColorSpace
    this.flowTex.anisotropy = 8
  }

  /** 子类构造完材质后调用：建曲线并首次重建 */
  protected init(): void {
    this.curve = this.makeCurve()
    this.rebuild()
  }

  update(dt: number): void {
    if (!this.data.speed || this.data.period <= 0 || dt <= 0) return
    this.raw += (this.data.speed / this.data.period) * dt
    const m = ((this.raw % 2) + 2) % 2
    const phase = this.data.autoreverse ? (m <= 1 ? m : 2 - m) : m % 1
    this.flowTex.offset.x = -(this.data.beginPercent ?? 0) - phase
  }

  dispose(): void {
    for (const m of this.meshes) m.geometry.dispose()
    this.meshes.length = 0
    this.root.clear()
    this.disposeMaterials()
    this.flowTex.dispose()
  }

  protected makeCurve(): THREE.CatmullRomCurve3 {
    const pts = this.data.points.map(p => new THREE.Vector3(p[0], p[1], p[2]))
    return new THREE.CatmullRomCurve3(pts, false, 'catmullrom', 0.5)
  }

  protected abstract rebuild(): void
  protected abstract applyRepeat(): void
  protected abstract paint(hex: string): void
  protected abstract disposeMaterials(): void
}

/**
 * 平带流动基类（流动线）：沿路径的水平平带 + 滚动纹理，加色发光风。
 */
export abstract class FlowRibbonBase<D extends FlowPathData & { width: number }> extends FlowPathBase<D> {
  protected mat: THREE.MeshBasicMaterial

  constructor(data: D, opacity: number) {
    super(data)
    this.mat = new THREE.MeshBasicMaterial({
      map: this.flowTex,
      transparent: true,
      opacity,
      blending: THREE.AdditiveBlending,
      depthWrite: false,
      side: THREE.DoubleSide
    })
    this.init()
  }

  protected rebuild(): void {
    for (const m of this.meshes) {
      this.root.remove(m)
      m.geometry.dispose()
    }
    this.meshes.length = 0
    const len = this.curve.getLength()
    const segs = Math.max(64, Math.ceil(len * 16))
    const mesh = new THREE.Mesh(buildRibbonGeometry(this.curve, this.data.width, segs), this.mat)
    mesh.renderOrder = 1
    this.meshes.push(mesh)
    this.root.add(mesh)
    this.applyRepeat()
  }

  protected applyRepeat(): void {
    if (this.data.period <= 0) return
    this.flowTex.repeat.set(this.curve.getLength() / this.data.period, 1)
  }

  protected disposeMaterials(): void {
    this.mat.dispose()
  }
}

/** 沿曲线的水平平带几何：弧长均匀采样，UV u 沿长度、v 跨宽度 */
export function buildRibbonGeometry(
  curve: THREE.CatmullRomCurve3,
  width: number,
  segs: number
): THREE.BufferGeometry {
  const pos: number[] = []
  const uv: number[] = []
  const idx: number[] = []
  const up = new THREE.Vector3(0, 1, 0)
  const p = new THREE.Vector3()
  const tangent = new THREE.Vector3()
  const side = new THREE.Vector3()
  for (let i = 0; i <= segs; i++) {
    const t = i / segs
    curve.getPointAt(t, p)
    curve.getTangentAt(t, tangent)
    side.crossVectors(tangent, up)
    if (side.lengthSq() < 1e-6) side.set(1, 0, 0)
    side.normalize().multiplyScalar(width / 2)
    pos.push(p.x + side.x, p.y + side.y, p.z + side.z)
    pos.push(p.x - side.x, p.y - side.y, p.z - side.z)
    uv.push(t, 0, t, 1)
  }
  for (let i = 0; i < segs; i++) {
    const a = i * 2
    idx.push(a, a + 1, a + 2, a + 1, a + 3, a + 2)
  }
  const geo = new THREE.BufferGeometry()
  geo.setAttribute('position', new THREE.Float32BufferAttribute(pos, 3))
  geo.setAttribute('uv', new THREE.Float32BufferAttribute(uv, 2))
  geo.setIndex(idx)
  return geo
}
