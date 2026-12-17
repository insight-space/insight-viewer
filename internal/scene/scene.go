// Package scene 提供场景读取服务（只读 {dataRoot}/scenes/，由 studio 编辑落盘）。
// 每场景一个目录：meta.json（元数据）与 scene.json（SceneDoc v1.0）。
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

// SceneTwin 场景孪生体（assetId 指向共享资产库模型 id，流动组件无资产）
type SceneTwin struct {
	ID        string           `json:"id"`
	Type      string           `json:"type"` // 模板 id、llm 或 flowpipe/flowline/flowsurface
	Name      string           `json:"name"`
	AssetID   string           `json:"assetId"`
	Asset     string           `json:"asset"`
	Transform SceneTransform   `json:"transform"`
	Pipe      *FlowPipeData    `json:"pipe,omitempty"`    // 流动管道数据，仅 type=flowpipe
	Line      *FlowLineData    `json:"line,omitempty"`    // 流动线数据，仅 type=flowline
	Surface   *FlowSurfaceData `json:"surface,omitempty"` // 流动面数据，仅 type=flowsurface
	Bindings  []TwinBinding   `json:"bindings,omitempty"` // 数据绑定（引用 insight-data/dataspecs 规范）
}

// SceneDoc 场景文档（version 固定 "1.0"）
type SceneDoc struct {
	Version string      `json:"version"`
	Project string      `json:"project"`
	Twins   []SceneTwin `json:"twins"`
}

// SceneMeta 场景元数据（列表项）
type SceneMeta struct {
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

// sceneFileMeta 元数据与场景文档分开存，列表接口只读 meta.json
type sceneFileMeta struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	TwinCount int    `json:"twinCount"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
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
	return id != "" && !strings.ContainsAny(id, `/\`) && !strings.Contains(id, "..")
}

// List 场景列表，按目录修改时间倒序
func (s *Service) List() []SceneMeta {
	entries, err := os.ReadDir(s.scenesDir())
	if err != nil {
		return []SceneMeta{}
	}
	type item struct {
		meta sceneFileMeta
		mt   time.Time
	}
	var items []item
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.scenesDir(), e.Name(), "meta.json"))
		if err != nil {
			continue
		}
		var meta sceneFileMeta
		if json.Unmarshal(b, &meta) != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{meta: meta, mt: info.ModTime()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mt.After(items[j].mt) })
	metas := make([]SceneMeta, 0, len(items))
	for _, it := range items {
		metas = append(metas, toMeta(it.meta))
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
	var meta sceneFileMeta
	if b, err := os.ReadFile(filepath.Join(dir, "meta.json")); err != nil {
		return SceneDetail{}, fmt.Errorf("场景元数据缺失: %s", id)
	} else if json.Unmarshal(b, &meta) != nil {
		return SceneDetail{}, fmt.Errorf("场景元数据解析失败: %s", id)
	}
	var doc SceneDoc
	if b, err := os.ReadFile(filepath.Join(dir, "scene.json")); err != nil {
		return SceneDetail{}, fmt.Errorf("场景文档缺失: %s", id)
	} else if json.Unmarshal(b, &doc) != nil {
		return SceneDetail{}, fmt.Errorf("场景文档解析失败: %s", id)
	}
	return SceneDetail{Meta: toMeta(meta), Doc: doc}, nil
}

func toMeta(m sceneFileMeta) SceneMeta {
	return SceneMeta{
		ID: m.ID, Name: m.Name, TwinCount: m.TwinCount,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
