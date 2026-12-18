package sceneport

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	scenedoc "insight/viewer/internal/scene"
)

// Export 在目标目录写临时包，ZIP 和输出文件都成功关闭后才替换旧包。
func (s *Service) Export(sceneID, destPath string) (int, error) {
	if !validID(sceneID) {
		return 0, fmt.Errorf("非法场景 ID %q", sceneID)
	}
	if !strings.HasSuffix(destPath, Ext) {
		destPath += Ext
	}
	dir := filepath.Dir(destPath)
	outDir, err := os.Stat(dir)
	if err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, ".iscene-*.tmp")
	if err != nil {
		return 0, err
	}
	n, err := s.writePackage(sceneID, outDir, tmp)
	if err == nil {
		err = os.Rename(tmp.Name(), destPath)
	}
	if err != nil {
		return 0, errors.Join(err, os.Remove(tmp.Name()))
	}
	return n, nil
}

type packageWriter struct {
	zw *zip.Writer
	mf Manifest
}

func (s *Service) writePackage(sceneID string, outDir os.FileInfo, out io.WriteCloser) (n int, err error) {
	zw := zip.NewWriter(out)
	defer func() {
		// ZIP 的中央目录在 Close 时写入，此时仍可能触发磁盘写入错误。
		err = errors.Join(err, zw.Close(), out.Close())
		if err != nil {
			n = 0
		}
	}()

	root := s.dataRoot
	dir := filepath.Join(root, "scenes", sceneID)
	meta, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return 0, err
	}
	info, err := sceneMeta(meta, sceneID)
	if err != nil {
		return 0, err
	}
	scene, err := os.ReadFile(filepath.Join(dir, scenedoc.RevisionFile(info.Revision)))
	if err != nil {
		return 0, err
	}
	scene, refs, err := publishedScene(scene, info.Revision)
	if err != nil {
		return 0, err
	}

	w := packageWriter{zw: zw, mf: Manifest{
		Version: 1, Kind: "insight-scene", SceneID: sceneID, SceneName: info.Name,
		ExportedAt: time.Now().Format("2006-01-02 15:04:05"),
	}}
	if _, err := w.add("meta.json", bytes.NewReader(meta)); err != nil {
		return 0, err
	}
	if _, err := w.add("scene.json", bytes.NewReader(scene)); err != nil {
		return 0, err
	}
	for _, ref := range refs {
		if err := w.addModel(filepath.Join(root, "models", ref.ID), ref.ID, outDir); err != nil {
			return 0, fmt.Errorf("对象 %s 引用的资产 %s: %w", ref.Twin, ref.ID, err)
		}
		w.mf.Models = append(w.mf.Models, ref.ID)
	}
	entry, err := zw.Create("manifest.json")
	if err != nil {
		return 0, err
	}
	return len(refs), json.NewEncoder(entry).Encode(w.mf)
}

// add 边写入边统计原始字节，避免再次打开大模型计算摘要。
func (w *packageWriter) add(name string, src io.Reader) (int64, error) {
	entry, err := w.zw.Create(name)
	if err != nil {
		return 0, err
	}
	info, err := copyAndHash(name, entry, src)
	if err != nil {
		return 0, fmt.Errorf("写入 %s: %w", name, err)
	}
	w.mf.Files = append(w.mf.Files, info)
	return info.Size, nil
}

func (w *packageWriter) addModel(dir, id string, outDir os.FileInfo) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("模型目录无效")
	}
	if os.SameFile(info, outDir) {
		return errors.New("不能将场景包保存到引用的模型目录")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	hasGLB := false
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		name := e.Name()
		key := strings.ToLower(name)
		if !validPart(name) || seen[key] {
			return fmt.Errorf("文件名非法或冲突: %q", name)
		}
		seen[key] = true
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		n, err := w.add("models/"+id+"/"+name, f)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		if name == "model.glb" {
			if n == 0 {
				return errors.New("model.glb 为空")
			}
			hasGLB = true
		}
	}
	if !hasGLB {
		return errors.New("缺少 model.glb")
	}
	return nil
}
