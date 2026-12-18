import * as THREE from 'three'
import type { AnchorRef, SceneDoc, SceneTransform, SceneTwin, Vec3 } from './types'

export function matrix({ p, r, s }: SceneTransform): THREE.Matrix4 {
  const [x, y, z] = r.map(THREE.MathUtils.degToRad)
  const orientation = new THREE.Quaternion().setFromEuler(new THREE.Euler(x, y, z))
  return new THREE.Matrix4().compose(new THREE.Vector3(...p), orientation, new THREE.Vector3(...s))
}

export function pathPoint(position: Vec3, model: THREE.Matrix4, path: THREE.Matrix4): Vec3 {
  return new THREE.Vector3(...position).applyMatrix4(model).applyMatrix4(path.clone().invert()).toArray()
}

// 两端均从固定修订和实例引用取点，加载或拖动时不改写传入文档。
export class Connections {
  private models
  private assets
  constructor(readonly doc: SceneDoc) {
    this.models = new Map(doc.twins.map(t => [t.id, t]))
    this.assets = new Map(doc.assets?.map(a => [a.id, a]))
  }

  twin(id: string) { return this.models.get(id) }

  anchor({ twinId, anchorId }: AnchorRef) {
    const model = this.models.get(twinId)
    const anchor = model?.assetId && this.assets.get(model.assetId)?.anchors?.find(a => a.id === anchorId)
    if (!model || !anchor) throw Error(twinId + ' 缺少锚点 ' + anchorId)
    return { model, position: anchor.position }
  }

  points(t: SceneTwin, moving?: THREE.Object3D) {
    const data = t.pipe ?? t.line ?? t.surface
    if (!data) throw Error(t.id + ' 缺少路径')
    const points = data.points.slice()
    const frame = (obj: SceneTwin) => moving?.name === obj.id ? moving.matrix : matrix(obj.transform)
    for (const side of ['start','end'] as const) {
      const ref = t[side]
      if (!ref) continue
      const { model, position } = this.anchor(ref)
      points[side === 'start' ? 0 : points.length - 1] = pathPoint(position, frame(model), frame(t))
    }
    return points
  }
}
