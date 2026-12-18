package scene

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// JSON 默认会将短数组补零、长数组截断，不能用来读取坐标。
func (v *Vec3) UnmarshalJSON(b []byte) error {
	var xyz []*float64
	if err := json.Unmarshal(b, &xyz); err != nil || len(xyz) != 3 || xyz[0] == nil || xyz[1] == nil || xyz[2] == nil {
		return fmt.Errorf("Vec3 必须包含 3 个数字")
	}
	*v = Vec3{*xyz[0], *xyz[1], *xyz[2]}
	return nil
}

// Parse 用于打开工程、导入和导出。早期场景包省略 version，按 1.0 读取。
func Parse(data []byte) (SceneDoc, error) {
	var doc SceneDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return SceneDoc{}, fmt.Errorf("解析 scene.json: %w", err)
	}
	if doc.Version == "" {
		// 只有省略字段的旧文档可兼容。显式 null 和空串均非法。
		var header struct{ Version json.RawMessage }
		if err := json.Unmarshal(data, &header); err != nil || header.Version != nil {
			return SceneDoc{}, fmt.Errorf("scene.json: 非法 version %s", header.Version)
		}
		doc.Version = "1.0"
	}
	if err := doc.Validate(); err != nil {
		return SceneDoc{}, fmt.Errorf("scene.json: %w", err)
	}
	return doc, nil
}

// ModelID 优先使用 assetId。旧场景也可能只用 asset 存储模型 ID。
func (t SceneTwin) ModelID() string {
	if t.AssetID != "" {
		return t.AssetID
	}
	return t.Asset
}

func validKey(id string) bool {
	return id != "" && strings.TrimSpace(id) == id
}

func validResourceID(id string) bool {
	return validKey(id) && validID(id) && filepath.IsLocal(id) && !strings.ContainsAny(id, ":\x00") && !strings.HasSuffix(id, ".")
}

// Validate 只核对文档内的声明与引用。文件存在性和内容摘要由场景包检查。
func (d SceneDoc) Validate() error {
	switch d.Version {
	case "1.0":
		if d.Revision != 0 || d.Unit != "" || d.Camera != nil || d.Assets != nil || d.Specs != nil {
			return fmt.Errorf("version 1.0 不支持工程声明，请使用 1.1")
		}
	case "1.1":
		if d.Revision <= 0 {
			return fmt.Errorf("revision 必须为正整数，得到 %d", d.Revision)
		}
		if d.Unit != "m" {
			return fmt.Errorf("unit 仅支持 m，得到 %q", d.Unit)
		}
		if c := d.Camera; c != nil {
			if c.FOV <= 0 || c.FOV >= 180 {
				return fmt.Errorf("camera.fov 必须在 0 和 180 度之间")
			}
			if c.Position == nil || c.Target == nil {
				return fmt.Errorf("camera 必须提供 position 和 target")
			}
			if *c.Position == *c.Target {
				return fmt.Errorf("camera.position 与 target 不能重合")
			}
		}
	default:
		return fmt.Errorf("不支持的场景 version %q，仅支持 1.0、1.1", d.Version)
	}
	if d.Twins == nil {
		return fmt.Errorf("twins 必须是数组")
	}
	objects := make(map[string]*SceneTwin, len(d.Twins))
	for i := range d.Twins {
		t := &d.Twins[i]
		if !validKey(t.ID) {
			return fmt.Errorf("twins[%d].id 无效: %q", i, t.ID)
		}
		if _, ok := objects[t.ID]; ok {
			return fmt.Errorf("twins[%d].id 重复: %q", i, t.ID)
		}
		objects[t.ID] = t
		if d.Version == "1.0" {
			if err := validateLegacy(*t); err != nil {
				return fmt.Errorf("twins[%d] (%s): %w", i, t.ID, err)
			}
		}
	}
	if d.Version == "1.0" {
		return nil
	}
	// 完成全部索引后才解引用，允许管线排在设备前面。
	anchors, err := indexAssets(d.Assets)
	if err != nil {
		return err
	}
	fields, err := indexSpecs(d.Specs)
	if err != nil {
		return err
	}
	for i, t := range d.Twins {
		if err := validateComponent(t, anchors); err != nil {
			return fmt.Errorf("twins[%d] (%s): %w", i, t.ID, err)
		}
	}
	for i, t := range d.Twins {
		for _, endpoint := range []struct {
			name string
			ref  *AnchorRef
		}{{"start", t.Start}, {"end", t.End}} {
			ref := endpoint.ref
			if ref == nil {
				continue
			}
			target, ok := objects[ref.TwinID]
			if !ok || target.Component != "model" {
				return fmt.Errorf("twins[%d] (%s).%s.twinId 未指向模型对象: %q", i, t.ID, endpoint.name, ref.TwinID)
			}
			if !anchors[target.AssetID][ref.AnchorID] {
				return fmt.Errorf("twins[%d] (%s).%s.anchorId: 对象 %q 的资产 %q 缺少锚点 %q", i, t.ID, endpoint.name, target.ID, target.AssetID, ref.AnchorID)
			}
		}
		for j, b := range t.Bindings {
			if err := validateBinding(b, fields); err != nil {
				return fmt.Errorf("twins[%d] (%s).bindings[%d]: %w", i, t.ID, j, err)
			}
		}
	}
	return nil
}

