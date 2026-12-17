/** 场景与流动组件数据类型（与 studio SceneDoc v1.0 / data/scenes/*.json 一致） */
export type Vec3 = [number, number, number]

export interface SceneTransform {
  p: Vec3
  r: Vec3
  s: Vec3
}

export interface FlowPathDataBase {
  points: Vec3[]
  speed: number
  color: string
  period: number
  autoreverse?: boolean
  beginPercent?: number
}

export interface FlowPipeData extends FlowPathDataBase {
  radius: number
}

export interface FlowLineData extends FlowPathDataBase {
  width: number
}

export interface SceneTwin {
  id: string
  type: string
  name: string
  assetId: string
  asset: string
  transform: SceneTransform
  pipe?: FlowPipeData
  line?: FlowLineData
}

export interface SceneDoc {
  version: string
  project: string
  twins: SceneTwin[]
}
