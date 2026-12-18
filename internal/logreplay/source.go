package logreplay

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"insight/viewer/internal/dataspec"
)

// NewProjectService 每次导入读取当前工程根，切换目录后不缓存旧规范。
func NewProjectService(emit Emitter, pick FilePicker, root func() string) *Service {
	s := NewService(emit, pick)
	s.root = root
	return s
}

type SpecChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func readSpec(root, id string) (dataspec.Spec, error) {
	var spec dataspec.Spec
	if !filepath.IsLocal(id) || strings.ContainsAny(id, "/\\:\x00") || strings.Contains(id, "..") || strings.HasSuffix(id, ".") || strings.TrimSpace(id) != id {
		return spec, fmt.Errorf("非法规范 ID %q", id)
	}
	b, err := os.ReadFile(filepath.Join(root, "dataspecs", id, "spec.json"))
	if err != nil {
		return spec, fmt.Errorf("读取规范 %s 失败: %w", id, err)
	}
	if err = json.Unmarshal(b, &spec); err != nil || spec.ID != id || spec.Version != "1.0" || strings.TrimSpace(spec.Name) == "" {
		return spec, fmt.Errorf("规范 %s 文件、名称、ID 或版本无效", id)
	}
	if spec.Replay == nil || spec.Source.Type != "log-replay" {
		return spec, fmt.Errorf("规范 %s 未声明文件回放", id)
	}
	return spec, nil
}

// ReplaySpecs 不把旧的纯绑定规范或其他来源当作文件导入选项。
func (s *Service) ReplaySpecs() ([]SpecChoice, error) {
	list := []SpecChoice{}
	if s.root == nil {
		return list, nil
	}
	root := s.root()
	entries, err := os.ReadDir(filepath.Join(root, "dataspecs"))
	if os.IsNotExist(err) {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if spec, err := readSpec(root, entry.Name()); err == nil {
			list = append(list, SpecChoice{spec.ID, spec.Name})
		}
	}
	return list, nil
}

// LoadSpecFile 先完整解析，再一次性更换回放源。失败不改变正在播放的批次、游标或统计。
func (s *Service) LoadSpecFile(path, id string) (*FeedInfo, error) {
	if s.root == nil {
		return nil, fmt.Errorf("未配置数据规范目录")
	}
	root := s.root()
	spec, err := readSpec(root, id)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取回放文件失败: %w", err)
	}
	result, err := dataspec.Parse(b, spec)
	if err != nil {
		return nil, fmt.Errorf("%s（%s）: %w", filepath.Base(path), spec.Name, err)
	}
	if len(result.Events) == 0 {
		return nil, fmt.Errorf("未解析到有效事件")
	}
	events := make([]LogEvent, len(result.Events))
	for i, record := range result.Events {
		ev := LogEvent{Event: record, Time: time.UnixMilli(record.TimeMs).Unix()}
		if id == "logistics-query" {
			if err := ev.projectQuery(); err != nil {
				return nil, fmt.Errorf("第 %d 行: %w", record.Line, err)
			}
		}
		events[i] = ev
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root() != root {
		return nil, fmt.Errorf("数据目录已切换，请重新选择文件")
	}
	s.setFeed(events, 0, filepath.Base(path))
	s.info.SpecID = id
	s.info.Mode = spec.Replay.Mode
	s.info.TimeZone = spec.Replay.TimeZone
	if s.info.TimeZone == "" {
		s.info.TimeZone = "UTC"
	}
	s.info.Duplicates = result.Duplicates
	s.info.DiagnosticCount = len(result.Diagnostics)
	// 每个播放快照都会携带 FeedInfo，避免重复传输整个诊断列表。
	if n := min(len(result.Diagnostics), 20); n > 0 {
		s.info.Diagnostics = append([]dataspec.Diagnostic(nil), result.Diagnostics[:n]...)
	}
	return s.info, nil
}

func numericText(value any) string {
	if f, ok := value.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(value)
}

// 旧的云港统计和动画仍使用固定字段。规范字段和质量原样保留在 Event 上。
func (e *LogEvent) projectQuery() error {
	e.QueryNo, _ = e.Fields["queryNo"].(string)
	e.Channel, _ = e.Fields["channel"].(string)
	e.Product, _ = e.Fields["product"].(string)
	e.Status, _ = e.Fields["status"].(string)
	e.CacheHit, _ = e.Fields["cacheHit"].(bool)
	// 保留 uint64 客户号，拒绝负数、小数及溢出，不经 float64 强转。
	var err error
	if e.CustomerID, err = strconv.ParseUint(numericText(e.Fields["customerId"]), 10, 64); err != nil {
		return fmt.Errorf("customerId 必须是无符号整数")
	}
	if e.ResponseTime, err = strconv.Atoi(numericText(e.Fields["responseTime"])); err != nil {
		return fmt.Errorf("responseTime 必须是整数")
	}
	if e.Amount, err = strconv.ParseFloat(numericText(e.Fields["amount"]), 64); err != nil {
		return fmt.Errorf("amount 必须是数值")
	}
	return nil
}

// 游标读数取自完整批次，即使有动画采样或跳转也不丢最后一行。
func (s *Service) currentLocked() *dataspec.Event {
	if s.idx == 0 || s.info.SpecID == "" || s.info.SpecID == "logistics-query" {
		return nil
	}
	ev := s.events[s.idx-1].Event
	ev.Fields = maps.Clone(ev.Fields)
	// Current 仅用于读数。超出 JS 安全整数范围时按原始十进制文本展示。
	for key, value := range ev.Fields {
		if number, ok := value.(json.Number); ok {
			if n, err := number.Float64(); err == nil && (n >= 1<<53 || n <= -1<<53) {
				ev.Fields[key] = number.String()
			}
		}
	}
	ev.Quality = maps.Clone(ev.Quality)
	return &ev
}

// Snapshot 返回时间升序副本，调用方修改映射不能影响下一次跳转。
func (s *Service) Snapshot() []LogEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]LogEvent, len(s.events))
	for i, ev := range s.events {
		ev.Fields = maps.Clone(ev.Fields)
		ev.Quality = maps.Clone(ev.Quality)
		out[i] = ev
	}
	return out
}
