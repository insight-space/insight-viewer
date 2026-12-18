# insight-viewer

Insight 数字孪生平台**大屏驾驶舱桌面应用**（Wails3）：三栏深色大屏——3D 场景渲染（数据包脉冲、流动管道/线/面）、KPI 与图表（ECharts）同源联动、日志时间轴回放（倍速/进度/循环/演示数据）。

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
2. 底部「打开日志」选择查询日志（.log / CSV / TSV / JSONL）或「演示数据」一键回放
3. 回放中：3D 数据包脉冲（渠道料仓→网关→编排→缓存/计费→货架→出库），KPI/渠道饼图/缓存命中率/QPM 趋势/客户 TOP 同源联动
4. 图表点渠道名 → 聚焦对应 3D 料仓；⤢ 沉浸全屏（循环挂屏）

场景打开时使用工程保存的镜头。没有保存镜头时按可见对象的包围球自动取景。用「场景镜头」恢复初始视角，「全景」查看全部对象。加载失败的对象会列出 ID、资产和修订，其他对象仍可查看。

## 渲染测试

在 `frontend` 目录运行 `npm test`。脱敏样例 `tests/station.json` 用于核对两个实例、三种流动组件、镜头与端口坐标。测试在内存中构造模型，运行时只使用本仓库源码和公开依赖。独立构建可设置 `GOWORK=off`。

## 结构

```
main.go / windowservice.go     # 应用入口、窗口/全屏绑定、logreplay 注入
internal/
├── config/     # dataRoot 解析（自 studio 移植）
├── scene/      # 场景只读（List/Get）
├── asset/      # LoadGLB（base64 桥接）
└── logreplay/  # 日志解析+回放引擎（自 studio 移植 + Snapshot）
frontend/src/
├── viewer/     # Viewer3D 只读视口及 Wails 加载入口
├── runtime/    # 场景对象、GLB 实例、镜头、环境、回放脉冲与流动组件
├── components/ # KpiCards / ChartPanel(ECharts) / TimeBar / LogTicker / WindowControls
└── App.vue     # 大屏编排：场景加载、tick 事件消费、统计与 2D↔3D 联动
```

技术栈：Wails v3.1.0 · Go 1.26 · Vue 3.5 · Vite 6 · three.js 0.169 · ECharts 5。

注：数据包路由锚点目前绑定「云港·数据工厂」场景布局（见 PacketLayer.ts 常量），数据绑定运行时消费（按 twin.bindings 构建路由）为后续任务。
