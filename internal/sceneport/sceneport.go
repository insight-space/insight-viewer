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

	"insight/viewer/internal/scene"
)

const Ext = ".iscene"

// Manifest 列出模型 ID 和除 manifest.json 自身以外的逐文件摘要。
type Manifest struct {
	Version    int        `json:"version"`
	Kind       string     `json:"kind"`
	SceneID    string     `json:"sceneId"`
	SceneName  string     `json:"sceneName"`
	Models     []string   `json:"models"`
	ExportedAt string     `json:"exportedAt"`
	Files      []FileInfo `json:"files"`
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

// 场景、模型 ID 与文件名各占一个路径段，避免 Windows 路径别名。
func validPart(s string) bool {
	return utf8.ValidString(s) && filepath.IsLocal(s) && !strings.ContainsAny(s, "/\\:\x00") &&
		!strings.HasSuffix(s, ".") && !strings.HasSuffix(s, " ")
}

// 与 scene.Get 和 asset.LoadGLB 的 ID 校验保持一致。
func validID(id string) bool {
	return validPart(id) && !strings.Contains(id, "..")
}

func sceneMeta(data []byte, sceneID string) (scene.SceneMeta, error) {
	var meta scene.SceneMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return meta, fmt.Errorf("解析 meta.json: %w", err)
	}
	if meta.ID != sceneID || meta.Revision < 1 {
		return meta, fmt.Errorf("meta.json 的场景 ID 或修订无效: %q", sceneID)
	}
	return meta, nil
}

type assetRef struct {
	ID   string
	Twin string
}

// 按首次引用去重，保留对象信息供导出和导入报错。流动组件由前端构造。
func sceneAssets(data []byte, revision int) ([]assetRef, error) {
	doc, err := scene.Parse(data)
	if err != nil {
		return nil, err
	}
	if doc.Revision != revision {
		return nil, fmt.Errorf("场景修订不一致: meta.json %d, scene.json %d", revision, doc.Revision)
	}
	return modelRefs(doc), nil
}

func modelRefs(doc scene.SceneDoc) []assetRef {
	seen := map[string]bool{}
	var refs []assetRef
	for _, t := range doc.Twins {
		id := t.AssetID
		if id == "" || seen[id] {
			continue
		}
		twin := strings.TrimSpace(t.ID + " " + t.Name)
		seen[id] = true
		refs = append(refs, assetRef{ID: id, Twin: twin})
	}
	return refs
}

// 删除仅供编辑的内容，再由打包器计算实际交付文档的摘要。
func publishedScene(data []byte, revision int) ([]byte, []assetRef, error) {
	doc, err := scene.Parse(data)
	if err != nil {
		return nil, nil, err
	}
	if doc.Revision != revision {
		return nil, nil, fmt.Errorf("场景修订不一致: meta.json %d, scene.json %d", revision, doc.Revision)
	}
	changed := doc.Layout != nil
	if l := doc.Layout; l != nil {
		l.Step, l.Snap = 0, false
		if l.Plan != nil {
			if !l.Plan.Publish {
				l.Plan = nil
			} else {
				l.Plan.Locked = false
				l.Plan.Hidden = false
			}
		}
		for i := range l.Zones {
			l.Zones[i].Locked = false
		}
		if l.Plan == nil && l.Floor == nil && len(l.Zones) == 0 {
			doc.Layout = nil
		}
	}
	for i := range doc.Twins {
		if doc.Twins[i].Locked {
			doc.Twins[i].Locked = false
			changed = true
		}
	}
	if changed {
		data, err = json.MarshalIndent(doc, "", "  ")
	}
	return data, modelRefs(doc), err
}
