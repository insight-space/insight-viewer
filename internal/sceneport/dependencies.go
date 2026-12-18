package sceneport

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"insight/viewer/internal/scene"
)

// 只允许普通目录和普通文件。每一段均由已校验的 ID 或固定文件名构成。
func readLocal(root, rel string, limit int64) ([]byte, error) {
	path := root
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		path = filepath.Join(path, part)
		st, err := os.Lstat(path)
		if err != nil {
			return nil, fmt.Errorf("无法读取 %s: %w", rel, errors.Unwrap(err))
		}
		if i < len(parts)-1 && !st.IsDir() || i == len(parts)-1 && !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s 不是普通文件或目录", rel)
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && (len(data) == 0 || int64(len(data)) > limit) {
		err = fmt.Errorf("%s 为空或超过 %d 字节", rel, limit)
	}
	return data, err
}

type displayMeta struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Revision  int    `json:"revision"`
	TwinCount int    `json:"twinCount"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

type displayModel struct {
	scene.SceneAsset
	Source string `json:"source"`
	GLB    string `json:"glb"`
}

// 同一套白名单用于从已保存修订发布和从临时安装目录反向核对清单。
func dependencies(root, id string, outDir os.FileInfo, emit func(string, []byte) error) (Manifest, error) {
	mf := Manifest{Kind: "insight-display", Version: formatVersion, Viewer: viewerVersion, SceneID: id}
	dir := "scenes/" + id + "/"
	raw, err := readLocal(root, dir+"meta.json", maxJSON)
	if err != nil {
		return mf, err
	}
	info, err := sceneMeta(raw, id)
	if err != nil {
		return mf, err
	}
	mf.Revision, mf.SceneName = info.Revision, info.Name
	for _, stamp := range []string{info.CreatedAt, info.UpdatedAt} {
		if stamp != "" {
			if _, err := time.Parse(time.DateTime, stamp); err != nil {
				return mf, errors.New("meta.json 时间格式无效")
			}
		}
	}
	raw, err = readLocal(root, dir+scene.RevisionFile(info.Revision), maxJSON)
	if err != nil {
		return mf, err
	}
	data, doc, err := publishedScene(raw, info.Revision)
	if err != nil {
		return mf, err
	}
	putJSON := func(name string, value any) error {
		b, err := json.Marshal(value)
		if err != nil {
			return err
		}
		return emit(name, b)
	}
	if err = putJSON("meta.json", displayMeta{id, info.Name, info.Revision, len(doc.Twins), info.CreatedAt, info.UpdatedAt}); err != nil {
		return mf, err
	}
	if err = emit("scene.json", data); err != nil {
		return mf, err
	}
	models := map[string]scene.SceneAsset{}
	for _, a := range doc.Assets {
		models[a.ID] = a
	}
	for _, ref := range modelRefs(doc) {
		a := models[ref.ID]
		dir := "models/" + a.ID + "/"
		model, err := modelData(root, a, outDir)
		if err != nil {
			return mf, fmt.Errorf("对象 %s 引用的资产 %s: %w", ref.Twin, a.ID, err)
		}
		if err = emit(dir+"model.glb", model); err != nil {
			return mf, err
		}
		if err = putJSON(dir+"meta.json", displayModel{a, "import", "model.glb"}); err != nil {
			return mf, err
		}
		mf.Models = append(mf.Models, a.ID)
	}
	type binding struct {
		twin string
		cond *scene.BindingCond
	}
	refs := map[string][]binding{}
	for _, t := range doc.Twins {
		if !slices.Contains(mf.Components, t.Component) {
			mf.Components = append(mf.Components, t.Component)
		}
		for _, b := range t.Bindings {
			refs[b.Spec] = append(refs[b.Spec], binding{t.ID, b.When})
		}
	}
	slices.Sort(mf.Components)
	for _, decl := range doc.Specs {
		rel := "dataspecs/" + decl.ID + "/spec.json"
		spec, fields, err := readSpec(root, rel, decl)
		if err != nil {
			return mf, fmt.Errorf("对象 %s 引用的规范 %s: %w", refs[decl.ID][0].twin, decl.ID, err)
		}
		for _, b := range refs[decl.ID] {
			if c := b.cond; c != nil && !fields[c.Field].accepts(c) {
				return mf, fmt.Errorf("对象 %s 绑定规范 %s 字段 %s 的条件与类型不符", b.twin, decl.ID, c.Field)
			}
		}
		if err = putJSON(rel, spec); err != nil {
			return mf, err
		}
		mf.Specs = append(mf.Specs, decl.ID)
	}
	return mf, nil
}

func modelData(root string, a scene.SceneAsset, outDir os.FileInfo) ([]byte, error) {
	if !validID(a.ID) {
		return nil, errors.New("模型 ID 非法")
	}
	dir := "models/" + a.ID + "/"
	if outDir != nil {
		if st, err := os.Stat(filepath.Join(root, dir)); err == nil && os.SameFile(st, outDir) {
			return nil, errors.New("不能将展示包保存到引用的模型目录")
		}
	}
	raw, err := readLocal(root, dir+"meta.json", maxJSON)
	if err != nil {
		return nil, err
	}
	var meta struct {
		ID       string
		Revision int
		Check    *struct{ SHA256 string }
	}
	if json.Unmarshal(raw, &meta) != nil || meta.ID != a.ID || meta.Revision != 0 && meta.Revision != a.Revision {
		return nil, errors.New("模型 meta.json 的 ID 或修订不一致")
	}
	glb, err := readLocal(root, dir+"model.glb", maxGLB)
	if err != nil {
		return nil, err
	}
	if meta.Check != nil && meta.Check.SHA256 != fmt.Sprintf("%x", sha256.Sum256(glb)) {
		return nil, errors.New("model.glb 与入库 SHA-256 不符")
	}
	glb, err = displayGLB(glb)
	if err != nil {
		return nil, fmt.Errorf("model.glb: %w", err)
	}
	return glb, nil
}

type enumValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
}
type field struct {
	Key    string      `json:"key"`
	Label  string      `json:"label"`
	Type   string      `json:"type"`
	Unit   string      `json:"unit,omitempty"`
	Values []enumValue `json:"values,omitempty"`
}
type displaySpec struct {
	Version  string `json:"version"`
	ID       string `json:"id"`
	Revision int    `json:"revision"`
	Name     string `json:"name"`
	Source   struct {
		Type string `json:"type"`
	} `json:"source"`
	Fields []field `json:"fields"`
}

func readSpec(root, rel string, decl scene.SceneSpec) (displaySpec, map[string]field, error) {
	var spec displaySpec
	if !validID(decl.ID) {
		return spec, nil, errors.New("规范 ID 非法")
	}
	b, err := readLocal(root, rel, maxJSON)
	if err != nil {
		return spec, nil, err
	}
	if err = json.Unmarshal(b, &spec); err != nil {
		return spec, nil, err
	}
	if spec.ID != decl.ID || spec.Version != "1.0" || spec.Revision != 0 && spec.Revision != decl.Revision || strings.TrimSpace(spec.Name) == "" {
		return spec, nil, errors.New("spec.json 名称、ID、修订或版本不符，仅支持 1.0")
	}
	switch spec.Source.Type {
	case "ws", "mqtt", "log-replay":
	default:
		return spec, nil, errors.New("规范数据源类型无效")
	}
	spec.Revision = decl.Revision
	fields := map[string]field{}
	for _, f := range spec.Fields {
		if _, seen := fields[f.Key]; seen {
			return spec, nil, fmt.Errorf("字段 %s 重复", f.Key)
		}
		fields[f.Key] = f
	}
	spec.Fields = []field{}
	for _, key := range decl.Fields {
		f, ok := fields[key]
		if !ok {
			return spec, nil, fmt.Errorf("缺少字段 %s", key)
		}
		switch f.Type {
		case "string", "number", "bool":
			f.Values = nil
		case "enum":
			seen := map[string]bool{}
			if len(f.Values) == 0 {
				return spec, nil, fmt.Errorf("字段 %s 未定义枚举值", key)
			}
			for _, v := range f.Values {
				if v.Value == "" || seen[v.Value] {
					return spec, nil, fmt.Errorf("字段 %s 枚举值为空或重复", key)
				}
				seen[v.Value] = true
			}
		default:
			return spec, nil, fmt.Errorf("字段 %s 不支持的类型 %s", key, f.Type)
		}
		spec.Fields = append(spec.Fields, f)
	}
	return spec, fields, nil
}

func (f field) accepts(c *scene.BindingCond) bool {
	if c.Op == "gt" || c.Op == "lt" {
		if f.Type != "number" {
			return false
		}
	}
	switch v := c.Value.(type) {
	case float64:
		return f.Type == "number"
	case bool:
		return f.Type == "bool"
	case string:
		return f.Type == "string" || f.Type == "enum" && slices.ContainsFunc(f.Values, func(item enumValue) bool { return item.Value == v })
	}
	return false
}
