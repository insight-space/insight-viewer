// Package scene 提供场景读取服务（只读 {dataRoot}/scenes/，由 studio 编辑落盘）。
// 每场景一个目录，meta.json 指向已完整写入的 scene.<修订号>.json。
package scene

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Vec3 三维向量 [x, y, z]
type Vec3 [3]float64

// SceneTransform 变换：p 位置（米）、r 旋转（度）、s 缩放
type SceneTransform struct {
	P Vec3 `json:"p"`
	R Vec3 `json:"r"`
	S Vec3 `json:"s"`
}

// FlowPipeData 流动管道参数（仅 type=flowpipe 的 twin 携带）
type FlowPipeData struct {
	Orthogonal   bool    `json:"orthogonal,omitempty"`   // 经过固定折点，沿世界坐标轴走线
	Points       []Vec3  `json:"points"`                 // 路径折点（局部坐标，米），至少 2 个
	Radius       float64 `json:"radius"`                 // 管半径（米）
	Speed        float64 `json:"speed"`                  // 流速（米/秒，负值反向）
	Color        string  `json:"color"`                  // 流纹颜色 #rrggbb
	Period       float64 `json:"period"`                 // 纹理周期对应的管长（米）
	Autoreverse  bool    `json:"autoreverse,omitempty"`  // 正反交替流动（三角波相位）
	BeginPercent float64 `json:"beginPercent,omitempty"` // 起始相位 0..1（多段管衔接同步用）
}

// FlowLineData 流动线参数（仅 type=flowline 的 twin 携带）
type FlowLineData struct {
	Orthogonal   bool    `json:"orthogonal,omitempty"`   // 经过固定折点，沿世界坐标轴走线
	Points       []Vec3  `json:"points"`                 // 路径折点（局部坐标，米），至少 2 个
	Width        float64 `json:"width"`                  // 线宽（米）
	Speed        float64 `json:"speed"`                  // 流速（米/秒，负值反向）
	Color        string  `json:"color"`                  // 流纹颜色 #rrggbb
	Period       float64 `json:"period"`                 // 纹理周期对应的长度（米）
	Autoreverse  bool    `json:"autoreverse,omitempty"`  // 正反交替流动（三角波相位）
	BeginPercent float64 `json:"beginPercent,omitempty"` // 起始相位 0..1（多段衔接同步用）
}

// FlowSurfaceData 流动面参数（仅 type=flowsurface 的 twin 携带）
type FlowSurfaceData struct {
	Orthogonal   bool    `json:"orthogonal,omitempty"`   // 经过固定折点，沿世界坐标轴走线
	Points       []Vec3  `json:"points"`                 // 路径折点（局部坐标，米），至少 2 个
	Width        float64 `json:"width"`                  // 带宽（米）
	Speed        float64 `json:"speed"`                  // 流速（米/秒，负值反向）
	Color        string  `json:"color"`                  // 流纹颜色 #rrggbb
	Period       float64 `json:"period"`                 // 纹理周期对应的长度（米）
	Autoreverse  bool    `json:"autoreverse,omitempty"`  // 正反交替流动（三角波相位）
	BeginPercent float64 `json:"beginPercent,omitempty"` // 起始相位 0..1（多段衔接同步用）
}

// BindingCond 绑定条件：字段 + 操作符 + 值（string/number/bool）
type BindingCond struct {
	Field string `json:"field"`
	Op    string `json:"op"` // eq | ne | gt | lt
	Value any    `json:"value,omitempty"`
}

// TwinBinding twin 数据绑定：声明对象在数据叙事中的角色与字段条件
// （role ∈ route-origin | route-waypoint | route-sink | station，规范见 docs/数据绑定规范.md）
type TwinBinding struct {
	Spec string       `json:"spec"` // 数据规范 id（insight-data/dataspecs/{specId}）
	Role string       `json:"role"`
	When *BindingCond `json:"when,omitempty"`
}

// ModelLabel 用实例自身的资产锚点定位，引线偏移用世界坐标（米）。
type ModelLabel struct {
	AnchorID string `json:"anchorId"`
	Text     string `json:"text"`
	Offset   *Vec3  `json:"offset"`
}

// SceneTwin 场景孪生体（assetId 指向共享资产库模型 id，流动组件无资产）
type SceneTwin struct {
	Label     *ModelLabel      `json:"label,omitempty"`
	Locked    bool             `json:"locked,omitempty"`
	ID        string           `json:"id"`
	Component string           `json:"component"` // 渲染组件，不随模板名改变
	Type      string           `json:"type"`      // 模板 id、llm 或 flowpipe/flowline/flowsurface
	Name      string           `json:"name"`
	AssetID   string           `json:"assetId,omitempty"`
	Start     *AnchorRef       `json:"start,omitempty"`
	End       *AnchorRef       `json:"end,omitempty"`
	Transform SceneTransform   `json:"transform"`
	Pipe      *FlowPipeData    `json:"pipe,omitempty"`     // 流动管道数据，仅 type=flowpipe
	Line      *FlowLineData    `json:"line,omitempty"`     // 流动线数据，仅 type=flowline
	Surface   *FlowSurfaceData `json:"surface,omitempty"`  // 流动面数据，仅 type=flowsurface
	Bindings  []TwinBinding    `json:"bindings,omitempty"` // 数据绑定（引用 insight-data/dataspecs 规范）
}

