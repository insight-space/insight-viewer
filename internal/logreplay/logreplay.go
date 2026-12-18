// Package logreplay 日志回放服务：解析日志文件（CSV / TSV / JSONL 与平台运行时文本日志），
// 按时间轴以可调倍速回放，事件每 100ms 批量经注入的 Emitter 推送前端。
// 包不依赖 wails（Emitter / FilePicker 由 main 注入），便于单元测试。
package logreplay

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"insight/viewer/internal/dataspec"
)

// LogEvent 使用毫秒事件，保留原有秒级字段及云港动画接口。
type LogEvent struct {
	dataspec.Event
	Time         int64   `json:"time"` // unix 秒
	QueryNo      string  `json:"queryNo"`
	Channel      string  `json:"channel"` // XUNFENG/LANJING/FEIYU/QIANLI/SELF，空=未知
	Product      string  `json:"product"`
	CacheHit     bool    `json:"cacheHit"`
	Status       string  `json:"status"`       // SUCCESS/FAILED/TIMEOUT/PENDING
	ResponseTime int     `json:"responseTime"` // 毫秒
	Amount       float64 `json:"amount"`
	CustomerID   uint64  `json:"customerId"`
}

// FeedInfo 回放源信息
type FeedInfo struct {
	SpecID          string                `json:"specId,omitempty"`
	Mode            string                `json:"mode,omitempty"`
	TimeZone        string                `json:"timeZone,omitempty"`
	Duplicates      int                   `json:"duplicates"`
	DiagnosticCount int                   `json:"diagnosticCount"`
	Diagnostics     []dataspec.Diagnostic `json:"diagnostics,omitempty"`
	StartTimeMs     int64                 `json:"startTimeMs"`
	EndTimeMs       int64                 `json:"endTimeMs"`

	Count     int    `json:"count"`
	StartTime int64  `json:"startTime"` // unix 秒
	EndTime   int64  `json:"endTime"`   // unix 秒
	Source    string `json:"source"`    // 文件名或 "demo"
	Skipped   int    `json:"skipped"`   // 解析跳过的坏行数
}

// MinuteCount 一个自然分钟内的查询数。
type MinuteCount struct {
	Minute int64 `json:"minute"` // Unix 分钟
	Count  int   `json:"count"`
}

// BatchStats 按完整事件统计。每拍返回增量，状态快照返回截至游标的累计值。
type BatchStats struct {
	Total       int            `json:"total"`
	Success     int            `json:"success"`
	Fail        int            `json:"fail"` // FAILED 和 TIMEOUT
	Pending     int            `json:"pending"`
	Cache       int            `json:"cache"`
	AmountCents int64          `json:"amountCents"` // 成功金额，逐笔取整到分
	Channels    map[string]int `json:"channels"`
	Customers   map[string]int `json:"customers"` // 十进制 ID，避免前端丢失 uint64 精度
	Minutes     []MinuteCount  `json:"minutes"`   // 时间升序
}

// State 回放状态（前端进度条/控件数据源）
type State struct {
	Current       *dataspec.Event `json:"current,omitempty"` // 通用回放游标前的最后一条原始记录
	Generation    uint64          `json:"generation"`        // 只接收当前播放段或新一轮的事件
	Playing       bool            `json:"playing"`
	Done          bool            `json:"done"`
	Speed         float64         `json:"speed"`
	Loop          bool            `json:"loop"`
	VirtualTimeMs int64           `json:"virtualTimeMs"`
	VirtualTime   int64           `json:"virtualTime"`
	Index         int             `json:"index"`
	Total         int             `json:"total"`
	Feed          *FeedInfo       `json:"feed,omitempty"`
	Stats         *BatchStats     `json:"stats,omitempty"` // SetSpeed、SetLoop 省略
}

// TickPayload 推给前端的事件批量（100ms 一批；超量采样防洪水）
type TickPayload struct {
	Current       *dataspec.Event `json:"current,omitempty"` // 通用回放游标前的最后一条原始记录
	Generation    uint64          `json:"generation"`
	Stats         BatchStats      `json:"stats"`  // 本拍全量增量，空拍为零
	Events        []LogEvent      `json:"events"` // 动画样本
	VirtualTimeMs int64           `json:"virtualTimeMs"`
	VirtualTime   int64           `json:"virtualTime"`
	Index         int             `json:"index"`
	Total         int             `json:"total"`
	Playing       bool            `json:"playing"`
	Done          bool            `json:"done"`
	Looped        bool            `json:"looped,omitempty"` // 仅新一轮首拍
}

