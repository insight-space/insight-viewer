// Package sceneport 读写 .iscene 场景包（ZIP）。Studio 和 Viewer 共用相同的 v1 格式。
package sceneport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const Ext = ".iscene"

// Manifest 旧版 v1 只列出模型 ID。新导出另存除 manifest.json 自身以外的逐文件摘要。
type Manifest struct {
	Version    int        `json:"version"`
	Kind       string     `json:"kind"`
	SceneID    string     `json:"sceneId"`
	SceneName  string     `json:"sceneName"`
	Models     []string   `json:"models"`
	ExportedAt string     `json:"exportedAt"`
	Files      []FileInfo `json:"files,omitempty"`
}

type FileInfo struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func copyAndHash(path string, dst io.Writer, src io.Reader) (FileInfo, error) {
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), src)
	return FileInfo{Path: path, Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, err
}

var ErrBadPackage = errors.New("非法场景包（缺少 manifest 或格式不符）")

type Service struct {
	dataRoot string
}

func NewService(dataRoot string) *Service {
	return &Service{dataRoot: dataRoot}
}

func (s *Service) SetDataRoot(dataRoot string) {
	s.dataRoot = dataRoot
}

// 场景、模型 ID 与文件名各占一个路径段，避免 Windows 路径别名。
func validPart(s string) bool {
	return utf8.ValidString(s) && filepath.IsLocal(s) && !strings.ContainsAny(s, "/\\:\x00") &&
		!strings.HasSuffix(s, ".") && !strings.HasSuffix(s, " ")
}

// 与 scene.Get 和 asset.LoadGLB 的 ID 校验保持一致。
func validID(id string) bool {
	return validPart(id) && !strings.Contains(id, "..")
}

func sceneName(data []byte, sceneID string) (string, error) {
	var meta *struct{ ID, Name string }
	if err := json.Unmarshal(data, &meta); err != nil {
		return "", fmt.Errorf("解析 meta.json: %w", err)
	}
	if meta == nil || meta.ID != "" && meta.ID != sceneID {
		return "", fmt.Errorf("meta.json 与场景 ID %q 不符", sceneID)
	}
	if meta.Name == "" {
		return sceneID, nil
	}
	return meta.Name, nil
}

type assetRef struct {
	ID   string
	Twin string
}

// 按首次引用去重，保留对象信息供导出和导入报错。流动组件由前端构造。
func sceneAssets(data []byte) ([]assetRef, error) {
	var doc *struct {
		Twins []struct{ ID, Name, Type, Asset, AssetID string }
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("解析 scene.json: %w", err)
	}
	if doc == nil {
		return nil, errors.New("scene.json 不能为空")
	}
	seen := map[string]string{}
	var refs []assetRef
	for _, t := range doc.Twins {
		if t.AssetID == "" && t.Asset == "" {
			switch t.Type {
			case "flowline", "flowpipe", "flowsurface":
				continue
			}
		}
		twin := strings.TrimSpace(t.ID + " " + t.Name)
		id := t.AssetID
		if id == "" {
			id = t.Asset
		}
		// 旧 Studio 的 asset 也可能是 "<assetId>/model.glb"，只使用已校验的 ID 定位目录。
		if t.Asset != "" && t.Asset != id && t.Asset != id+"/model.glb" {
			return nil, fmt.Errorf("对象 %s 的资产引用不一致: %q 和 %q", twin, id, t.Asset)
		}
		if !validID(id) {
			return nil, fmt.Errorf("对象 %s 的资产 ID 缺失或非法: %q", twin, id)
		}
		key := strings.ToLower(id)
		if first, ok := seen[key]; ok {
			if first != id {
				return nil, fmt.Errorf("对象 %s 的资产 ID %q 与 %q 冲突", twin, id, first)
			}
			continue
		}
		seen[key] = id
		refs = append(refs, assetRef{ID: id, Twin: twin})
	}
	return refs, nil
}