// SceneDoc 1.1 在场景内声明所引用的资产和数据规范修订。
type SceneDoc struct {
	Layout   *Layout      `json:"layout,omitempty"`
	Version  string       `json:"version"`
	Project  string       `json:"project"`
	Revision int          `json:"revision"`
	Unit     string       `json:"unit"`
	Camera   *Camera      `json:"camera,omitempty"`
	Assets   []SceneAsset `json:"assets,omitempty"`
	Specs    []SceneSpec  `json:"specs,omitempty"`
	Twins    []SceneTwin  `json:"twins"`
}

type Camera struct {
	Position *Vec3   `json:"position"`
	Target   *Vec3   `json:"target"`
	FOV      float64 `json:"fov"` // 垂直视场角（度）
}

type SceneAsset struct {
	ID       string   `json:"id"`
	Revision int      `json:"revision"`
	Anchors  []Anchor `json:"anchors,omitempty"`
}

// Anchor 模型局部坐标系中的点（米）与朝向。
type Anchor struct {
	ID        string `json:"id"`
	Position  *Vec3  `json:"position"` // 必填，区分缺失和局部原点
	Direction Vec3   `json:"direction"`
}

// AnchorRef 先定位实例，再在实例引用的资产上寻找锚点。
type AnchorRef struct {
	TwinID   string `json:"twinId"`
	AnchorID string `json:"anchorId"`
}

type SceneSpec struct {
	ID       string   `json:"id"`
	Revision int      `json:"revision"`
	Fields   []string `json:"fields"`
}

// SceneMeta 场景元数据（列表项）
type SceneMeta struct {
	Revision  int    `json:"revision"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	TwinCount int    `json:"twinCount"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// SceneDetail 场景详情（meta + doc）
type SceneDetail struct {
	Meta SceneMeta `json:"meta"`
	Doc  SceneDoc  `json:"doc"`
}

// RevisionFile 只能由已校验的正整数修订号构造。
func RevisionFile(revision int) string {
	return fmt.Sprintf("scene.%d.json", revision)
}

// Service 场景读取服务
type Service struct {
	dataRoot string
}

// NewService 建立场景服务，读 {dataRoot}/scenes/
func NewService(dataRoot string) *Service {
	return &Service{dataRoot: dataRoot}
}

func (s *Service) scenesDir() string {
	return filepath.Join(s.dataRoot, "scenes")
}

// validID 拒绝携带路径成分的 id，防止目录穿越
func validID(id string) bool {
	return filepath.IsLocal(id) && !strings.HasSuffix(id, ".") && !strings.HasSuffix(id, " ") && !strings.ContainsAny(id, "/\\:\x00") && !strings.Contains(id, "..")
}

// List 场景列表，按已生效修订的提交时间倒序
func (s *Service) List() []SceneMeta {
	base := s.scenesDir()
	entries, err := os.ReadDir(base)
	if err != nil {
		return []SceneMeta{}
	}
	type item struct {
		meta SceneMeta
		mt   time.Time
	}
	var items []item
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(base, e.Name(), "meta.json"))
		if err != nil {
			continue
		}
		var meta SceneMeta
		if json.Unmarshal(b, &meta) != nil || meta.ID != e.Name() || meta.Revision < 1 {
			continue
		}
		info, err := os.Stat(filepath.Join(base, e.Name(), "meta.json"))
		if err != nil {
			continue
		}
		items = append(items, item{meta: meta, mt: info.ModTime()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mt.After(items[j].mt) })
	metas := make([]SceneMeta, 0, len(items))
	for _, it := range items {
		metas = append(metas, it.meta)
	}
	return metas
}

// Get 读取单个场景
func (s *Service) Get(id string) (SceneDetail, error) {
	if !validID(id) {
		return SceneDetail{}, fmt.Errorf("非法场景 id: %q", id)
	}
	dir := filepath.Join(s.scenesDir(), id)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return SceneDetail{}, fmt.Errorf("场景不存在: %s", id)
	}
	var meta SceneMeta
	if b, err := os.ReadFile(filepath.Join(dir, "meta.json")); err != nil {
		return SceneDetail{}, fmt.Errorf("场景元数据缺失: %s", id)
	} else if json.Unmarshal(b, &meta) != nil || meta.ID != id || meta.Revision < 1 {
		return SceneDetail{}, fmt.Errorf("场景元数据解析失败: %s", id)
	}
	b, err := os.ReadFile(filepath.Join(dir, RevisionFile(meta.Revision)))
	if err != nil {
		return SceneDetail{}, fmt.Errorf("场景文档缺失: %s", id)
	}
	doc, err := Parse(b)
	if err != nil {
		return SceneDetail{}, fmt.Errorf("场景 %s: %w", id, err)
	}
	if doc.Revision != meta.Revision {
		return SceneDetail{}, fmt.Errorf("场景 %s 修订不一致: %d / %d", id, meta.Revision, doc.Revision)
	}
	return SceneDetail{Meta: meta, Doc: doc}, nil
}