// Emitter 事件推送（main 注入 win.EmitEvent）；FilePicker 原生文件选择（注入 app.Dialog）
type Emitter func(name string, data any)
type FilePicker func(title string) (string, error)

// 事件名（前端 Events.On 订阅）
const EventTick = "logreplay:tick"

const (
	defaultSpeed = 300.0 // 默认 300 倍速（8 小时日志约 96 秒放完）
	maxSpeed     = 10000.0
	tickInterval = 100 * time.Millisecond
	microsPerMs  = int64(time.Millisecond / time.Microsecond)
	maxBatch     = 300 // 单批事件上限，超限均匀采样
)

// Service 日志回放服务（wails 绑定暴露 LoadFile/DemoFeed/PickFile/Start/Pause/SetSpeed/SetLoop/Seek/GetState/Unload）
type Service struct {
	root          func() string
	mu            sync.Mutex
	emit          Emitter
	pick          FilePicker
	events        []LogEvent
	info          *FeedInfo
	playing       bool
	speed         float64
	loop          bool
	idx           int   // 下一待发事件下标
	elapsedMicros int64 // 相对起点累计，避免对 Unix 秒反复加浮点数造成漂移
	generation    uint64
	stopped       chan struct{}
}

// NewService 建立回放服务。emit/pick 由 main 注入（wails 窗口事件与原生对话框）。
func NewService(emit Emitter, pick FilePicker) *Service {
	return &Service{emit: emit, pick: pick, speed: defaultSpeed}
}

// LoadFile 兼容旧云港日志。新规范请使用 LoadSpecFile。
func (s *Service) LoadFile(path string) (*FeedInfo, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("日志文件路径为空")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取日志文件失败: %w", err)
	}
	events, skipped, err := Parse(b)
	if err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, fmt.Errorf("未解析到有效事件（跳过 %d 行）", skipped)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setFeed(events, skipped, filepath.Base(path))
	return s.info, nil
}

// DemoFeed 生成内置演示事件（固定种子可复现）：约 3000 条、8 营业小时、含缓存命中与失败。
func (s *Service) DemoFeed() (*FeedInfo, error) {
	events := demoEvents()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setFeed(events, 0, "demo")
	return s.info, nil
}

// PickFile 原生文件选择对话框（注入实现），用户取消返回空串。
func (s *Service) PickFile() (string, error) {
	return s.pick("选择日志文件（LOG / CSV / TSV / JSONL）")
}

// Start 开始/继续回放（从当前进度）。
func (s *Service) Start() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) == 0 {
		return State{}, fmt.Errorf("未加载日志")
	}
	if !s.playing {
		if s.idx == len(s.events) {
			s.idx, s.elapsedMicros = 0, 0
		}
		s.generation++
		s.playing = true
		s.stopped = make(chan struct{})
		go s.run(s.stopped)
	}
	return s.snapshotLocked(), nil
}

// Pause 暂停回放（保留进度）。
func (s *Service) Pause() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.playing {
		s.stopLocked()
		s.generation++
	}
	return s.snapshotLocked()
}

// SetSpeed 设置回放倍速（0.1~10000，钳位）。
func (s *Service) SetSpeed(speed float64) State {
	if speed < 0.1 || math.IsNaN(speed) {
		speed = 0.1
	}
	if speed > maxSpeed {
		speed = maxSpeed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.speed = speed
	return s.stateLocked()
}

// SetLoop 设置播完自动重播（回绕拍携带 looped 标记，前端可据此重置累计统计）。
func (s *Service) SetLoop(loop bool) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loop = loop
	return s.stateLocked()
}

// Seek 暂停并按进度比例 0..1 跳转，快照包含目标毫秒的所有事件。
func (s *Service) Seek(frac float64) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	s.generation++
	if s.info == nil {
		return s.snapshotLocked()
	}
	if frac < 0 || math.IsNaN(frac) {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	s.elapsedMicros = int64(math.Round(frac * float64(s.spanMicros())))
	target := s.virtualMillisLocked()
	s.idx = sort.Search(len(s.events), func(i int) bool {
		return s.events[i].TimeMs > target
	})
	return s.snapshotLocked()
}

