// 场景数据契约（与 internal/scene 的 SceneTwin/SceneDoc 对齐，r 角度用度）
export type Vec3 = [number, number, number]

export interface SceneTransform {
  p: Vec3 // 位置 [x,y,z] 米
  r: Vec3 // 旋转 [rx,ry,rz] 度
  s: Vec3 // 缩放 [sx,sy,sz]
}

// 路径流动组件公共参数（管道/线/面的路径与动画字段）
export interface FlowPathData {
  orthogonal?: boolean // 在世界坐标中沿轴连接固定折点
  points: Vec3[] // 路径折点（局部坐标，米），至少 2 个
  speed: number // 流速（米/秒，负值反向）
  color: string // 流纹颜色 #rrggbb
  period: number // 纹理周期对应的长度（米）
  autoreverse?: boolean // 正反交替流动（三角波相位）
  beginPercent?: number // 起始相位 0..1（多段衔接同步用）
}

// 流动管道参数（type === 'flowpipe' 的 twin 专属，其余 twin 无此字段）
export interface FlowPipeData extends FlowPathData {
  radius: number // 管半径（米）
}

// 流动线参数（type === 'flowline' 的 twin 专属）
export interface FlowLineData extends FlowPathData {
  width: number // 线宽（米）
}

// 流动面参数（type === 'flowsurface' 的 twin 专属）
export interface FlowSurfaceData extends FlowPathData {
  width: number // 带宽（米）
}

// 数据绑定条件：字段 + 操作符 + 值（string/number/bool）
export interface BindingCond {
  field: string
  op: 'eq' | 'ne' | 'gt' | 'lt'
  value?: string | number | boolean
}

// twin 数据绑定：声明对象在数据叙事中的角色与字段条件
// （规范见 docs/数据绑定规范.md；role ∈ route-origin | route-waypoint | route-sink | station）
export interface TwinBinding {
  spec: string // 数据规范 id（data/dataspecs/{specId}）
  role: string
  when?: BindingCond
}

export type FlowComponent = 'flowpipe' | 'flowline' | 'flowsurface'

export interface AnchorRef {
  twinId: string
  anchorId: string
}

export interface SceneAsset {
  id: string
  revision: number
  anchors?: { id: string; position: Vec3; direction: Vec3 }[]
}

export interface SceneSpec {
  id: string
  revision: number
  fields: string[]
}

export interface SceneTwin {
  locked?: boolean
  id: string
  component: 'model' | FlowComponent
  type: string // 模板 id、llm 或流动组件类型
  name: string
  assetId?: string // 模型实例指向 assets 中的固定修订
  transform: SceneTransform
  label?: { anchorId: string; text: string; offset: Vec3 } // 引线偏移为世界坐标（米）
  start?: AnchorRef
  end?: AnchorRef
  pipe?: FlowPipeData
  line?: FlowLineData
  surface?: FlowSurfaceData
  bindings?: TwinBinding[]
}

export interface FloorPlan {
  image: string
  width: number
  depth: number
  x: number
  z: number
  rotation: number
  opacity: number
  hidden?: boolean
  locked?: boolean
  publish?: boolean
}

export interface Zone {
  name: string
  points: Vec3[]
  height: number
  color: string
  locked?: boolean
}

export interface Layout {
  floor?: { width: number; depth: number; color: string }
  plan?: FloorPlan
  zones?: Zone[]
  step?: number
  snap?: boolean
}

export interface SceneDoc {
  layout?: Layout
  version: '1.1'
  project: string
  twins: SceneTwin[]
  revision: number
  unit: 'm'
  camera?: { position: Vec3; target: Vec3; fov: number }
  assets?: SceneAsset[]
  specs?: SceneSpec[]
}
