package main

import (
	"embed"
	"log"
	"runtime"

	"insight/viewer/internal/asset"
	"insight/viewer/internal/config"
	"insight/viewer/internal/logreplay"
	"insight/viewer/internal/scene"
	"insight/viewer/internal/sceneport"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Wails uses Go's `embed` package to embed the frontend files into the binary.
// Any files in the frontend/dist folder will be embedded into the binary and
// made available to the frontend.
//
//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// 数据根目录：config.yaml 显式配置优先，否则向上查找工作区共享 insight-data 目录
	cfg := config.Load()
	dataRoot, err := config.ResolveDataRoot(cfg.DataRoot)
	if err != nil {
		log.Fatal(err)
	}
	sceneSvc := scene.NewService(dataRoot)
	assetSvc := asset.NewService(dataRoot)
	portSvc := sceneport.NewService(dataRoot)

	app := application.New(application.Options{
		Name:        "Insight Viewer",
		Description: "Insight 数字孪生大屏驾驶舱",
		Services: []application.Service{
			application.NewService(sceneSvc),
			application.NewService(assetSvc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Insight Viewer",
		Width:     1600,
		Height:    900,
		Frameless: runtime.GOOS == "windows" || runtime.GOOS == "linux",
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 52,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(8, 16, 32), // #081020，对齐大屏底色防加载闪烁
		URL:              "/",
	})

	// 窗口服务：全屏切换（替代 web 版 document.requestFullscreen）
	app.RegisterService(application.NewService(NewWindowService(win)))

	// 日志回放服务：事件批量经窗口 EmitEvent 推前端；文件对话框注入原生实现
	logSvc := logreplay.NewProjectService(
		func(name string, data any) { win.EmitEvent(name, data) },
		func(title string) (string, error) {
			return app.Dialog.OpenFile().
				CanChooseFiles(true).
				CanChooseDirectories(false).
				AddFilter("日志文件 (LOG/CSV/TSV/JSONL)", "*.log;*.csv;*.tsv;*.jsonl;*.json;*.txt").
				SetTitle(title).
				PromptForSingleSelection()
		},
		func() string { return dataRoot },
	)
	app.RegisterService(application.NewService(logSvc))

	// 场景包导入：.iscene 解包入数据根（studio 导出的场景在此打开）
	app.RegisterService(application.NewService(NewImportSceneService(app, portSvc)))

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
