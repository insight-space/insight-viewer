import * as THREE from 'three'
import type { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import type { SceneDoc } from './types'

export type ViewPreset = 'iso' | 'top' | 'front'
export type CameraView = NonNullable<SceneDoc['camera']>

export function setupEnvironment(scene: THREE.Scene): () => void {
  scene.background = new THREE.Color(0x0b1220)
  scene.fog = new THREE.Fog(0x0b1220, 60, 160)
  const sky = new THREE.HemisphereLight(0x8899bb, 0x11151d, 1.1)
  const sun = new THREE.DirectionalLight(0xffffff, 1.4)
  sun.position.set(5, 10, 7)
  const grid = new THREE.GridHelper(50, 50, 0x1d2b42, 0x141d2e)
  const ground = new THREE.Mesh(
    new THREE.PlaneGeometry(400, 400),
    new THREE.MeshStandardMaterial({ color: 0x0d1523 })
  )
  ground.rotation.x = -Math.PI / 2
  ground.position.y = -0.02
  scene.add(sky, sun, grid, ground)
  return () => {
    scene.remove(sky, sun, grid, ground)
    grid.dispose()
    ground.geometry.dispose()
    ground.material.dispose()
    sun.dispose()
    sky.dispose()
    scene.background = scene.fog = null
  }
}

export function readCamera(camera: THREE.PerspectiveCamera, orbit: OrbitControls): CameraView {
  return { position: camera.position.toArray(), target: orbit.target.toArray(), fov: camera.fov }
}

function fitDistance(camera: THREE.PerspectiveCamera, radius: number): number {
  const half = THREE.MathUtils.degToRad(camera.fov / 2)
  const narrow = Math.atan(Math.tan(half) * Math.min(1, camera.aspect))
  return 1.08 * Math.max(radius, .25) / Math.sin(narrow)
}

/** 工程镜头按原值恢复。预设用包围球及较窄方向的视场角适配视口。 */
export function setView(camera: THREE.PerspectiveCamera, orbit: OrbitControls, box: THREE.Box3,
  view: CameraView | ViewPreset = 'iso'): void {
  // 先清除切换前残留的平移、缩放和旋转惯性。
  const damping = orbit.enableDamping
  orbit.enableDamping = false
  orbit.update()
  if (typeof view === 'string') {
    camera.fov = 50
    const sphere = box.getBoundingSphere(new THREE.Sphere())
    const distance = box.isEmpty() ? 20 : fitDistance(camera, sphere.radius)
    orbit.target.copy(sphere.center)
    const dir = view === 'iso' ? new THREE.Vector3(1, .75, 1)
      : view === 'top' ? new THREE.Vector3(0, 1, .0001) : new THREE.Vector3(0, 0, 1)
    camera.position.copy(orbit.target).addScaledVector(dir.normalize(), distance)
  } else {
    camera.fov = view.fov
    camera.position.set(...view.position)
    orbit.target.set(...view.target)
  }
  camera.updateProjectionMatrix()
  orbit.update()
  orbit.enableDamping = damping
}

export function focusObject(camera: THREE.PerspectiveCamera, orbit: OrbitControls, root: THREE.Object3D): void {
  const box = new THREE.Box3().setFromObject(root, true)
  if (box.isEmpty()) return
  const center = box.getCenter(new THREE.Vector3())
  const dir = camera.position.clone().sub(orbit.target)
  if (!dir.lengthSq()) dir.set(1, .75, 1)
  const distance = fitDistance(camera, box.getBoundingSphere(new THREE.Sphere()).radius)
  setView(camera, orbit, box, {
    position: dir.setLength(distance).add(center).toArray(), target: center.toArray(), fov: camera.fov
  })
}
