import * as T from 'three'
import type { Layout } from './types'

// 地面、底图和分区与对象层独立。Y=0 是标高基准，平面分层避免深度冲突。
export class LayoutLayer {
  private group = new T.Group()
  private platforms: T.Mesh[] = []
  private map?: T.Texture
  private source = ''

  constructor(private scene: T.Scene, private onError?: (message: string) => void) {}

  set(site?: Layout, editing = false) {
    const plan = site?.plan
    const show = plan && (editing ? !plan.hidden : plan.publish)
    this.reset(show ? plan.image : '')
    if (!site) return
    this.scene.add(this.group)
    const floor = site.floor
    if (floor) {
      const plane = new T.Mesh(new T.PlaneGeometry(floor.width, floor.depth),
        new T.MeshBasicMaterial({ color: floor.color, side: T.DoubleSide }))
      plane.rotation.x = -Math.PI / 2
      plane.position.y = -0.014
      this.group.add(plane)
    }
    if (show) {
      if (!this.map) {
        const map = new T.TextureLoader().load(plan.image, undefined, undefined, () => {
          if (map === this.map) this.onError?.('底图解码失败，请检查 PNG 或 JPG 文件')
        })
        map.colorSpace = T.SRGBColorSpace
        this.map = map
      }
      const plane = new T.Mesh(new T.PlaneGeometry(plan.width, plan.depth),
        new T.MeshBasicMaterial({ map: this.map, opacity: plan.opacity, transparent: true, depthWrite: false }))
      plane.rotation.set(-Math.PI / 2, T.MathUtils.degToRad(plan.rotation), 0, 'YXZ')
      plane.position.set(plan.x, -0.008, plan.z)
      plane.renderOrder = -3
      this.group.add(plane)
    }
    for (const zone of site.zones ?? []) {
      const shape = new T.Shape(zone.points.map(([x,,z]) => new T.Vector2(x, -z)))
      const raised = zone.height > 0
      const geometry = raised ? new T.ExtrudeGeometry(shape, { depth: zone.height, bevelEnabled: false }) : new T.ShapeGeometry(shape)
      const mesh = new T.Mesh(geometry, new T.MeshBasicMaterial({
        color: zone.color, transparent: true, opacity: raised ? 0.65 : 0.32, side: T.DoubleSide, depthWrite: false
      }))
      mesh.name = zone.name
      mesh.rotation.x = -Math.PI / 2
      if (!raised) mesh.position.y = -0.004
      mesh.renderOrder = -2
      this.group.add(mesh)
      if (raised) this.platforms.push(mesh)
      const outline = new T.LineLoop(
        new T.BufferGeometry().setFromPoints(zone.points.map(([x,,z]) => new T.Vector3(x, zone.height, z))),
        new T.LineBasicMaterial({ color: zone.color, transparent: true })
      )
      outline.renderOrder = -1
      this.group.add(outline)
    }
    this.group.updateMatrixWorld(true)
  }

  bounds() { return new T.Box3().setFromObject(this.group, true) }

  hit(ray: T.Raycaster) {
    return ray.intersectObjects(this.platforms, false)[0]?.point
      ?? ray.ray.intersectPlane(new T.Plane(new T.Vector3(0, 1, 0)), new T.Vector3())
  }

  private reset(image: string) {
    this.scene.remove(this.group)
    for (const obj of this.group.children) {
      if (obj instanceof T.Mesh || obj instanceof T.LineLoop) {
        obj.geometry.dispose()
        obj.material.dispose()
      }
    }
    this.group.clear()
    this.platforms = []
    if (this.source !== image) {
      this.map?.dispose()
      this.map = undefined
      this.source = image
    }
  }

  clear() { this.reset('') }
}
