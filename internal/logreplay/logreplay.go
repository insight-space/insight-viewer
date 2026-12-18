// Package logreplay 日志回放服务：解析日志文件（CSV / TSV / JSONL 与平台运行时文本日志），
// 按时间轴以可调倍速回放，事件每 100ms 批量经注入的 Emitter 推送前端。
// 包不依赖 wails（Emitter / FilePicker 由 main 注入），便于单元测试。
package logreplay

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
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
)

// LogEvent 单条查询事件日志
type LogEvent struct {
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
	Generation  uint64      `json:"generation"` // 只接收当前播放段或新一轮的事件
	Playing     bool        `json:"playing"`
	Done        bool        `json:"done"`
	Speed       float64     `json:"speed"`
	Loop        bool        `json:"loop"`
	VirtualTime int64       `json:"virtualTime"`
	Index       int         `json:"index"`
	Total       int         `json:"total"`
	Feed        *FeedInfo   `json:"feed,omitempty"`
	Stats       *BatchStats `json:"stats,omitempty"` // SetSpeed、SetLoop 省略
}

// TickPayload 推给前端的事件批量（100ms 一批；超量采样防洪水）
type TickPayload struct {
	Generation  uint64     `json:"generation"`
	Stats       BatchStats `json:"stats"`  // 本拍全量增量，空拍为零
	Events      []LogEvent `json:"events"` // 动画样本
	VirtualTime int64      `json:"virtualTime"`
	Index       int        `json:"index"`
	Total       int        `json:"total"`
	Playing     bool       `json:"playing"`
	Done        bool       `json:"done"`
	Looped      bool       `json:"looped,omitempty"` // 仅新一轮首拍
}

// Emitter 事件推送（main 注入 win.EmitEvent）；FilePicker 原生文件选择（注入 app.Dialog）
type Emitter func(name string, data any)
type FilePicker func(title string) (string, error)

// 事件名（前端 Events.On 订阅）
const EventTick = "logreplay:tick"

const (
	defaultSpeed    = 300.0 // 默认 300 倍速（8 小时日志约 96 秒放完）
	maxSpeed        = 10000.0
	tickInterval    = 100 * time.Millisecond
	microsPerSecond = int64(time.Second / time.Microsecond)
	maxBatch        = 300 // 单批事件上限，超限均匀采样
)

// Service 日志回放服务（wails 绑定暴露 LoadFile/DemoFeed/PickFile/Start/Pause/SetSpeed/SetLoop/Seek/GetState/Unload）
type Service struct {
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

// LoadFile 解析日志文件（CSV/JSONL 自动识别），替换当前回放源并停止回放。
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
	return s.pick("选择日志文件（CSV / JSONL）")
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
	if speed < 0.1 {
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

// Seek 暂停并按进度比例 0..1 跳转，快照包含目标秒的所有事件。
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
	target := s.virtualTimeLocked()
	s.idx = sort.Search(len(s.events), func(i int) bool {
		return s.events[i].Time > target
	})
	return s.snapshotLocked()
}

// GetState 当前回放状态。
func (s *Service) GetState() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

// Snapshot 返回当前已加载事件的时间升序副本。
func (s *Service) Snapshot() []LogEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]LogEvent, len(s.events))
	copy(out, s.events)
	return out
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
	target := s.virtualTimeLocked()
	first := s.idx
	for s.idx < len(s.events) && s.events[s.idx].Time <= target {
		s.idx++
	}
	if s.idx == len(s.events) && !s.loop {
		s.stopLocked()
	}
	batch := s.events[first:s.idx]
	st := s.stateLocked()
	return &TickPayload{
		Generation:  st.Generation,
		Stats:       summarize(batch),
		Events:      sample(batch, maxBatch),
		VirtualTime: st.VirtualTime,
		Index:       st.Index,
		Total:       st.Total,
		Playing:     st.Playing,
		Done:        st.Done,
		Looped:      looped,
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
	return (s.info.EndTime - s.info.StartTime) * microsPerSecond
}

func (s *Service) virtualTimeLocked() int64 {
	if s.info == nil {
		return 0
	}
	return s.info.StartTime + s.elapsedMicros/microsPerSecond
}

// stateLocked 仅获取游标和控制状态，每拍无需重算累计统计。调用方持锁。
func (s *Service) stateLocked() State {
	return State{
		Generation:  s.generation,
		Playing:     s.playing,
		Done:        !s.playing && s.info != nil && s.idx == len(s.events),
		Speed:       s.speed,
		Loop:        s.loop,
		VirtualTime: s.virtualTimeLocked(),
		Index:       s.idx,
		Total:       len(s.events),
		Feed:        s.info,
	}
}

