import { Curve, Matrix4, Vector3 } from 'three'
import type { Vec3 } from './types'

// 每段保留来源折点下标，自动拐点不写回文档。先升到首段标高，末段再落到端口。
export function orthogonalLegs(points: Vec3[], frame: Matrix4) {
  const inverse = frame.clone().invert()
  const legs: { start: Vector3; end: Vector3; index: number; length: number }[] = []
  const cursor = new Vector3(...points[0]).applyMatrix4(frame)
  let start = new Vector3(...points[0])
  for (let i = 1; i < points.length; i++) {
    const next = new Vector3(...points[i]).applyMatrix4(frame)
    const axes = i === points.length - 1 ? [0, 2, 1] : [1, 0, 2]
    for (const axis of axes) {
      const length = Math.abs(next.getComponent(axis) - cursor.getComponent(axis))
      if (length < 1e-9) continue
      cursor.setComponent(axis, next.getComponent(axis))
      const end = cursor.clone().applyMatrix4(inverse)
      legs.push({ start, end, index: i - 1, length })
      start = end
    }
  }
  return legs
}

// TubeGeometry 和带状网格按等分参数采样。让每个转角都有截面，并单独用世界弧长计算纹理。
export class OrthogonalPath extends Curve<Vector3> {
  private vertices: Vector3[]
  private distances = [0]

  constructor(points: Vec3[], frame: Matrix4, width: number) {
    super()
    this.vertices = [new Vector3(...points[0])]
    let distance = 0
    for (const { start, end, length } of orthogonalLegs(points, frame)) {
      const margin = Math.min(.33, Math.max(.001, width) / start.distanceTo(end))
      for (const t of [margin, 1 - margin, 1]) {
        this.vertices.push(start.clone().lerp(end, t))
        this.distances.push(distance + t * length)
      }
      distance += length
    }
  }

  get segments() { return this.vertices.length - 1 }
  getLength() { return this.distances[this.segments] }
  fraction(index: number) { return this.distances[index] / this.getLength() }

  getPoint(t: number, out = new Vector3()) {
    const u = t * this.segments
    const i = Math.min(Math.floor(u), this.segments - 1)
    return out.copy(this.vertices[i]).lerp(this.vertices[i + 1], u - i)
  }

  getPointAt(t: number, out?: Vector3) { return this.getPoint(t, out) }
  getTangentAt(t: number, out?: Vector3) { return this.getTangent(t, out) }
}
