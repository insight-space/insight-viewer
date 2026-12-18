package scene

import (
	"bytes"
	"encoding/json"
	"fmt"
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

const sceneVersion = "1.1"

func versionError(version string) error {
	return fmt.Errorf("不支持的场景 version %q，仅支持 %s", version, sceneVersion)
}

// UnmarshalJSON 在打开、导入导出和 Wails 保存请求中使用相同的文档格式。
func (d *SceneDoc) UnmarshalJSON(data []byte) error {
	type document SceneDoc
	// 直接打开共享工程时仅识别 Studio 的制作字段，返回给展示端的仍是运行时文档。
	var doc struct {
		document
		Layers []struct {
			Name   string `json:"name"`
			Hidden bool   `json:"hidden"`
			Locked bool   `json:"locked"`
		} `json:"layers"`
		Views []struct {
			Name   string `json:"name"`
			Camera Camera `json:"camera"`
		} `json:"views"`
		Twins []struct {
			SceneTwin
			Group   string   `json:"group"`
			Layer   string   `json:"layer"`
			Pending []string `json:"pending"`
		} `json:"twins"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	err := dec.Decode(&doc)
	if doc.Version != sceneVersion {
		return versionError(doc.Version)
	}
	if err != nil {
		return err
	}
	*d = SceneDoc(doc.document)
	if doc.Twins != nil {
		d.Twins = make([]SceneTwin, len(doc.Twins))
		for i, t := range doc.Twins {
			d.Twins[i] = t.SceneTwin
		}
	}
	return nil
}

// Parse 读取并校验场景文档。
func Parse(data []byte) (SceneDoc, error) {
	var doc SceneDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return SceneDoc{}, fmt.Errorf("解析 scene.json: %w", err)
	}
	if err := doc.Validate(); err != nil {
		return SceneDoc{}, fmt.Errorf("scene.json: %w", err)
	}
	return doc, nil
}

func validKey(id string) bool {
	return id != "" && strings.TrimSpace(id) == id
}

func validResourceID(id string) bool {
	return validKey(id) && validID(id)
}

// Validate 只核对文档内的声明与引用。文件存在性和内容摘要由场景包检查。
func (d SceneDoc) Validate() error {
	if err := d.Layout.validate(); err != nil {
		return fmt.Errorf("layout: %w", err)
	}
	if d.Version != sceneVersion {
		return versionError(d.Version)
	}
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

	if t.Transform.S[0] == 0 || t.Transform.S[1] == 0 || t.Transform.S[2] == 0 {
		return fmt.Errorf("transform.s 各轴缩放不能为零")
	}
	if l := t.Label; l != nil {
		if t.Component != "model" {
			return fmt.Errorf("label 仅适用于模型")
		}
		if !anchors[t.AssetID][l.AnchorID] {
			return fmt.Errorf("label.anchorId: 资产 %q 缺少锚点 %q", t.AssetID, l.AnchorID)
		}
		if strings.TrimSpace(l.Text) == "" || len([]rune(l.Text)) > 48 || strings.ContainsAny(l.Text, "\r\n") {
			return fmt.Errorf("label.text 必须为 1 至 48 字的单行文字")
		}
		if l.Offset == nil {
			return fmt.Errorf("label.offset 缺失")
		}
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