// snapshotLocked 在同一把锁下取得游标和该游标之前的完整统计。
func (s *Service) snapshotLocked() State {
	st := s.stateLocked()
	stats := summarize(s.events[:s.idx])
	st.Stats = &stats
	return st
}

// setFeed 装载事件（已按时间升序）。调用方持锁。
func (s *Service) setFeed(events []LogEvent, skipped int, source string) {
	s.stopLocked()
	s.generation++
	s.events, s.idx, s.elapsedMicros = events, 0, 0
	s.info = &FeedInfo{
		Count:     len(events),
		StartTime: events[0].Time,
		EndTime:   events[len(events)-1].Time,
		Source:    source,
		Skipped:   skipped,
	}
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

// ---------- 解析 ----------

// Parse 解析日志内容：首行以 '{' 开头按 JSONL；平台运行时文本日志（GoFrame
// `ts [LEVEL] {trace} [Tag] msg`）按行扫描「查询完成/查询失败退款」重建事件；否则按 CSV/TSV。
func Parse(b []byte) (events []LogEvent, skipped int, err error) {
	b = bytes.TrimPrefix(bytes.TrimSpace(b), []byte("\ufeff"))
	if len(b) == 0 {
		return nil, 0, fmt.Errorf("日志内容为空")
	}
	head := firstLine(b)
	if head[0] == '{' {
		return parseJSONL(b)
	}
	if looksLikeTextLog(head) {
		return parseTextLog(b)
	}
	return parseCSV(b)
}

// looksLikeTextLog 首行形如 `2026-12-16T00:14:25.579+08:00 [INFO] {trace} ...` 判定为文本日志。
func looksLikeTextLog(head string) bool {
	if len(head) < 20 || !strings.HasPrefix(head, "20") || head[10] != 'T' {
		return false
	}
	return strings.Contains(head, "] {")
}

func firstLine(b []byte) string {
	i := bytes.IndexByte(b, '\n')
	if i < 0 {
		return strings.TrimSpace(string(b))
	}
	return strings.TrimSpace(string(b[:i]))
}

// rawEvent JSONL 宽松字段（time 兼容 unix 秒/毫秒数字或字符串）
type rawEvent struct {
	Time         any     `json:"time"`
	QueryNo      string  `json:"queryNo"`
	Channel      string  `json:"channel"`
	Product      string  `json:"product"`
	CacheHit     any     `json:"cacheHit"`
	QueryType    string  `json:"queryType"`
	Status       string  `json:"status"`
	ResponseTime int     `json:"responseTime"`
	Amount       float64 `json:"amount"`
	CustomerID   uint64  `json:"customerId"`
}

func parseJSONL(b []byte) (events []LogEvent, skipped int, err error) {
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var r rawEvent
		if json.Unmarshal([]byte(line), &r) != nil {
			skipped++
			continue
		}
		ev, ok := r.normalize()
		if !ok {
			skipped++
			continue
		}
		events = append(events, ev)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Time < events[j].Time })
	return events, skipped, nil
}

func (r *rawEvent) normalize() (LogEvent, bool) {
	t, ok := parseFlexTime(r.Time)
	if !ok {
		return LogEvent{}, false
	}
	ev := LogEvent{
		Time: t, QueryNo: r.QueryNo, Channel: strings.ToUpper(strings.TrimSpace(r.Channel)),
		Product: r.Product, CacheHit: parseFlexBool(r.CacheHit) || strings.EqualFold(r.QueryType, "CACHE"),
		Status:       strings.ToUpper(strings.TrimSpace(r.Status)),
		ResponseTime: r.ResponseTime, Amount: r.Amount, CustomerID: r.CustomerID,
	}
	if ev.Status == "" {
		ev.Status = "SUCCESS"
	}
	return ev, true
}

// ---------- 平台运行时文本日志 ----------

// parseTextLog GoFrame 文本日志（`ts [LEVEL] {trace} [Tag] msg`）：
// 「查询完成: k=v, ...」→ SUCCESS 事件；「查询失败退款: k=v, ...」→ FAILED 事件；
// 同 trace 内最近出现的 [XxxAdapter] 标签作为事件渠道（缓存命中无上游调用则渠道为空）。
func parseTextLog(b []byte) (events []LogEvent, skipped int, err error) {
	chOf := map[string]string{} // traceID → 渠道
	for _, line := range strings.Split(string(b), "\n") {
		if tag, tid, ok := adapterTag(line); ok {
			chOf[tid] = tag
			continue
		}
		var ev LogEvent
		var ok bool
		switch {
		case strings.Contains(line, "查询完成: "):
			ev, ok = parseQueryDoneLine(line)
		case strings.Contains(line, "查询失败退款: "):
			ev, ok = parseQueryFailedLine(line)
		default:
			continue
		}
		if !ok {
			skipped++
			continue
		}
		if ch := chOf[traceOf(line)]; ch != "" {
			ev.Channel = ch
		}
		events = append(events, ev)
	}
	if len(events) == 0 {
		return nil, 0, fmt.Errorf("文本日志中未找到「查询完成/查询失败退款」行")
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Time < events[j].Time })
	return events, skipped, nil
}

