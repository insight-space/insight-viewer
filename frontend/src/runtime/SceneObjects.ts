import * as THREE from 'three'
import { Connections, matrix } from './connections'
import { ModelLabel } from './ModelLabel'
import { FlowPipe } from './FlowPipe'
import { FlowLine } from './FlowLine'
import { FlowSurface } from './FlowSurface'
import type { FlowPathBase } from './FlowPath'
import { instanceParts, ModelPool, type ModelRef } from './models'
import type { FlowPathData, SceneDoc, SceneTransform, SceneTwin } from './types'

export function place(root: THREE.Object3D, { p, r, s }: SceneTransform): void {
  root.position.set(...p)
  const [x, y, z] = r.map(THREE.MathUtils.degToRad)
  root.rotation.set(x, y, z)
  root.scale.set(...s)
}

function makeFlow(twin: SceneTwin, points?: FlowPathData['points']): FlowPathBase<FlowPathData> {
  if (twin.component === 'flowpipe' && twin.pipe) return new FlowPipe(points ? { ...twin.pipe, points } : twin.pipe)
  if (twin.component === 'flowline' && twin.line) return new FlowLine(points ? { ...twin.line, points } : twin.line)
  if (twin.component === 'flowsurface' && twin.surface) return new FlowSurface(points ? { ...twin.surface, points } : twin.surface)
  throw Error('组件或路径无效 ' + twin.component)
}

export interface PreparedModel {
  root: THREE.Object3D
  ref: ModelRef
}

export class SceneObjects {
  readonly entries = new Map<string, THREE.Object3D>()
  readonly flows = new Map<string, FlowPathBase<FlowPathData>>()
  private owners = new Map<THREE.Object3D, string>()
  private refs = new Map<string, ModelRef>()
  private hidden = new Set<string>()
  private models: ModelPool
  private epoch = 0
  private labels = new Map<string, ModelLabel>()
  connections?: Connections

  constructor(private scene: THREE.Scene, read: (id: string) => Promise<THREE.Object3D>) {
    this.models = new ModelPool(read)
  }

  async load(doc: SceneDoc, progress?: (loaded: number, total: number) => void): Promise<string[] | null> {
    this.clear()
    this.connections = new Connections(doc)
    const epoch = this.epoch
    const revisions = new Map(doc.assets?.map(a => [a.id, a.revision]))
    const twins = doc.twins ?? []
    let done = 0
    progress?.(0, twins.length)
    const errors = await Promise.all(twins.map(async t => {
      try {
        await this.add(t, t.assetId ? revisions.get(t.assetId) : undefined)
        return ''
      } catch (e) {
        return e instanceof Error ? e.message : String(e)
      } finally {
        if (epoch === this.epoch) progress?.(++done, twins.length)
      }
    }))
    return epoch === this.epoch ? errors.filter(Boolean) : null
  }

  async add(twin: SceneTwin, revision?: number): Promise<boolean> {
    const { id, assetId } = twin
    this.remove(id)
    if (twin.component !== 'model') {
      try {
        const link = (twin.start || twin.end) && this.connections
        const flow = makeFlow(twin, link ? link.points(twin) : undefined)
        this.flows.set(id, flow)
        this.attach(twin, flow.root)
        if (flow.orthogonal) flow.sync()
        return true
      } catch (e) {
        this.remove(id)
        throw Error('对象 ' + id + ' 创建失败：' + e)
      }
    }
    if (!assetId || !revision) throw Error('对象 ' + id + ' 缺少资产或修订 ' + (assetId ?? ''))
    const ref = this.models.acquire(assetId, revision)
    this.refs.set(id, ref)
    try {
      const source = await ref.ready
      if (this.refs.get(id) !== ref) return false
      this.attach(twin, source.clone(true))
      return true
    } catch (e) {
      if (this.refs.get(id) !== ref) return false
      this.remove(id)
      throw Error('对象 ' + id + ' 的资产 ' + assetId + '（修订 ' + revision + '）加载失败：' + e)
    }
  }

