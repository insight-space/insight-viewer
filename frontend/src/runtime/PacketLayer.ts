import * as THREE from 'three'

/** 回放事件（与 internal/logreplay.LogEvent 字段一致） */
export interface PacketEvent {
  time: number
  queryNo: string
  channel: string
  product: string
  cacheHit: boolean
  status: string
  responseTime: number
  amount: number
  customerId: number
}

/**
 * 日志回放脉冲层：一条查询事件 = 一个发光数据包沿流水线运动。
 * 路由锚点绑定「云港·数据工厂」场景布局（docs/数据工厂可视化场景设计.md §4）。
 */

type P = [number, number, number]

const CHANNEL_Z: Record<string, number> = {
  XUNFENG: -5,
  LANJING: -2.5,
  FEIYU: 0,
  QIANLI: 2.5,
  SELF: 5
}
const SILO_X = -15
const SILO_TOP_Y = 1.4
const BELT_TAIL: P = [-12.3, 0.95, 0]
const BELT_HEAD: P = [-3.5, 0.95, 0]
const GATEWAY: P = [0.5, 2.6, 0]
const PROC_IN: P = [3.4, 1.9, 0]
const PROC_OUT: P = [4.7, 1.6, 0]
const PUMP_IN: P = [6.15, 1.0, 0]
const PUMP_OUT: P = [7.85, 1.0, 0]
const REDIS_TOP: P = [4, 2.8, -3.5]
const DOORS: P[] = [
  [19.2, 1.4, -1.6],
  [19.2, 1.4, 1.6]
]

function routeFor(ev: PacketEvent): P[] {
  const z = CHANNEL_Z[(ev.channel ?? '').toUpperCase()] ?? CHANNEL_Z.FEIYU
  const door = DOORS[ev.customerId % DOORS.length] ?? DOORS[0]
  if (ev.status === 'FAILED' || ev.status === 'TIMEOUT') {
    return [[SILO_X, SILO_TOP_Y, z], BELT_TAIL, BELT_HEAD, GATEWAY, PROC_IN]
  }
  if (ev.cacheHit) {
    return [REDIS_TOP, [1.5, 3.4, -0.9], [0.5, 2.8, 0], [8, 2.5, 0], [14, 2.0, 0], door]
  }
  return [
    [SILO_X, SILO_TOP_Y, z],
    BELT_TAIL,
    BELT_HEAD,
    GATEWAY,
    PROC_IN,
    PROC_OUT,
    PUMP_IN,
    PUMP_OUT,
    [12, 1.8, 0],
    door
  ]
}

const MAX_PACKETS = 200

class Packet {
  readonly sprite: THREE.Sprite
  private route: P[] = []
  private segLens: number[] = []
  private total = 0
  private duration = 1
  private size = 0.3
  t = 0
  active = false

  constructor(map: THREE.Texture) {
    this.sprite = new THREE.Sprite(
      new THREE.SpriteMaterial({
        map,
        transparent: true,
        blending: THREE.AdditiveBlending,
        depthWrite: false
      })
    )
    this.sprite.renderOrder = 3
    this.sprite.visible = false
  }

  spawn(ev: PacketEvent): void {
    this.route = routeFor(ev)
    this.segLens = []
    this.total = 0
    for (let i = 0; i + 1 < this.route.length; i++) {
      const dx = this.route[i + 1][0] - this.route[i][0]
      const dy = this.route[i + 1][1] - this.route[i][1]
      const dz = this.route[i + 1][2] - this.route[i][2]
      const l = Math.sqrt(dx * dx + dy * dy + dz * dz)
      this.segLens.push(l)
      this.total += l
    }
    this.duration = Math.min(Math.max(ev.responseTime / 1000, 0.8), 5)
    const fail = ev.status === 'FAILED' || ev.status === 'TIMEOUT'
    this.size = 0.28 + Math.min(ev.amount, 15) * 0.012
    const mat = this.sprite.material as THREE.SpriteMaterial
    mat.color.set(fail ? '#ff4444' : ev.cacheHit ? '#00e5ff' : '#3399ff')
    mat.opacity = 0
    this.t = 0
    this.active = true
    this.sprite.visible = true
    this.place(0)
  }

  private place(k: number): void {
    let d = k * this.total
    let i = 0
    while (i < this.segLens.length - 1 && d > this.segLens[i]) {
      d -= this.segLens[i]
      i++
    }
    const f = this.segLens[i] > 0 ? d / this.segLens[i] : 0
    const a = this.route[i]
    const b = this.route[i + 1] ?? a
    this.sprite.position.set(
      a[0] + (b[0] - a[0]) * f,
      a[1] + (b[1] - a[1]) * f,
      a[2] + (b[2] - a[2]) * f
    )
  }

  update(dt: number): boolean {
    if (!this.active) return false
    this.t += dt / this.duration
    if (this.t >= 1) {
      this.active = false
      this.sprite.visible = false
      return false
    }
    this.place(this.t)
    const mat = this.sprite.material as THREE.SpriteMaterial
    const fade = this.t < 0.12 ? this.t / 0.12 : this.t > 0.88 ? (1 - this.t) / 0.12 : 1
    mat.opacity = 0.85 * fade
    const pulse = this.size * (1 + 0.18 * Math.sin(this.t * 14))
    this.sprite.scale.set(pulse, pulse, 1)
    return true
  }
}

export class PacketLayer {
  private root = new THREE.Group()
  private pool: Packet[] = []
  private live: Packet[] = []
  private tex: THREE.CanvasTexture

  constructor(scene: THREE.Scene) {
    this.tex = makeGlowTexture()
    scene.add(this.root)
  }

  feed(events: PacketEvent[]): void {
    if (!events?.length) return
    for (const ev of events) {
      if (this.live.length >= MAX_PACKETS) return
      const p = this.pool.pop() ?? this.createPacket()
      p.spawn(ev)
      this.live.push(p)
    }
  }

  private createPacket(): Packet {
    const p = new Packet(this.tex)
    this.root.add(p.sprite)
    return p
  }

  update(dt: number): void {
    for (let i = this.live.length - 1; i >= 0; i--) {
      if (!this.live[i].update(dt)) {
        this.pool.push(this.live[i])
        this.live.splice(i, 1)
      }
    }
  }

  clear(): void {
    for (const p of this.live) {
      p.active = false
      p.sprite.visible = false
      this.pool.push(p)
    }
    this.live.length = 0
  }

  dispose(): void {
    this.clear()
    for (const p of this.pool) (p.sprite.material as THREE.SpriteMaterial).dispose()
    this.pool.length = 0
    this.tex.dispose()
    this.root.clear()
    this.root.removeFromParent()
  }
}

function makeGlowTexture(): THREE.CanvasTexture {
  const c = document.createElement('canvas')
  c.width = c.height = 64
  const ctx = c.getContext('2d')!
  const g = ctx.createRadialGradient(32, 32, 2, 32, 32, 30)
  g.addColorStop(0, 'rgba(255,255,255,1)')
  g.addColorStop(0.25, 'rgba(255,255,255,0.85)')
  g.addColorStop(0.6, 'rgba(255,255,255,0.25)')
  g.addColorStop(1, 'rgba(255,255,255,0)')
  ctx.fillStyle = g
  ctx.fillRect(0, 0, 64, 64)
  const tex = new THREE.CanvasTexture(c)
  tex.colorSpace = THREE.SRGBColorSpace
  return tex
}