// GetState 当前回放状态。
func (s *Service) GetState() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

// Unload 停止回放并清空事件源。
func (s *Service) Unload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	s.generation++
	s.events, s.info, s.idx, s.elapsedMicros = nil, nil, 0, 0
}

// run 回放循环：仅播放期存活；Pause/Unload/Seek 关闭 stopped 退出。
func (s *Service) run(stopped chan struct{}) {
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stopped:
			return
		case <-ticker.C:
			// 停止信号和时钟可能同时就绪。持锁核对归属，避免旧时钟推进新播放段。
			s.mu.Lock()
			if stopped != s.stopped {
				s.mu.Unlock()
				return
			}
			payload := s.advance()
			s.mu.Unlock()
			if payload == nil {
				return
			}
			s.emit(EventTick, *payload)
		}
	}
}

// advance 推进一拍（tickInterval × speed），收集区间事件并打包。调用方持锁。
func (s *Service) advance() *TickPayload {
	if !s.playing {
		return nil
	}
	// 末拍完整保留在上一轮，下一拍才换轮，不继承上轮越过终点的时间。
	looped := s.loop && s.idx == len(s.events)
	if looped {
		s.idx, s.elapsedMicros = 0, 0
		s.generation++
	}
	step := int64(math.Round(float64(tickInterval.Microseconds()) * s.speed))
	s.elapsedMicros = min(s.elapsedMicros+step, s.spanMicros())
	target := s.virtualMillisLocked()
	first := s.idx
	for s.idx < len(s.events) && s.events[s.idx].TimeMs <= target {
		s.idx++
	}
	if s.idx == len(s.events) && !s.loop {
		s.stopLocked()
	}
	batch := s.events[first:s.idx]
	st := s.stateLocked()
	return &TickPayload{
		Generation:    st.Generation,
		Stats:         s.batchStats(batch),
		Events:        sample(batch, maxBatch),
		VirtualTime:   st.VirtualTime,
		VirtualTimeMs: st.VirtualTimeMs,
		Current:       st.Current,
		Index:         st.Index,
		Total:         st.Total,
		Playing:       st.Playing,
		Done:          st.Done,
		Looped:        looped,
	}
}

// stopLocked 停止回放循环（playing=false，进度保留）。调用方持锁。
func (s *Service) stopLocked() {
	if s.stopped != nil {
		close(s.stopped)
		s.stopped = nil
	}
	s.playing = false
}

func (s *Service) spanMicros() int64 {
	return (s.info.EndTimeMs - s.info.StartTimeMs) * microsPerMs
}

func (s *Service) virtualMillisLocked() int64 {
	if s.info == nil {
		return 0
	}
	return s.info.StartTimeMs + s.elapsedMicros/microsPerMs
}

// stateLocked 仅获取游标和控制状态，每拍无需重算累计统计。调用方持锁。
func (s *Service) stateLocked() State {
	return State{
		Generation:    s.generation,
		Playing:       s.playing,
		Done:          !s.playing && s.info != nil && s.idx == len(s.events),
		Speed:         s.speed,
		Loop:          s.loop,
		VirtualTime:   time.UnixMilli(s.virtualMillisLocked()).Unix(),
		VirtualTimeMs: s.virtualMillisLocked(),
		Current:       s.currentLocked(),
		Index:         s.idx,
		Total:         len(s.events),
		Feed:          s.info,
	}
}

// snapshotLocked 在同一把锁下取得游标和该游标之前的完整统计。
func (s *Service) snapshotLocked() State {
	st := s.stateLocked()
	stats := s.batchStats(s.events[:s.idx])
	st.Stats = &stats
	return st
}

// setFeed 装载事件（已按时间升序）。调用方持锁。
func (s *Service) setFeed(events []LogEvent, skipped int, source string) {
	s.stopLocked()
	s.generation++
	s.events, s.idx, s.elapsedMicros = events, 0, 0
	for i := range events {
		if events[i].TimeMs == 0 {
			events[i].TimeMs = events[i].Time * 1000
		}
		if events[i].BusinessKey == "" {
			events[i].BusinessKey = events[i].QueryNo
		}
	}
	s.info = &FeedInfo{
		StartTimeMs: events[0].TimeMs, EndTimeMs: events[len(events)-1].TimeMs,
		Count:     len(events),
		StartTime: events[0].Time,
		EndTime:   events[len(events)-1].Time,
		Source:    source,
		Skipped:   skipped,
	}
}

