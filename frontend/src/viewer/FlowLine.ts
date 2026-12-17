import { FlowRibbonBase } from './FlowPath'
import type { FlowLineData } from './types'

/** 流动线：沿路径的窄平带 + 居中箭头纹理（流向指示），加色发光风。 */
export class FlowLine extends FlowRibbonBase<FlowLineData> {
  constructor(data: FlowLineData) {
    super(data, 0.9)
  }

  protected paint(hex: string): void {
    const g = this.canvas.getContext('2d')!
    g.clearRect(0, 0, 64, 32)
    g.strokeStyle = hex
    g.lineWidth = 5
    g.lineCap = 'round'
    g.lineJoin = 'round'
    g.beginPath()
    g.moveTo(16, 12)
    g.lineTo(34, 16)
    g.lineTo(16, 20)
    g.stroke()
  }
}
