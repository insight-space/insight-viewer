import * as THREE from 'three'
import type { Vec3 } from './types'

// 独立于模型包围盒，避免影响落地、吸附和框选。引线保持世界长度，文字始终面向相机。
export class ModelLabel {
  readonly root = new THREE.Group()
  private leader = new THREE.Line(new THREE.BufferGeometry(),
    new THREE.LineBasicMaterial({ color: 0x71d9ff, depthTest: false, depthWrite: false, transparent: true }))
  private sprite: THREE.Sprite

  constructor(id: string, readonly text: string) {
    const canvas = document.createElement('canvas')
    const g = canvas.getContext('2d')!
    const font = '600 32px "Microsoft YaHei", sans-serif'
    g.font = font
    canvas.width = Math.min(2048, Math.ceil(g.measureText(text).width) + 48)
    canvas.height = 64
    g.font = font
    g.textBaseline = 'middle'
    g.textAlign = 'center'
    g.fillStyle = 'rgba(10,31,51,0.94)'
    g.fillRect(0, 0, canvas.width, canvas.height)
    g.fillStyle = '#71d9ff'
    g.fillRect(0, 0, 6, canvas.height)
    g.fillStyle = '#f2fbff'
    g.fillText(text, canvas.width / 2, 32, canvas.width - 32)
    const map = new THREE.CanvasTexture(canvas)
    map.colorSpace = THREE.SRGBColorSpace
    this.sprite = new THREE.Sprite(new THREE.SpriteMaterial({
      map, depthTest: false, depthWrite: false, toneMapped: false, sizeAttenuation: false
    }))
    this.sprite.scale.set(.032 * canvas.width / canvas.height, .032, 1)
    this.leader.geometry.setAttribute('position', new THREE.Float32BufferAttribute(new Float32Array(6), 3))
    this.leader.renderOrder = 10
    this.sprite.renderOrder = 11
    this.root.name = 'label:' + id
    this.root.add(this.leader, this.sprite)
  }

  place(anchor: Vec3, frame: THREE.Matrix4, offset: Vec3) {
    this.root.position.set(...anchor).applyMatrix4(frame)
    const tip = this.sprite.position.set(...offset)
    this.leader.visible = tip.lengthSq() > 0
    const geometry = this.leader.geometry
    const points = geometry.getAttribute('position')
    points.setXYZ(1, tip.x, tip.y, tip.z)
    points.needsUpdate = true
    geometry.computeBoundingSphere()
  }

  dispose() {
    this.root.removeFromParent()
    this.leader.geometry.dispose()
    this.leader.material.dispose()
    this.sprite.material.map?.dispose()
    this.sprite.material.dispose()
  }
}
