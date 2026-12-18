// Package sceneport 读写 .iscene 场景包（ZIP）。Studio 和 Viewer 共用相同的独立展示包格式。
package sceneport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"insight/viewer/internal/scene"
)

const (
	Ext           = ".iscene"
	formatVersion = 2
	viewerVersion = "1.1"
	maxFiles      = 4096
	maxManifest   = 2 << 20
	maxJSON       = 32 << 20
	maxGLB        = 256 << 20
	maxTotal      = 2 << 30
)

// Manifest 列出模型 ID 和除 manifest.json 自身以外的逐文件摘要。
type Manifest struct {
	Version    int        `json:"version"`
	Kind       string     `json:"kind"`
	SceneID    string     `json:"sceneId"`
	SceneName  string     `json:"sceneName"`
	Models     []string   `json:"models"`
	Viewer     string     `json:"viewer"`
	Revision   int        `json:"revision"`
	Specs      []string   `json:"specs"`
	Components []string   `json:"components"`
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

var ErrBadPackage = errors.New("无效展示包，请用新版 Studio 重新发布")

type Service struct {
	dataRoot string
}

func NewService(dataRoot string) *Service {
	return &Service{dataRoot: dataRoot}
}

// 目录 ID 在各平台均须是单个可移植的路径段。
func validID(id string) bool {
	if !utf8.ValidString(id) || !filepath.IsLocal(id) || len(id) > 160 || strings.TrimSpace(id) != id ||
		strings.Contains(id, "..") || strings.HasSuffix(id, ".") || strings.ContainsAny(id, "/\\:<>\"|?*") ||
		strings.ContainsFunc(id, func(r rune) bool { return r < 32 }) {
		return false
	}
	base, _, _ := strings.Cut(id, ".")
	switch strings.ToUpper(strings.TrimSpace(base)) {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return false
	}
	return true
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
func publishedScene(data []byte, revision int) ([]byte, scene.SceneDoc, error) {
	doc, err := scene.Parse(data)
	if err != nil {
		return nil, doc, err
	}
	if doc.Revision != revision {
		return nil, doc, fmt.Errorf("场景修订不一致: meta.json %d, scene.json %d", revision, doc.Revision)
	}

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
	assets, specs := map[string]bool{}, map[string]bool{}
	for i := range doc.Twins {
		t := &doc.Twins[i]
		t.Locked = false

		assets[t.AssetID] = true
		for _, b := range t.Bindings {
			specs[b.Spec] = true
		}
	}
	doc.Assets = slices.DeleteFunc(doc.Assets, func(a scene.SceneAsset) bool { return !assets[a.ID] })
	doc.Specs = slices.DeleteFunc(doc.Specs, func(s scene.SceneSpec) bool { return !specs[s.ID] })
	data, err = json.Marshal(doc)
	return data, doc, err
}
