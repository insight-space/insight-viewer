import { FlowRibbonBase } from './FlowPath'
import type { FlowSurfaceData } from './types'

/** 带状输送面。底纹保持半透明，箭头沿路径前进。 */
export class FlowSurface extends FlowRibbonBase<FlowSurfaceData> {
  constructor(data: FlowSurfaceData) {
    super(data, 0.75)
  }

  protected paint(color: string): void {
    const ctx = this.canvas.getContext('2d')!
    ctx.clearRect(0, 0, 64, 32)
    ctx.save()
    ctx.fillStyle = color
    ctx.globalAlpha = 0.18
    ctx.fillRect(0, 0, 64, 32)
    ctx.restore()
    ctx.strokeStyle = color
    ctx.lineWidth = 6
    ctx.lineJoin = ctx.lineCap = 'round'
    ctx.beginPath()
    ctx.moveTo(10, 6)
    ctx.lineTo(36, 16)
    ctx.lineTo(10, 26)
    ctx.stroke()
  }
}
