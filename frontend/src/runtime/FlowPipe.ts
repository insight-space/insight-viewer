import * as THREE from 'three'
import { OrthogonalPath } from './OrthogonalPath'
import { FlowPathBase } from './FlowPath'
import type { FlowPipeData } from './types'

/** 流动管道：路径 → 双层管体（实体外观管 + 半透明流纹管），每帧滚动纹理。 */
export class FlowPipe extends FlowPathBase<FlowPipeData> {
  private baseMat: THREE.MeshStandardMaterial
  private flowMat: THREE.MeshBasicMaterial

  constructor(data: FlowPipeData) {
    super(data)
    this.baseMat = new THREE.MeshStandardMaterial({
      color: 0x2a3140,
      metalness: 0.6,
      roughness: 0.4
    })
    this.flowMat = new THREE.MeshBasicMaterial({
      map: this.flowTex,
      transparent: true,
      blending: THREE.AdditiveBlending,
      depthWrite: false
    })
    this.init()
  }

  protected size(data: FlowPipeData): number {
    return data.radius
  }

  protected rebuild(): void {
    for (const m of this.meshes) {
      this.root.remove(m)
      m.geometry.dispose()
    }
    this.meshes.length = 0
    const curve = this.curve
    const segs = curve instanceof OrthogonalPath ? curve.segments : Math.max(64, Math.ceil(curve.getLength() * 16))
    if (!segs) return
    const r = this.data.radius
    const base = new THREE.Mesh(new THREE.TubeGeometry(this.curve, segs, r, 16, false), this.baseMat)
    const flow = new THREE.Mesh(new THREE.TubeGeometry(this.curve, segs, r * 1.02, 16, false), this.flowMat)
    if (curve instanceof OrthogonalPath) {
      const uv = flow.geometry.getAttribute('uv')
      const stride = flow.geometry.parameters.radialSegments + 1
      for (let i = 0; i < uv.count; i++) uv.setX(i, curve.fraction(Math.floor(i / stride)))
    }
    flow.renderOrder = 1
    this.meshes.push(base, flow)
    this.root.add(base, flow)
    this.applyRepeat()
  }

  protected applyRepeat(): void {
    if (this.data.period <= 0) return
    const len = this.curve.getLength()
    this.flowTex.repeat.set(len / this.data.period, (2 * Math.PI * this.data.radius) / this.data.period)
  }

  protected paint(hex: string): void {
    const g = this.canvas.getContext('2d')!
    g.clearRect(0, 0, 64, 32)
    g.strokeStyle = hex
    g.lineWidth = 5
    g.lineCap = 'round'
    g.lineJoin = 'round'
    g.beginPath()
    g.moveTo(14, 9)
    g.lineTo(34, 16)
    g.lineTo(14, 23)
    g.stroke()
  }

  protected disposeMaterials(): void {
    this.baseMat.dispose()
    this.flowMat.dispose()
  }
}
