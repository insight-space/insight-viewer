// Package asset 提供共享资产库读取服务（读 {dataRoot}/models/，由 modeler 写入）。
// GLB 以字节经绑定返回（JSON 桥接为 base64 字符串），前端解码成 Uint8Array 后交给
// GLTFLoader.parse——与 studio 统一契约。
package asset

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Service 共享资产库读取服务
type Service struct {
	dataRoot string
}

// NewService 建立资产服务，读取 {dataRoot}/models/
func NewService(dataRoot string) *Service {
	return &Service{dataRoot: dataRoot}
}

func (s *Service) modelsDir() string {
	return filepath.Join(s.dataRoot, "models")
}

// validID 拒绝携带路径成分的 id，防止目录穿越
func validID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\`) && !strings.Contains(id, "..")
}

// LoadGLB 读取模型 GLB 字节（JSON 桥接按 base64 字符串返回，前端解码成 Uint8Array 后交给 GLTFLoader.parse）
func (s *Service) LoadGLB(id string) ([]byte, error) {
	if !validID(id) {
		return nil, fmt.Errorf("非法模型 id: %q", id)
	}
	b, err := os.ReadFile(filepath.Join(s.modelsDir(), id, "model.glb"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("模型不存在: %s", id)
		}
		return nil, err
	}
	return b, nil
}
