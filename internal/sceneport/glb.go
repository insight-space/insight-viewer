package sceneport

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"reflect"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// 仅向 glTF 解析器提供内存中的 JSON、BIN。离线导入不解析外部 URI。
func displayGLB(b []byte) ([]byte, error) {
	le := binary.LittleEndian
	if len(b) < 28 || string(b[:4]) != "glTF" || le.Uint32(b[4:]) != 2 || int(le.Uint32(b[8:])) != len(b) || len(b)%4 != 0 {
		return nil, errors.New("GLB 头、版本或长度无效")
	}
	end := 20 + int(le.Uint32(b[12:]))
	if end <= 20 || end > len(b)-8 || end%4 != 0 || end-20 > maxJSON || string(b[16:20]) != "JSON" || string(b[end+4:end+8]) != "BIN\x00" || int(le.Uint32(b[end:])) != len(b)-end-8 {
		return nil, errors.New("JSON 或 BIN 块无效")
	}
	var d gltf.Document
	raw := b[20:end]
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	if d.Asset.Version != "2.0" || len(d.Buffers) != 1 || d.Buffers[0] == nil || d.Buffers[0].URI != "" || len(d.ExtensionsRequired) > 0 {
		return nil, errors.New("需要自包含的 glTF 2.0，不支持外链或必需扩展")
	}
	buf := d.Buffers[0]
	bin := b[end+8:]
	if buf.ByteLength <= 0 || buf.ByteLength > len(bin) || len(bin)-buf.ByteLength > 3 {
		return nil, errors.New("缓冲区长度错误")
	}
	buf.Data = bin[:buf.ByteLength]
	if err := checkGeometry(&d); err != nil {
		return nil, err
	}
	if err := checkTextures(&d); err != nil {
		return nil, err
	}

	// 按 glTF 标准字段重建元数据，不交付生成工具、扩展私有数据或制作备注。
	// 保留运行时批处理使用的布尔标记和版权声明，不修改顶点及纹理。
	d.Asset.Generator = ""
	d.ExtensionsUsed = nil
	clean, err := json.Marshal(&d)
	if err != nil {
		return nil, err
	}
	var tree, original any
	if err = json.Unmarshal(clean, &tree); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &original); err != nil {
		return nil, err
	}
	trimExtras(tree)
	if reflect.DeepEqual(tree, original) {
		return b, nil
	}
	clean, err = json.Marshal(tree)
	if err != nil {
		return nil, err
	}
	for len(clean)%4 != 0 {
		clean = append(clean, ' ')
	}
	out := make([]byte, 20, 20+len(clean)+len(b)-end)
	copy(out, b[:20])
	out = append(out, clean...)
	out = append(out, b[end:]...)
	le.PutUint32(out[8:], uint32(len(out)))
	le.PutUint32(out[12:], uint32(len(clean)))
	return out, nil
}

func trimExtras(value any) {
	switch v := value.(type) {
	case []any:
		for _, child := range v {
			trimExtras(child)
		}
	case map[string]any:
		delete(v, "extensions")
		if name, ok := v["name"].(string); ok && (strings.Contains(name, ":/") || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "../")) {
			delete(v, "name")
		}
		extra, _ := v["extras"].(map[string]any)
		sculta, _ := extra["sculta"].(map[string]any)
		delete(v, "extras")
		for _, child := range v {
			trimExtras(child)
		}
		if sculta["watertight"] == true {
			v["extras"] = map[string]any{"sculta": map[string]bool{"watertight": true}}
		}
	}
}

func valid[T any](items []*T, i int) bool { return i >= 0 && i < len(items) && items[i] != nil }

func checkGeometry(d *gltf.Document) error {
	for i, v := range d.BufferViews {
		if _, err := modeler.ReadBufferView(d, v); err != nil {
			return fmt.Errorf("bufferView %d: %w", i, err)
		}
	}
	for i, a := range d.Accessors {
		if a == nil || a.BufferView == nil || !valid(d.BufferViews, *a.BufferView) || a.Sparse != nil || a.Count < 1 {
			return fmt.Errorf("无效访问器 %d", i)
		}
		v := d.BufferViews[*a.BufferView]
		width := a.ComponentType.ByteSize() * a.Type.Components()
		stride := v.ByteStride
		if stride == 0 {
			stride = width
		}
		if width <= 0 || stride < width || stride > 252 || v.ByteStride%4 != 0 || a.ByteOffset < 0 || a.ByteOffset > v.ByteLength-width ||
			(v.ByteOffset+a.ByteOffset)%a.ComponentType.ByteSize() != 0 || a.Count-1 > (v.ByteLength-a.ByteOffset-width)/stride {
			return fmt.Errorf("访问器 %d 越界", i)
		}
	}
	index := 0
	if d.Scene != nil {
		index = *d.Scene
	}
	if !valid(d.Scenes, index) {
		return errors.New("默认场景无效")
	}
	stack := append([]int(nil), d.Scenes[index].Nodes...)
	seen, meshes := map[int]bool{}, map[int]bool{}
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !valid(d.Nodes, i) || seen[i] {
			return fmt.Errorf("节点 %d 缺失或循环引用", i)
		}
		seen[i] = true
		n := d.Nodes[i]
		stack = append(stack, n.Children...)
		if n.Skin != nil {
			return fmt.Errorf("节点 %d 不是静态模型", i)
		}
		if n.Mesh == nil || meshes[*n.Mesh] {
			continue
		}
		m := *n.Mesh
		if !valid(d.Meshes, m) || len(d.Meshes[m].Primitives) == 0 {
			return fmt.Errorf("网格 %d 无效", m)
		}
		meshes[m] = true
		for _, p := range d.Meshes[m].Primitives {
			if err := checkPrimitive(d, p); err != nil {
				return fmt.Errorf("网格 %d: %w", m, err)
			}
		}
	}
	if len(meshes) == 0 {
		return errors.New("默认场景没有网格")
	}
	return nil
}

