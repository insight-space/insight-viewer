package sceneport

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	scenedoc "insight/viewer/internal/scene"
)

// Import 先在独立临时目录内解包并对账。相同内容可重复导入，已有目录不修补、不覆盖。
func (s *Service) Import(zipPath string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("打开场景包失败: %w", err)
	}
	defer zr.Close()
	mf, err := readManifest(&zr.Reader)
	if err != nil {
		return "", err
	}

	root := s.dataRoot
	if err = os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(root, ".iscene-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)

	dirs, err := stagePackage(stage, mf, zr.File)
	if err != nil {
		return "", err
	}
	if err = install(root, stage, dirs); err != nil {
		return "", err
	}
	return mf.SceneID, nil
}

func readManifest(zr *zip.Reader) (Manifest, error) {
	var mf Manifest
	b, err := fs.ReadFile(zr, "manifest.json")
	if errors.Is(err, fs.ErrNotExist) {
		return mf, ErrBadPackage
	}
	if err != nil {
		return mf, fmt.Errorf("读取 manifest.json: %w", err)
	}
	if err = json.Unmarshal(b, &mf); err != nil {
		return mf, fmt.Errorf("解析 manifest.json: %w", err)
	}
	if mf.Kind != "insight-scene" || mf.Version != 1 || !validID(mf.SceneID) {
		return mf, ErrBadPackage
	}
	if len(mf.Files) == 0 {
		return mf, errors.New("文件清单不能为空")
	}
	seen := map[string]bool{}
	for _, id := range mf.Models {
		key := strings.ToLower(id)
		if !validID(id) || seen[key] {
			return mf, fmt.Errorf("清单中模型 ID 非法或重复: %q", id)
		}
		seen[key] = true
	}
	return mf, nil
}

type packageDir struct {
	rel   string
	files []FileInfo
}

// 按清单分组，场景最后安装。既不依赖 ZIP 顺序，也不把任意包内路径当作落盘路径。
func stagePackage(stage string, mf Manifest, entries []*zip.File) ([]packageDir, error) {
	dirs := make([]packageDir, len(mf.Models)+1)
	models := make(map[string]*packageDir, len(mf.Models))
	for i, id := range mf.Models {
		dirs[i].rel = filepath.Join("models", id)
		models[id] = &dirs[i]
	}
	scene := &dirs[len(mf.Models)]
	scene.rel = filepath.Join("scenes", mf.SceneID)
	declared := map[string]FileInfo{}
	for _, f := range mf.Files {
		if _, ok := declared[f.Path]; ok {
			return nil, fmt.Errorf("文件清单重复: %s", f.Path)
		}
		declared[f.Path] = f
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name
		if entry.FileInfo().IsDir() {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] || !entry.Mode().IsRegular() {
			return nil, fmt.Errorf("场景包条目重复或类型不支持: %s", name)
		}
		seen[key] = true
		if name == "manifest.json" {
			continue
		}
		dir := scene
		base := name
		if name != "meta.json" && name != "scene.json" {
			parts := strings.Split(name, "/")
			if len(parts) != 3 || parts[0] != "models" || models[parts[1]] == nil || !validPart(parts[2]) {
				return nil, fmt.Errorf("场景包路径非法或模型未声明: %s", name)
			}
			dir, base = models[parts[1]], parts[2]
		}
		if _, ok := declared[name]; !ok {
			return nil, fmt.Errorf("文件清单未声明: %s", name)
		}
		dest := filepath.Join(stage, dir.rel, base)
		info, err := extract(entry, dest)
		if err != nil {
			return nil, fmt.Errorf("解包 %s: %w", name, err)
		}
		if declared[name] != info {
			return nil, fmt.Errorf("文件大小或 SHA-256 与清单不符: %s", name)
		}
		delete(declared, name)
		dir.files = append(dir.files, info)
	}
	for name := range declared {
		return nil, fmt.Errorf("缺少清单文件: %s", name)
	}
	if err := checkScene(filepath.Join(stage, scene.rel), mf.SceneID, models, scene); err != nil {
		return nil, err
	}
	return dirs, nil
}

