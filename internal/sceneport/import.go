package sceneport

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"insight/viewer/internal/scene"
)

func (s *Service) Import(path string) (string, error) {
	var id string
	err := verifyPackage(path, s.dataRoot, func(stage string, mf Manifest, dirs []packageDir) error {
		if err := install(s.dataRoot, stage, dirs); err != nil {
			return err
		}
		id = mf.SceneID
		return nil
	})
	return id, err
}

type packageDir struct {
	rel   string
	files []FileInfo
}

// 发布回读与现场安装共用同一验证过程。所有读取和关闭成功后才允许切换修订。
func verifyPackage(path, root string, activate func(string, Manifest, []packageDir) error) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("打开展示包失败: %w", err)
	}
	defer func() {
		if file != nil {
			file.Close()
		}
	}()
	st, err := file.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() > maxTotal+(16<<20) {
		return errors.New("展示包类型错误或文件过大")
	}
	zr, err := zip.NewReader(file, st.Size())
	if err != nil {
		return fmt.Errorf("打开展示包失败: %w", err)
	}
	mf, entries, size, err := preflight(zr)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0755); err != nil {
		return err
	}
	if err = checkSpace(root, size, freeBytes); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(root, ".iscene-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	dirs, err := stagePackage(stage, mf, entries)
	if err == nil && activate != nil {
		err = writeReceipt(file, stage, mf)
	}
	err = errors.Join(err, file.Close())
	file = nil
	if err != nil {
		return err
	}
	if activate == nil {
		return nil
	}
	return activate(stage, mf, dirs)
}

func receiptName(rev int) string { return fmt.Sprintf("delivery.%d.json", rev) }

// 摘要针对本次打开的原始 ZIP，清单只记录交付路径。重复安装保留首次记录。
func writeReceipt(file *os.File, stage string, mf Manifest) error {
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	receipt := struct {
		PackageSHA256 string   `json:"packageSHA256"`
		Manifest      Manifest `json:"manifest"`
	}{hex.EncodeToString(hash.Sum(nil)), mf}
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stage, "scenes", mf.SceneID, receiptName(mf.Revision)), data, 0644)
}

func checkSpace(root string, size int64, available func(string) (uint64, error)) error {
	n, err := available(root)
	if err != nil {
		return fmt.Errorf("检查可用空间失败: %w", err)
	}
	if n < uint64(size) {
		return fmt.Errorf("展示包解压空间不足，需要至少 %d 字节，可用 %d 字节", size, n)
	}
	return nil
}

func fileLimit(path string) int64 {
	if path == "manifest.json" {
		return maxManifest
	}
	if strings.HasSuffix(path, "/model.glb") {
		return maxGLB
	}
	return maxJSON
}

func preflight(zr *zip.Reader) (mf Manifest, entries map[string]*zip.File, size int64, err error) {
	if len(zr.File) > maxFiles {
		return mf, nil, 0, fmt.Errorf("文件数量超过 %d", maxFiles)
	}
	entries = map[string]*zip.File{}
	seen := map[string]bool{}
	for _, f := range zr.File {
		key := strings.ToLower(f.Name)
		if seen[key] || !f.Mode().IsRegular() || f.Flags&1 != 0 || f.Method != zip.Store && f.Method != zip.Deflate {
			return mf, nil, 0, fmt.Errorf("展示包条目重复或类型不支持: %s", f.Name)
		}
		seen[key] = true
		if f.UncompressedSize64 == 0 || f.UncompressedSize64 > uint64(fileLimit(f.Name)) {
			return mf, nil, 0, fmt.Errorf("文件为空或大小超限: %s", f.Name)
		}
		size += int64(f.UncompressedSize64)
		if size > maxTotal {
			return mf, nil, 0, errors.New("展示包解压总大小超限")
		}
		entries[f.Name] = f
	}
	file := entries["manifest.json"]
	if file == nil {
		return mf, nil, 0, ErrBadPackage
	}
	r, err := file.Open()
	if err != nil {
		return mf, nil, 0, err
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxManifest+1))
	if err = errors.Join(err, r.Close()); err != nil {
		return mf, nil, 0, err
	}
	if err = json.Unmarshal(raw, &mf); err != nil {
		return mf, nil, 0, fmt.Errorf("解析 manifest.json: %w", err)
	}
	if mf.Kind != "insight-display" || mf.Version != formatVersion || mf.Viewer != viewerVersion {
		return mf, nil, 0, fmt.Errorf("展示包版本 %d、Viewer 场景版本 %q 不受支持，当前支持 %d / %s，请更新 Viewer 或重新发布", mf.Version, mf.Viewer, formatVersion, viewerVersion)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&mf); err != nil {
		return mf, nil, 0, fmt.Errorf("manifest.json: %w", err)
	}
	if !validID(mf.SceneID) || mf.Revision < 1 || strings.TrimSpace(mf.SceneName) == "" {
		return mf, nil, 0, errors.New("清单项目 ID、名称或修订无效")
	}
	for _, c := range mf.Components {
		switch c {
		case "model", "flowline", "flowpipe", "flowsurface":
		default:
			return mf, nil, 0, fmt.Errorf("不支持组件 %q，请更新 Viewer", c)
		}
	}
	required := map[string]bool{"scene.json": true, "meta.json": true}
	for _, id := range mf.Models {
		prefix := "models/" + id + "/"
		if !validID(id) || required[prefix+"model.glb"] {
			return mf, nil, 0, fmt.Errorf("清单模型 ID 非法或重复: %q", id)
		}
		required[prefix+"model.glb"], required[prefix+"meta.json"] = true, true
	}
	for _, id := range mf.Specs {
		name := "dataspecs/" + id + "/spec.json"
		if !validID(id) || required[name] {
			return mf, nil, 0, fmt.Errorf("清单规范 ID 非法或重复: %q", id)
		}
		required[name] = true
	}
	for name := range entries {
		if name != "manifest.json" && !required[name] {
			return mf, nil, 0, fmt.Errorf("清单外或非法路径: %s", name)
		}
	}
	for _, item := range mf.Files {
		if !required[item.Path] {
			return mf, nil, 0, fmt.Errorf("清单路径重复或非法: %s", item.Path)
		}
		entry := entries[item.Path]
		if entry == nil {
			return mf, nil, 0, fmt.Errorf("缺少清单文件: %s", item.Path)
		}
		hash, err := hex.DecodeString(item.SHA256)
		if err != nil || len(hash) != sha256.Size || item.Size != int64(entry.UncompressedSize64) {
			return mf, nil, 0, fmt.Errorf("清单大小或 SHA-256 无效: %s", item.Path)
		}
		delete(required, item.Path)
	}
	for path := range required {
		return mf, nil, 0, fmt.Errorf("清单缺少必需文件: %s", path)
	}
	return mf, entries, size, nil
}