// 设备采样只推进记录游标，避免制造客户、金额或渠道统计。
func (s *Service) batchStats(batch []LogEvent) BatchStats {
	if s.info != nil && s.info.SpecID != "" && s.info.SpecID != "logistics-query" {
		return BatchStats{Total: len(batch)}
	}
	return summarize(batch)
}

// summarize 按时间升序汇总完整事件，相邻的同分钟记录合并到一个桶。
func summarize(events []LogEvent) BatchStats {
	stats := BatchStats{
		Total:     len(events),
		Channels:  make(map[string]int),
		Customers: make(map[string]int),
		Minutes:   []MinuteCount{},
	}
	for _, ev := range events {
		switch ev.Status {
		case "SUCCESS":
			stats.Success++
			stats.AmountCents += amountCents(ev.Amount)
		case "FAILED", "TIMEOUT":
			stats.Fail++
		case "PENDING":
			stats.Pending++
		}

		channel := ev.Channel
		if ev.CacheHit {
			stats.Cache++
			channel = "__CACHE__"
		} else if channel == "" {
			channel = "__UNKNOWN__"
		}
		stats.Channels[channel]++
		stats.Customers[strconv.FormatUint(ev.CustomerID, 10)]++

		minute := int64(math.Floor(float64(ev.Time) / 60))
		last := len(stats.Minutes) - 1
		if last >= 0 && stats.Minutes[last].Minute == minute {
			stats.Minutes[last].Count++
		} else {
			stats.Minutes = append(stats.Minutes, MinuteCount{Minute: minute, Count: 1})
		}
	}
	return stats
}

// amountCents 按最短十进制表示逐笔四舍五入，避免 1.005 直接乘 100 后低于 100.5。
func amountCents(amount float64) int64 {
	whole, fraction, _ := strings.Cut(strconv.FormatFloat(math.Abs(amount), 'f', -1, 64), ".")
	fraction += "000"
	cents, err := strconv.ParseInt(whole+fraction[:2], 10, 64)
	if err != nil {
		return 0 // NaN、无穷大或单笔分值超出 int64 范围
	}
	if fraction[2] >= '5' {
		cents++
	}
	if amount < 0 {
		return -cents
	}
	return cents
}

// sample 批量超上限时均匀采样，限制动画事件数量。
func sample(events []LogEvent, max int) []LogEvent {
	if len(events) <= max {
		return events
	}
	out := make([]LogEvent, 0, max)
	for i := 0; i < max; i++ {
		out = append(out, events[i*len(events)/max])
	}
	return out
}

// ---------- 演示数据 ----------

// demoEvents 生成约 3000 条演示查询日志（8 小时，固定种子）。
func demoEvents() []LogEvent {
	rnd := rand.New(rand.NewSource(20261216))
	base := time.Date(2026, 12, 16, 9, 0, 0, 0, time.Local).Unix()
	channels := []string{"XUNFENG", "XUNFENG", "LANJING", "LANJING", "FEIYU", "FEIYU", "QIANLI", "SELF", "SELF", "SELF"}
	products := []string{"TRACK_QUERY", "ROUTE_PLAN", "ETA_PREDICT", "SIGN_PROOF"}
	var evs []LogEvent
	for t := 0.0; t < 8*3600; {
		t += 3 + rnd.Float64()*12 // 3~15s 间隔
		cache := rnd.Float64() < 0.35
		st := "SUCCESS"
		if rnd.Float64() < 0.05 {
			if rnd.Float64() < 0.5 {
				st = "FAILED"
			} else {
				st = "TIMEOUT"
			}
		}
		rt := 20 + rnd.Intn(180)
		amount := 0.5 + rnd.Float64()*1.5
		if !cache {
			rt = 800 + rnd.Intn(4200)
			amount = 3 + rnd.Float64()*12
		}
		evs = append(evs, LogEvent{
			Time:         base + int64(t),
			QueryNo:      fmt.Sprintf("Q%06d", len(evs)+1),
			Channel:      channels[rnd.Intn(len(channels))],
			Product:      products[rnd.Intn(len(products))],
			CacheHit:     cache,
			Status:       st,
			ResponseTime: rt,
			Amount:       amount,
			CustomerID:   1 + uint64(rnd.Intn(8)),
		})
	}
	return evs
}
