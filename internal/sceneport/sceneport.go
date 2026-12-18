// Package sceneport 场景包导入导出：.iscene（zip 格式）= manifest.json + 场景
// （meta.json + scene.json）+ 依赖模型（models/{id}/ 全套存在文件）。
// 导出于 studio、导入于 viewer/studio——包零 wails 依赖可跨应用复制。
package sceneport

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 扩展名（本质 zip）。
const Ext = ".iscene"

// Manifest 场景包清单。
type Manifest struct {
	Version    int      `json:"version"` // 1
	Kind       string   `json:"kind"`    // insight-scene
	SceneID    string   `json:"sceneId"`
	SceneName  string   `json:"sceneName"`
	Models     []string `json:"models"`
	ExportedAt string   `json:"exportedAt"`
}

// ErrBadPackage 非法场景包（缺 manifest 或 kind/version 不符）。
var ErrBadPackage = errors.New("非法场景包（缺少 manifest 或格式不符）")

// Service 场景包服务。
type Service struct {
	dataRoot string
}

// NewService 建立服务，dataRoot 为共享数据根。
func NewService(dataRoot string) *Service {
	return &Service{dataRoot: dataRoot}
}

// SetDataRoot 热更新数据根。
func (s *Service) SetDataRoot(dataRoot string) {
	s.dataRoot = dataRoot
}

// sceneDocMin 场景文档最小解析（只取 twins 的 asset 引用，避免依赖 scene 包）。
type sceneDocMin struct {
	Twins []struct {
		Type    string `json:"type"`
		AssetID string `json:"assetId"`
	} `json:"twins"`
}

// assetIDs 收集场景引用的模型 id（去重；流动组件无 asset 跳过）。
func assetIDs(scenePath string) ([]string, error) {
	b, err := os.ReadFile(scenePath)
	if err != nil {
		return nil, err
	}
	var doc sceneDocMin
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("解析 scene.json: %w", err)
	}
	seen := map[string]bool{}
	var ids []string
	for _, t := range doc.Twins {
		if t.AssetID == "" || strings.HasPrefix(t.Type, "flow") {
			continue
		}
		if !seen[t.AssetID] {
			seen[t.AssetID] = true
			ids = append(ids, t.AssetID)
		}
	}
	return ids, nil
}

// Export 导出场景包：场景目录（meta.json + scene.json）+ 依赖模型目录全部存在文件。
// 返回打包的模型数。destPath 由调用方（保存对话框）确定。
func (s *Service) Export(sceneID, destPath string) (int, error) {
	sceneDir := filepath.Join(s.dataRoot, "scenes", sceneID)
	sceneJSON := filepath.Join(sceneDir, "scene.json")
	if _, err := os.Stat(sceneJSON); err != nil {
		return 0, fmt.Errorf("场景不存在: %s", sceneID)
	}
	ids, err := assetIDs(sceneJSON)
	if err != nil {
		return 0, err
	}

	// 场景名（meta.json 有则取，无则用 id）
	sceneName := sceneID
	if mb, err := os.ReadFile(filepath.Join(sceneDir, "meta.json")); err == nil {
		var m struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(mb, &m) == nil && m.Name != "" {
			sceneName = m.Name
		}
	}

	if !strings.HasSuffix(destPath, Ext) {
		destPath += Ext
	}
	f, err := os.Create(destPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()

	mf := Manifest{
		Version:    1,
		Kind:       "insight-scene",
		SceneID:    sceneID,
		SceneName:  sceneName,
		Models:     ids,
		ExportedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	if err := writeJSONEntry(zw, "manifest.json", mf); err != nil {
		return 0, err
	}
	// 场景两件
	for _, name := range []string{"meta.json", "scene.json"} {
		if err := copyFileEntry(zw, name, filepath.Join(sceneDir, name)); err != nil {
			return 0, err
		}
	}
	// 依赖模型（目录内全部文件）
	for _, id := range ids {
		mdir := filepath.Join(s.dataRoot, "models", id)
		entries, err := os.ReadDir(mdir)
		if err != nil {
			continue // 模型缺失时跳过（包内标记仍保留引用）
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			rel := filepath.ToSlash(filepath.Join("models", id, e.Name()))
			if err := copyFileEntry(zw, rel, filepath.Join(mdir, e.Name())); err != nil {
				return 0, err
			}
		}
	}
	return len(ids), nil
}

// Import 导入场景包：models/{id} 已存在则跳过（幂等）；场景目录覆盖（更新）。
// 返回场景 id。zipPath 由调用方（打开对话框）确定。
func (s *Service) Import(zipPath string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("打开场景包失败: %w", err)
	}
	defer zr.Close()

	// 读 manifest 校验
	var mf Manifest
	found := false
	for _, f := range zr.File {
		if f.Name == "manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			err = json.NewDecoder(rc).Decode(&mf)
			rc.Close()
			if err != nil {
				return "", fmt.Errorf("解析 manifest: %w", err)
			}
			found = true
			break
		}
	}
	if !found || mf.Kind != "insight-scene" || mf.Version != 1 || mf.SceneID == "" {
		return "", ErrBadPackage
	}

	// 本次导入创建的目录不能导致同一模型后续文件被跳过。
	preexisting := make(map[string]bool)
	for _, f := range zr.File {
		if f.Name == "manifest.json" || !validEntry(f.Name) {
			continue
		}
		// 目标路由：scene.json/meta.json → scenes/{id}/；models/... → models/...
		dest := filepath.Join(s.dataRoot, "scenes", mf.SceneID, filepath.FromSlash(f.Name))
		if rest, ok := strings.CutPrefix(f.Name, "models/"); ok {
			id := rest
			if i := strings.IndexByte(id, '/'); i > 0 {
				id = id[:i]
			}
			if id == "" {
				continue
			}
			exists, checked := preexisting[id]
			if !checked {
				_, err := os.Stat(filepath.Join(s.dataRoot, "models", id))
				if err != nil && !os.IsNotExist(err) {
					return "", err
				}
				exists = err == nil
				preexisting[id] = exists
			}
			if exists {
				continue
			}
			dest = filepath.Join(s.dataRoot, filepath.FromSlash(f.Name))
		}
		if err := extractEntry(f, dest); err != nil {
			return "", fmt.Errorf("解包 %s: %w", f.Name, err)
		}
	}
	return mf.SceneID, nil
}

// validEntry 防 zip slip：拒绝绝对路径、盘符与上跳。
func validEntry(name string) bool {
	if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, `:`) {
		return false
	}
	return !filepath.IsAbs(name) && name[0] != '/' && name[0] != '\\'
}

func extractEntry(f *zip.File, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, rc)
	return err
}

func writeJSONEntry(zw *zip.Writer, name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func copyFileEntry(zw *zip.Writer, name, src string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}