// 写入目标路径仅由固定的目录、文件名和通过校验的 ID 构造。
func stagePackage(stage string, mf Manifest, entries map[string]*zip.File) ([]packageDir, error) {
	var dirs []packageDir
	files := map[string]FileInfo{}
	for _, info := range mf.Files {
		files[info.Path] = info
	}
	extractDir := func(rel string, names ...string) error {
		dir := packageDir{rel: filepath.FromSlash(rel)}
		path := filepath.Join(stage, dir.rel)
		if err := os.MkdirAll(path, 0755); err != nil {
			return err
		}
		for _, name := range names {
			base := filepath.Base(name)
			if name == "scene.json" {
				base = scene.RevisionFile(mf.Revision)
			}
			info := files[name]
			if err := extract(entries[name], filepath.Join(path, base), info); err != nil {
				return fmt.Errorf("解包 %s: %w", name, err)
			}
			info.Path = base
			dir.files = append(dir.files, info)
		}
		dirs = append(dirs, dir)
		return nil
	}
	for _, id := range mf.Models {
		dir := "models/" + id
		if err := extractDir(dir, dir+"/model.glb", dir+"/meta.json"); err != nil {
			return nil, err
		}
	}
	for _, id := range mf.Specs {
		dir := "dataspecs/" + id
		if err := extractDir(dir, dir+"/spec.json"); err != nil {
			return nil, err
		}
	}
	if err := extractDir("scenes/"+mf.SceneID, "scene.json", "meta.json"); err != nil {
		return nil, err
	}
	meta, err := readLocal(stage, "scenes/"+mf.SceneID+"/meta.json", maxJSON)
	if err != nil {
		return nil, err
	}
	info, err := sceneMeta(meta, mf.SceneID)
	if err != nil {
		return nil, err
	}
	if info.Revision != mf.Revision || info.Name != mf.SceneName {
		return nil, errors.New("meta.json 名称或修订与清单不一致")
	}
	// 再从临时修订推导依赖，拒绝即使摘要正确也不属于展示数据的内容。
	got, err := dependencies(stage, mf.SceneID, nil, func(name string, data []byte) error {
		if files[name].SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
			return fmt.Errorf("%s 与展示字段白名单或场景声明不符", name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !slices.Equal(got.Models, mf.Models) || !slices.Equal(got.Specs, mf.Specs) || !slices.Equal(got.Components, mf.Components) {
		return nil, errors.New("清单中的资产、规范或组件与实际引用不符")
	}
	return dirs, nil
}

func extract(entry *zip.File, dest string, want FileInfo) error {
	r, err := entry.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	got, err := copyAndHash(entry.Name, out, io.LimitReader(r, want.Size+1))
	if err == nil && got != want {
		err = errors.New("长度或 SHA-256 与清单不符")
	}
	if err == nil {
		err = out.Sync()
	}
	return errors.Join(err, out.Close())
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