  async prepare(id: string, revision: number): Promise<PreparedModel> {
    const ref = this.models.acquire(id, revision)
    try {
      return { root: (await ref.ready).clone(true), ref }
    } catch (e) {
      ref.release()
      throw e
    }
  }

  replace(twin: SceneTwin, prepared: PreparedModel): void {
    const visible = !this.hidden.has(twin.id)
    this.remove(twin.id)
    this.refs.set(twin.id, prepared.ref)
    this.attach(twin, prepared.root)
    this.setVisible(twin.id, visible)
  }

  private attach(twin: SceneTwin, root: THREE.Object3D): void {
    if (twin.component === 'model') instanceParts(root)
    root.name = twin.id
    root.visible = !this.hidden.has(twin.id)
    place(root, twin.transform)
    this.scene.add(root)
    this.entries.set(twin.id, root)
    this.owners.set(root, twin.id)
    if (twin.component === 'model') this.syncLabel(twin.id)
  }

  // 文档命令完成后更新索引。撤销重做可能会替换整个文档。
  syncConnections(doc: SceneDoc) {
    this.connections = new Connections(doc)
    for (const t of doc.twins) if (t.label || this.labels.has(t.id)) this.syncLabel(t.id)
  }

  private syncLabel(id: string, preview?: THREE.Matrix4) {
    const model = this.entries.get(id)
    const label = this.connections?.twin(id)?.label
    let current = this.labels.get(id)
    if (current && current.text !== label?.text) {
      current.dispose()
      this.labels.delete(id)
      current = undefined
    }
    if (!label || !model || !this.connections) return
    const { model: twin, position } = this.connections.anchor({ twinId: id, anchorId: label.anchorId })
    if (!current) {
      current = new ModelLabel(id, label.text)
      this.labels.set(id, current)
      this.scene.add(current.root)
    }
    current.root.visible = model.visible
    current.place(position, preview ?? matrix(twin.transform), label.offset)
  }

  private syncPath(t: SceneTwin, moving?: THREE.Object3D) {
    const flow = this.flows.get(t.id)
    const data = t.pipe ?? t.line ?? t.surface
    if (!flow || !data) return
    if ((t.start || t.end) && this.connections) {
      flow.sync({ ...data, points: this.connections.points(t, moving) })
    } else if (data.orthogonal) flow.sync(data)
  }

  previewConnections(id: string) {
    const moving = this.entries.get(id)
    if (!moving || !this.connections) return
    moving.updateMatrix()
    this.syncLabel(id, moving.matrix)
    for (const t of this.connections.doc.twins) {
      if (t.id === id || t.start?.twinId === id || t.end?.twinId === id) this.syncPath(t, moving)
    }
  }

  owner(hit: THREE.Object3D): string | null {
    for (let node: THREE.Object3D | null = hit; node; node = node.parent) {
      const id = this.owners.get(node)
      if (id) return id
    }
    return null
  }

  setVisible(id: string, visible: boolean): void {
    const root = this.entries.get(id)
    if (!root && !this.refs.has(id)) return
    if (visible) this.hidden.delete(id)
    else this.hidden.add(id)
    if (root) root.visible = visible
    const label = this.labels.get(id)
    if (label) label.root.visible = visible
  }

  bounds(): THREE.Box3 {
    const box = new THREE.Box3()
    for (const root of this.entries.values()) if (root.visible) box.expandByObject(root, true)
    return box
  }

  remove(id: string): void {
    this.hidden.delete(id)
    const obj = this.entries.get(id)
    if (obj) {
      this.scene.remove(obj)
      for (const part of obj.children) {
        if (part instanceof THREE.InstancedMesh) part.dispose()
      }
      this.entries.delete(id)
      this.owners.delete(obj)
    }
    this.labels.get(id)?.dispose()
    this.labels.delete(id)
    this.flows.get(id)?.dispose()
    this.flows.delete(id)
    this.refs.get(id)?.release()
    this.refs.delete(id)
  }

  clear(): void {
    this.epoch++
    this.connections = undefined
    for (const id of this.refs.keys()) this.remove(id)
    for (const id of this.flows.keys()) this.remove(id)
  }
}
