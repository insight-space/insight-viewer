package logreplay

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"insight/viewer/internal/dataspec"
)

// ---------- 解析 ----------

// Parse 解析日志内容：首行以 '{' 开头按 JSONL；平台运行时文本日志（GoFrame
// `ts [LEVEL] {trace} [Tag] msg`）按行扫描「查询完成/查询失败退款」重建事件；否则按 CSV/TSV。
func Parse(b []byte) (events []LogEvent, skipped int, err error) {
	b = bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(b), []byte("\ufeff")))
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
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var r rawEvent
		if json.Unmarshal([]byte(line), &r) != nil {
			skipped++
			continue
		}
		if strings.TrimSpace(r.QueryNo) == "" && strings.TrimSpace(r.Channel) == "" {
			return nil, 0, fmt.Errorf("第 %d 行缺少云港查询字段，请选择对应的数据规范", i+1)
		}
		ev, ok := r.normalize()
		if !ok {
			skipped++
			continue
		}
		ev.Line = i + 1
		ev.BusinessKey = ev.QueryNo
		events = append(events, ev)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].TimeMs < events[j].TimeMs })
	return events, skipped, nil
}

func (r *rawEvent) normalize() (LogEvent, bool) {
	t, ok := parseFlexTime(r.Time)
	if !ok {
		return LogEvent{}, false
	}
	ev := LogEvent{
		Event: dataspec.Event{TimeMs: t}, Time: time.UnixMilli(t).Unix(), QueryNo: r.QueryNo, Channel: strings.ToUpper(strings.TrimSpace(r.Channel)),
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
	for i, line := range strings.Split(string(b), "\n") {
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
		ev.Line = i + 1
		ev.BusinessKey = ev.QueryNo
		events = append(events, ev)
	}
	if len(events) == 0 {
		return nil, 0, fmt.Errorf("文本日志中未找到「查询完成/查询失败退款」行")
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].TimeMs < events[j].TimeMs })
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
		Event: dataspec.Event{TimeMs: t}, Time: time.UnixMilli(t).Unix(), QueryNo: kv["queryNo"], Product: kv["product"], Status: "SUCCESS",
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
	if kv["queryNo"] == "" {
		return LogEvent{}, false
	}
	ev := LogEvent{Event: dataspec.Event{TimeMs: t}, Time: time.UnixMilli(t).Unix(), QueryNo: kv["queryNo"], Status: "FAILED"}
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
	if _, hasQuery := col["queryno"]; !hasQuery {
		if _, channel := col["channel"]; !channel {
			return nil, 0, fmt.Errorf("云港文件缺少查询编号或渠道列，请选择对应的数据规范")
		}
	}
	for i, row := range rows[1:] {
		if len(row) == 0 || strings.Join(row, "") == "" {
			continue
		}
		t, ok := parseTimeString(get(row, "time"))
		if !ok {
			skipped++
			continue
		}
		if get(row, "queryno") == "" && get(row, "channel") == "" {
			return nil, 0, fmt.Errorf("第 %d 行缺少云港查询编号或渠道，请选择对应的数据规范", i+2)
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
			Event: dataspec.Event{TimeMs: t, Line: i + 2, BusinessKey: get(row, "queryno")}, Time: time.UnixMilli(t).Unix(), QueryNo: get(row, "queryno"), Channel: strings.ToUpper(get(row, "channel")),
			Product: get(row, "product"), CacheHit: cache, Status: status,
			ResponseTime: rt, Amount: amount, CustomerID: cid,
		})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].TimeMs < events[j].TimeMs })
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
		return unixFromNumber(int64(x))
	case json.Number:
		n, err := x.Int64()
		if err != nil {
			return 0, false
		}
		return unixFromNumber(n)
	case string:
		return parseTimeString(x)
	case nil:
		return 0, false
	}
	return 0, false
}

// 仅旧格式按位数推断单位，声明规范时严格使用 timeFormat。
func unixFromNumber(n int64) (int64, bool) {
	if n > -1e12 && n < 1e12 {
		n *= 1000
	}
	year := time.UnixMilli(n).UTC().Year()
	return n, year >= 1 && year <= 9999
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
		return unixFromNumber(n)
	}
	for _, layout := range timeLayouts {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.UnixMilli(), true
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
