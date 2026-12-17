# insight-viewer

Insight 数字孪生平台**大屏驾驶舱桌面应用**（Wails3）：三栏深色大屏——3D 场景渲染（数据包脉冲、流动管道/线）、KPI 与图表（ECharts）同源联动、日志时间轴回放（倍速/进度/循环/演示数据）。

自 insight-web（纯前端 web 版）迁移而来：场景与模型经 **wails3 绑定**加载（`SceneService` / `AssetService.LoadGLB` base64），日志解析与回放引擎在 Go 侧（`internal/logreplay`，自 studio 移植，原生文件对话框 + `logreplay:tick` 窗口事件）。

## 快速开始

前置：Go ≥ 1.26、[Wails v3.1.0 CLI](https://v3.wails.io/)、Node.js + npm。

```bash
wails3 dev     # 开发模式（前端 vite 9246 + 热重载）
wails3 build   # 产出 bin/viewer.exe
```

场景数据读共享数据根：`config.yaml` 显式 `dataRoot`，否则自动向上查找 `insight-data/`（models + scenes）。

## 使用

1. 头部下拉切换场景（insight-data/scenes，记忆上次选择）
2. 底部「打开日志」选择 云港 日志（.log / CSV / TSV / JSONL）或「演示数据」一键回放
3. 回放中：3D 数据包脉冲（渠道料仓→网关→编排→缓存/计费→货架→出库），KPI/渠道饼图/缓存命中率/QPM 趋势/客户 TOP 同源联动
4. 图表点渠道名 → 聚焦对应 3D 料仓；⤢ 沉浸全屏（循环挂屏）

## 结构

```
main.go / windowservice.go     # 应用入口、窗口/全屏绑定、logreplay 注入
internal/
├── config/     # dataRoot 解析（自 studio 移植）
├── scene/      # 场景只读（List/Get）
├── asset/      # LoadGLB（base64 桥接）
└── logreplay/  # 日志解析+回放引擎（自 studio 移植 + Snapshot）
frontend/src/
├── viewer/     # Viewer3D（GLB 绑定加载+缓存克隆）/ PacketLayer / Flow 组件
├── components/ # KpiCards / ChartPanel(ECharts) / TimeBar / LogTicker / WindowControls
└── App.vue     # 大屏编排：场景加载、tick 事件消费、统计与 2D↔3D 联动
```

技术栈：Wails v3.1.0 · Go 1.26 · Vue 3.5 · Vite 6 · three.js 0.169 · ECharts 5。

注：数据包路由锚点目前绑定「云港·数据工厂」场景布局（见 PacketLayer.ts 常量），数据绑定运行时消费（按 twin.bindings 构建路由）为后续任务。