// lineTimestamp 取行首时间戳（首个空格前）并解析。
func lineTimestamp(prefix string) (int64, bool) {
	if sp := strings.IndexByte(prefix, ' '); sp > 0 {
		prefix = prefix[:sp]
	}
	return parseTimeString(prefix)
}

// traceOf 提取 {traceID}；无则返回空串。
func traceOf(line string) string {
	i := strings.Index(line, "{")
	j := strings.Index(line, "}")
	if i < 0 || j <= i+1 {
		return ""
	}
	return line[i+1 : j]
}

// adapterTag 提取 `] {trace} [Tag]` 的适配器标签并映射渠道编码；非适配器行 ok=false。
func adapterTag(line string) (channel, tid string, ok bool) {
	tid = traceOf(line)
	if tid == "" {
		return "", "", false
	}
	k := strings.Index(line, "} [")
	if k < 0 {
		return "", "", false
	}
	rest := line[k+3:]
	e := strings.IndexByte(rest, ']')
	if e <= 0 || !strings.HasSuffix(rest[:e], "Adapter") {
		return "", "", false
	}
	return adapterChannel(rest[:e]), tid, true
}

// adapterChannels 适配器名（去 Adapter 后缀）→ 渠道编码
var adapterChannels = map[string]string{
	"Xunfeng": "XUNFENG",
	"Lanjing": "LANJING",
	"Feiyu":   "FEIYU",
	"Qianli":  "QIANLI",
	"Selfapi": "SELF", // 自营接口
}

func adapterChannel(tag string) string {
	name := strings.TrimSuffix(tag, "Adapter")
	if ch, ok := adapterChannels[name]; ok {
		return ch
	}
	return strings.ToUpper(name)
}

// parseQueryDoneLine 「查询完成: queryNo=..., product=..., customerId=..., waybillNo=...,
// cacheHit=true, queryType=CACHE, amount=0.00, responseTime=3ms」
func parseQueryDoneLine(line string) (LogEvent, bool) {
	const marker = "查询完成: "
	i := strings.Index(line, marker)
	t, ok := lineTimestamp(line[:i])
	if !ok {
		return LogEvent{}, false
	}
	kv := parseKV(line[i+len(marker):])
	ev := LogEvent{
		Time: t, QueryNo: kv["queryNo"], Product: kv["product"], Status: "SUCCESS",
		CacheHit: strings.EqualFold(kv["cacheHit"], "true") || strings.EqualFold(kv["queryType"], "CACHE"),
	}
	if ev.QueryNo == "" {
		return LogEvent{}, false
	}
	ev.CustomerID, _ = strconv.ParseUint(kv["customerId"], 10, 64)
	ev.Amount, _ = strconv.ParseFloat(kv["amount"], 64)
	ev.ResponseTime = parseDurationMs(kv["responseTime"])
	return ev, true
}

// parseQueryFailedLine 「查询失败退款: customerId=..., amount=..., queryNo=..., reason=...」
func parseQueryFailedLine(line string) (LogEvent, bool) {
	const marker = "查询失败退款: "
	i := strings.Index(line, marker)
	t, ok := lineTimestamp(line[:i])
	if !ok {
		return LogEvent{}, false
	}
	kv := parseKV(line[i+len(marker):])
	ev := LogEvent{Time: t, QueryNo: kv["queryNo"], Status: "FAILED"}
	ev.CustomerID, _ = strconv.ParseUint(kv["customerId"], 10, 64)
	ev.Amount, _ = strconv.ParseFloat(kv["amount"], 64)
	return ev, true
}