func validateLegacy(t SceneTwin) error {
	if t.Component != "" || t.Start != nil || t.End != nil {
		return fmt.Errorf("version 1.0 不支持 component 或锚点引用，请使用 1.1")
	}
	id := t.ModelID()
	if id == "" && (t.Type == "flowpipe" || t.Type == "flowline" || t.Type == "flowsurface") {
		return nil
	}
	if !validResourceID(id) {
		return fmt.Errorf("资产 ID 缺失或非法: %q", id)
	}
	if t.Asset != "" && t.Asset != id && t.Asset != id+"/model.glb" {
		return fmt.Errorf("assetId %q 与 asset %q 不一致", id, t.Asset)
	}
	return nil
}

func indexAssets(assets []SceneAsset) (map[string]map[string]bool, error) {
	index := make(map[string]map[string]bool, len(assets))
	seen := map[string]bool{}
	for i, a := range assets {
		key := strings.ToLower(a.ID)
		if !validResourceID(a.ID) || seen[key] {
			return nil, fmt.Errorf("assets[%d].id 非法或重复: %q", i, a.ID)
		}
		if a.Revision <= 0 {
			return nil, fmt.Errorf("assets[%d] (%s).revision 必须为正整数", i, a.ID)
		}
		seen[key] = true
		anchors := map[string]bool{}
		for j, p := range a.Anchors {
			if !validKey(p.ID) || anchors[p.ID] {
				return nil, fmt.Errorf("assets[%d] (%s).anchors[%d].id 非法或重复: %q", i, a.ID, j, p.ID)
			}
			if p.Position == nil {
				return nil, fmt.Errorf("assets[%d] (%s).anchors[%d] (%s).position 缺失", i, a.ID, j, p.ID)
			}
			if p.Direction == (Vec3{}) {
				return nil, fmt.Errorf("assets[%d] (%s).anchors[%d] (%s).direction 不能为零向量", i, a.ID, j, p.ID)
			}
			anchors[p.ID] = true
		}
		index[a.ID] = anchors
	}
	return index, nil
}

func indexSpecs(specs []SceneSpec) (map[string]map[string]bool, error) {
	index := make(map[string]map[string]bool, len(specs))
	seen := map[string]bool{}
	for i, spec := range specs {
		key := strings.ToLower(spec.ID)
		if !validResourceID(spec.ID) || seen[key] {
			return nil, fmt.Errorf("specs[%d].id 非法或重复: %q", i, spec.ID)
		}
		if spec.Revision <= 0 {
			return nil, fmt.Errorf("specs[%d] (%s).revision 必须为正整数", i, spec.ID)
		}
		seen[key] = true
		if spec.Fields == nil {
			return nil, fmt.Errorf("specs[%d] (%s).fields 必须是数组", i, spec.ID)
		}
		fields := map[string]bool{}
		for j, field := range spec.Fields {
			if !validKey(field) || fields[field] {
				return nil, fmt.Errorf("specs[%d] (%s).fields[%d] 非法或重复: %q", i, spec.ID, j, field)
			}
			fields[field] = true
		}
		index[spec.ID] = fields
	}
	return index, nil
}

func validateComponent(t SceneTwin, anchors map[string]map[string]bool) error {
	if t.Asset != "" {
		return fmt.Errorf("1.1 仅使用 assetId，不能填写 asset %q", t.Asset)
	}
	if t.Transform.S[0] == 0 || t.Transform.S[1] == 0 || t.Transform.S[2] == 0 {
		return fmt.Errorf("transform.s 各轴缩放不能为零")
	}
	switch t.Component {
	case "model":
		if !validKey(t.Type) {
			return fmt.Errorf("模型 type 不能为空")
		}
		if anchors[t.AssetID] == nil {
			return fmt.Errorf("assetId 未声明: %q", t.AssetID)
		}
		if t.Pipe != nil || t.Line != nil || t.Surface != nil || t.Start != nil || t.End != nil {
			return fmt.Errorf("component model 不能携带流动组件参数或端点")
		}
	case "flowpipe", "flowline", "flowsurface":
		if t.AssetID != "" {
			return fmt.Errorf("component %s 不能引用 assetId %q", t.Component, t.AssetID)
		}
		if t.Type != t.Component || (t.Pipe != nil) != (t.Component == "flowpipe") ||
			(t.Line != nil) != (t.Component == "flowline") || (t.Surface != nil) != (t.Component == "flowsurface") {
			return fmt.Errorf("component %s 与 type 或路径参数不匹配", t.Component)
		}
		if t.Pipe != nil && len(t.Pipe.Points) < 2 || t.Line != nil && len(t.Line.Points) < 2 || t.Surface != nil && len(t.Surface.Points) < 2 {
			return fmt.Errorf("component %s 的 points 至少需要两个折点", t.Component)
		}
	default:
		return fmt.Errorf("不支持的 component %q", t.Component)
	}
	return nil
}

func validateBinding(b TwinBinding, fields map[string]map[string]bool) error {
	if fields[b.Spec] == nil {
		return fmt.Errorf("spec 未声明: %q", b.Spec)
	}
	switch b.Role {
	case "route-origin", "route-waypoint", "route-sink", "station":
	default:
		return fmt.Errorf("未知 role %q", b.Role)
	}
	if c := b.When; c != nil {
		if !fields[b.Spec][c.Field] {
			return fmt.Errorf("when.field %q 未在规范 %q 中声明", c.Field, b.Spec)
		}
		switch c.Op {
		case "eq", "ne", "gt", "lt":
		default:
			return fmt.Errorf("未知 when.op %q", c.Op)
		}
		switch c.Value.(type) {
		case bool, string, float64, int:
		default:
			return fmt.Errorf("when.value 必须为字符串、数字或布尔值")
		}
	}
	return nil
}