func checkScene(path, id string, models map[string]*packageDir, target *packageDir) error {
	meta, err := os.ReadFile(filepath.Join(path, "meta.json"))
	if err != nil {
		return fmt.Errorf("缺少场景 meta.json: %w", err)
	}
	info, err := sceneMeta(meta, id)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(path, "scene.json"))
	if err != nil {
		return fmt.Errorf("缺少场景 scene.json: %w", err)
	}
	refs, err := sceneAssets(data, info.Revision)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		dir := models[ref.ID]
		if dir == nil {
			return fmt.Errorf("对象 %s 引用了清单外的资产 %s", ref.Twin, ref.ID)
		}
		found := false
		for _, f := range dir.files {
			if filepath.Base(f.Path) == "model.glb" && f.Size > 0 {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("对象 %s 的资产 %s 缺少有效的 model.glb", ref.Twin, ref.ID)
		}
		delete(models, ref.ID)
	}
	for id := range models {
		return fmt.Errorf("清单模型 %s 未被场景引用", id)
	}
	// 包内固定为 scene.json，校验完成后在暂存区转换为生效修订的文件名。
	filename := scenedoc.RevisionFile(info.Revision)
	if err := os.Rename(filepath.Join(path, "scene.json"), filepath.Join(path, filename)); err != nil {
		return err
	}
	for i, f := range target.files {
		if f.Path == "scene.json" {
			target.files[i].Path = filename
		}
	}
	return nil
}

func extract(entry *zip.File, dest string) (FileInfo, error) {
	r, err := entry.Open()
	if err != nil {
		return FileInfo{}, err
	}
	defer r.Close()
	if err = os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return FileInfo{}, err
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return FileInfo{}, err
	}
	info, err := copyAndHash(entry.Name, out, r)
	return info, errors.Join(err, out.Close())
}

// 遇到残缺、内容不同或链接指向的本地文件，保留现状并定位到具体路径。
func checkInstalled(root, dir string, want FileInfo) error {
	rel := filepath.Join(dir, filepath.Base(want.Path))
	path := filepath.Join(root, rel)
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("目标目录不完整，缺少 %s", rel)
	}
	if err != nil {
		return fmt.Errorf("无法检查目标文件 %s: %w", rel, err)
	}
	if !st.Mode().IsRegular() || st.Size() != want.Size {
		return fmt.Errorf("目标文件冲突: %s", rel)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	got, err := copyAndHash(want.Path, io.Discard, f)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("目标文件内容冲突: %s", rel)
	}
	return nil
}

func directoryExists(path string) (bool, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !st.IsDir() {
		return false, fmt.Errorf("目标路径不是普通目录: %s", path)
	}
	return true, nil
}

func install(root, stage string, dirs []packageDir) error {
	// 所有目标都通过后再发布首个目录。
	var pending []string
	for _, dir := range dirs {
		dest := filepath.Join(root, dir.rel)
		if _, err := directoryExists(filepath.Dir(dest)); err != nil {
			return err
		}
		exists, err := directoryExists(dest)
		if err != nil {
			return err
		}
		if !exists {
			pending = append(pending, dir.rel)
			continue
		}
		for _, f := range dir.files {
			if err := checkInstalled(root, dir.rel, f); err != nil {
				return err
			}
		}
	}
	// 仅移动新目录。若后续移动失败，只回退本次安装的目录。
	for i, rel := range pending {
		dest := filepath.Join(root, rel)
		err := os.MkdirAll(filepath.Dir(dest), 0755)
		if err == nil {
			err = os.Rename(filepath.Join(stage, rel), dest)
		}
		if err != nil {
			for j := i - 1; j >= 0; j-- {
				prev := pending[j]
				err = errors.Join(err, os.Rename(filepath.Join(root, prev), filepath.Join(stage, prev)))
			}
			return fmt.Errorf("安装 %s 失败: %w", rel, err)
		}
	}
	return nil
}