func checkPrimitive(d *gltf.Document, p *gltf.Primitive) error {
	if p == nil || len(p.Targets) != 0 || p.Material != nil && !valid(d.Materials, *p.Material) {
		return errors.New("图元或材质无效")
	}
	pos, ok := p.Attributes["POSITION"]
	if !ok || !valid(d.Accessors, pos) {
		return errors.New("缺少 POSITION")
	}
	points, err := modeler.ReadPosition(d, d.Accessors[pos], nil)
	if err != nil {
		return err
	}
	for _, v := range points {
		for _, x := range v {
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
				return errors.New("顶点坐标无效")
			}
		}
	}
	for attr, i := range p.Attributes {
		if !valid(d.Accessors, i) || d.Accessors[i].Count != len(points) {
			return fmt.Errorf("属性 %s 数量或索引无效", attr)
		}
	}
	count := len(points)
	if p.Indices != nil {
		if !valid(d.Accessors, *p.Indices) {
			return errors.New("缺少顶点索引")
		}
		a := d.Accessors[*p.Indices]
		if a.Normalized || d.BufferViews[*a.BufferView].ByteStride != 0 {
			return errors.New("顶点索引格式无效")
		}
		indices, err := modeler.ReadIndices(d, a, nil)
		if err != nil {
			return err
		}
		for _, idx := range indices {
			if int(idx) >= len(points) {
				return errors.New("顶点索引越界")
			}
		}
		count = len(indices)
	}
	if count < 3 || !(p.Mode == gltf.PrimitiveTriangles && count%3 == 0 || p.Mode == gltf.PrimitiveTriangleFan || p.Mode == gltf.PrimitiveTriangleStrip) {
		return errors.New("无效三角图元")
	}
	return nil
}

func checkTextures(d *gltf.Document) error {
	for i, img := range d.Images {
		var data []byte
		var err error
		switch {
		case img != nil && img.BufferView != nil && img.URI == "" && valid(d.BufferViews, *img.BufferView):
			data, err = modeler.ReadBufferView(d, d.BufferViews[*img.BufferView])
		case img != nil && img.BufferView == nil && img.IsEmbeddedResource():
			data, err = img.MarshalData()
		default:
			return fmt.Errorf("图片 %d 缺失或引用外链", i)
		}
		if err != nil {
			return err
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 64<<20 || img.BufferView != nil && img.MimeType != "image/"+format {
			return fmt.Errorf("图片 %d 格式或尺寸错误", i)
		}
		if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
			return err
		}
	}
	for i, t := range d.Textures {
		if t == nil || t.Source == nil || !valid(d.Images, *t.Source) || t.Sampler != nil && !valid(d.Samplers, *t.Sampler) {
			return fmt.Errorf("纹理 %d 无效", i)
		}
	}
	invalid := func(index *int) bool { return index == nil || !valid(d.Textures, *index) }
	for i, m := range d.Materials {
		if m == nil {
			return fmt.Errorf("材质 %d 为空", i)
		}
		p := m.PBRMetallicRoughness
		if m.NormalTexture != nil && invalid(m.NormalTexture.Index) ||
			m.OcclusionTexture != nil && invalid(m.OcclusionTexture.Index) ||
			m.EmissiveTexture != nil && invalid(&m.EmissiveTexture.Index) ||
			p != nil && p.BaseColorTexture != nil && invalid(&p.BaseColorTexture.Index) ||
			p != nil && p.MetallicRoughnessTexture != nil && invalid(&p.MetallicRoughnessTexture.Index) {
			return fmt.Errorf("材质 %d 的纹理引用无效", i)
		}
	}
	return nil
}