// parseKV 逗号分隔的 k=v 对（值中无逗号：单号/错误码/时间均不含）。
func parseKV(s string) map[string]string {
	m := map[string]string{}
	for _, pair := range strings.Split(s, ",") {
		if k, v, found := strings.Cut(strings.TrimSpace(pair), "="); found {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return m
}

// parseDurationMs "492ms"/"1.5s"/"3" → 毫秒。
func parseDurationMs(s string) int {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "ms") {
		n, _ := strconv.ParseFloat(strings.TrimSuffix(s, "ms"), 64)
		return int(n)
	}
	if strings.HasSuffix(s, "s") {
		n, _ := strconv.ParseFloat(strings.TrimSuffix(s, "s"), 64)
		return int(n * 1000)
	}
	n, _ := strconv.Atoi(s)
	return n
}

// parseCSV 带表头 CSV/TSV：分隔符自动识别（表头含制表符且无逗号按 TSV，
// 兼容 mysql --batch 导出）；列名归一（小写去空白/下划线）后按别名映射。
func parseCSV(b []byte) (events []LogEvent, skipped int, err error) {
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	head := firstLine(b)
	if strings.ContainsRune(head, '\t') && !strings.ContainsRune(head, ',') {
		r.Comma = '\t'
	}
	rows, err := r.ReadAll()
	if err != nil {
		return nil, 0, fmt.Errorf("CSV 解析失败: %w", err)
	}
	if len(rows) < 2 {
		return nil, 0, fmt.Errorf("CSV 缺少数据行")
	}
	col := map[string]int{}
	for i, name := range rows[0] {
		key := normCol(name)
		if alias, ok := csvAliases[key]; ok {
			key = alias
		}
		col[key] = i
	}
	if _, ok := col["time"]; !ok {
		return nil, 0, fmt.Errorf("CSV 缺少时间列（time/created_at/时间），表头: %v", rows[0])
	}
	get := func(row []string, key string) string {
		if i, ok := col[key]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	for _, row := range rows[1:] {
		if len(row) == 0 || strings.Join(row, "") == "" {
			continue
		}
		t, ok := parseTimeString(get(row, "time"))
		if !ok {
			skipped++
			continue
		}
		queryType := get(row, "querytype")
		cache := parseFlexStringBool(get(row, "cachehit")) || strings.EqualFold(queryType, "CACHE")
		status := strings.ToUpper(get(row, "status"))
		if status == "" {
			status = "SUCCESS"
		}
		rt, _ := strconv.Atoi(get(row, "responsetime"))
		amount, _ := strconv.ParseFloat(strings.Trim(strings.TrimSpace(get(row, "amount")), "¥￥, "), 64)
		cid, _ := strconv.ParseUint(get(row, "customerid"), 10, 64)
		events = append(events, LogEvent{
			Time: t, QueryNo: get(row, "queryno"), Channel: strings.ToUpper(get(row, "channel")),
			Product: get(row, "product"), CacheHit: cache, Status: status,
			ResponseTime: rt, Amount: amount, CustomerID: cid,
		})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Time < events[j].Time })
	return events, skipped, nil
}

// normCol 列名归一：小写、去空白/下划线/连字符/全角空格。
func normCol(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("_", "", "-", "", " ", "", "　", "").Replace(s)
	return s
}

// csvAliases 列别名 → 统一键（parseCSV 的 col 查询用统一键）
var csvAliases = map[string]string{
	"time": "time", "createdat": "time", "createtime": "time", "时间": "time", "查询时间": "time",
	"queryno": "queryno", "查询编号": "queryno", "no": "queryno",
	"channel": "channel", "channelcode": "channel", "渠道": "channel", "上游渠道": "channel", "渠道编码": "channel",
	"product": "product", "productcode": "product", "产品": "product", "产品编码": "product",
	"cachehit": "cachehit", "缓存": "cachehit", "是否命中缓存": "cachehit", "命中缓存": "cachehit",
	"querytype": "querytype", "查询类型": "querytype",
	"status": "status", "状态": "status",
	"responsetime": "responsetime", "响应时间": "responsetime", "耗时": "responsetime", "响应耗时": "responsetime", "响应耗时（毫秒）": "responsetime",
	"amount": "amount", "金额": "amount", "扣费金额": "amount", "扣费": "amount",
	"customerid": "customerid", "客户": "customerid", "客户id": "customerid",
}

// parseFlexTime 兼容 unix 秒/毫秒数字与常见时间字符串。
func parseFlexTime(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return unixFromNumber(int64(x)), true
	case json.Number:
		n, err := x.Int64()
		if err != nil {
			return 0, false
		}
		return unixFromNumber(n), true
	case string:
		return parseTimeString(x)
	case nil:
		return 0, false
	}
	return 0, false
}

func unixFromNumber(n int64) int64 {
	if n > 1e12 { // 毫秒
		return n / 1000
	}
	return n
}

var timeLayouts = []string{
	"2006-01-02 15:04:05",
	"2006-01-02 15:04:05.999",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04:05Z07:00",
	time.RFC3339,
	"2006/01/02 15:04:05",
}

func parseTimeString(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return unixFromNumber(n), true
	}
	for _, layout := range timeLayouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Unix(), true
		}
	}
	return 0, false
}

// parseFlexBool / parseFlexStringBool 兼容 YES/NO、true/false、1/0。
func parseFlexBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return parseFlexStringBool(x)
	}
	return false
}

func parseFlexStringBool(s string) bool {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "YES", "TRUE", "Y", "1", "命中":
		return true
	}
	return false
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
