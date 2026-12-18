package main

import (
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"

	"insight/viewer/internal/sceneport"
)

// ImportSceneService 校验并导入 .iscene，已有场景与模型仅在内容一致时复用。
// 对话框经 app 原生实现（须在 app 创建后注册）。
type ImportSceneService struct {
	app  *application.App
	port *sceneport.Service
}

// NewImportSceneService 构造（app 创建后调用）。
func NewImportSceneService(app *application.App, port *sceneport.Service) *ImportSceneService {
	return &ImportSceneService{app: app, port: port}
}

// Import 导入 .iscene 场景包（原生打开对话框），返回场景 id；取消返回空串。
func (s *ImportSceneService) Import() (string, error) {
	src, err := s.app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter("场景包 (*.iscene)", "*.iscene;*.zip").
		SetTitle("导入场景包").
		PromptForSingleSelection()
	if err != nil || src == "" {
		return "", err // 取消
	}
	sceneID, err := s.port.Import(src)
	if err != nil {
		if errors.Is(err, sceneport.ErrBadPackage) {
			return "", fmt.Errorf("所选文件不是有效的 Insight 场景包")
		}
		return "", err
	}
	return sceneID, nil
}
