import * as THREE from 'three'
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js'

export function glbReader(read: (id: string) => Promise<string | null>) {
  const loader = new GLTFLoader()
  return async (id: string) => {
    const b64 = await read(id)
    if (!b64) throw Error('GLB 数据为空')
    const binary = atob(b64)
    const buffer = new Uint8Array(binary.length)
    for (let i = 0; i < binary.length; i++) buffer[i] = binary.charCodeAt(i)
    const gltf = await loader.parseAsync(buffer.buffer, '')
    return gltf.scene
  }
}

// 单份 GLB 内的节点可以复用几何、材质、纹理和解码后的位图。
function disposeModel(root: THREE.Object3D): void {
  const resources = new Set<THREE.BufferGeometry | THREE.Material | THREE.Texture>()
  const images = new Set<ImageBitmap>()
  root.traverse(node => {
    const mesh = node as THREE.Mesh
    if (mesh.geometry) resources.add(mesh.geometry)
    const materials = Array.isArray(mesh.material) ? mesh.material : [mesh.material]
    for (const material of materials) {
      if (!material || resources.has(material)) continue
      resources.add(material)
      for (const value of Object.values(material)) {
        if (!value?.isTexture) continue
        resources.add(value)
        if (value.image?.close) images.add(value.image)
      }
    }
  })
  for (const resource of resources) resource.dispose()
  for (const image of images) image.close()
}

// Sculta 导出的部件是同一根下的独立静态节点。仅在场景副本合批，
// 实例索引保留命中部件名，根对象继续承载孪生体选择、位姿和绑定。
export function instanceParts(root: THREE.Object3D): void {
  const groups = new Map<string, THREE.Mesh[]>()
  for (const node of root.children) {
    if (!(node instanceof THREE.Mesh) || !node.userData.sculta?.watertight ||
        !node.visible || node.children.length || node instanceof THREE.InstancedMesh ||
        node instanceof THREE.SkinnedMesh || node.morphTargetInfluences || node.animations.length) continue
    const mat = node.material
    if (Array.isArray(mat) || !mat.visible || mat.transparent || mat.transmission > 0) continue
    if (node.matrixAutoUpdate) node.updateMatrix()
    if (node.matrix.determinant() <= 0) continue
    const key = [node.geometry.uuid, mat.uuid, node.layers.mask, node.castShadow, node.receiveShadow,
      node.renderOrder, node.frustumCulled].join('/')
    const group = groups.get(key)
    if (group) group.push(node)
    else groups.set(key, [node])
  }
  for (const parts of groups.values()) {
    if (parts.length < 3) continue
    const first = parts[0]
    const batch = new THREE.InstancedMesh(first.geometry, first.material, parts.length)
    batch.layers.mask = first.layers.mask
    batch.castShadow = first.castShadow
    batch.receiveShadow = first.receiveShadow
    batch.renderOrder = first.renderOrder
    batch.frustumCulled = first.frustumCulled
    batch.userData.partNames = parts.map(part => part.name)
    parts.forEach((part, i) => batch.setMatrixAt(i, part.matrix))
    batch.computeBoundingBox()
    batch.computeBoundingSphere()
    root.remove(...parts)
    root.add(batch)
  }
}

interface Asset {
  refs: number
  ready: Promise<THREE.Object3D>
  root?: THREE.Object3D
}

export interface ModelRef {
  ready: Promise<THREE.Object3D>
  release(): void
}

/** 按修订合并在途读取。每个实例（含替换预加载）持有一次引用。 */
export class ModelPool {
  private assets = new Map<string, Asset>()

  constructor(private read: (id: string) => Promise<THREE.Object3D>) {}

  acquire(id: string, revision: number): ModelRef {
    const key = id + '@' + revision
    let asset = this.assets.get(key)
    if (!asset) {
      const slot: Asset = { refs: 0, ready: this.read(id) }
      this.assets.set(key, slot)
      slot.ready.then(root => {
        if (slot.refs) slot.root = root
        else disposeModel(root)
      }, () => {
        if (this.assets.get(key) === slot) this.assets.delete(key)
      })
      asset = slot
    }
    asset.refs++
    let released = false
    return {
      ready: asset.ready,
      release: () => {
        if (released) return
        released = true
        if (--asset.refs) return
        if (this.assets.get(key) === asset) this.assets.delete(key)
        if (asset.root) disposeModel(asset.root)
      }
    }
  }
}
