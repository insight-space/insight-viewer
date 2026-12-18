package dataspec

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

type identity struct {
	key string
	ms  int64
}

type parser struct {
	Result
	spec Spec
	loc  *time.Location
	seen map[identity]int
	err  error
}

// Parse 一次读取整份文件。返回错误时 Result 仅供诊断，不可替换当前回放。
func Parse(data []byte, spec Spec) (Result, error) {
	loc, err := spec.validate()
	if err != nil {
		return Result{}, err
	}
	if spec.Replay == nil {
		return Result{}, fmt.Errorf("数据规范缺少 replay 回放配置")
	}
	p := parser{spec: spec, loc: loc, seen: make(map[identity]int)}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	start := 1
	for len(data) > 0 {
		first, rest, _ := bytes.Cut(data, []byte("\n"))
		first = bytes.TrimSpace(first)
		if len(first) == 0 {
			start++
			data = rest
			continue
		}
		if first[0] == '{' || first[0] == '[' {
			p.readJSONL(data, start)
		} else {
			p.readTable(data, first, start)
		}
		break
	}
	if p.err == nil && len(p.Events) == 0 {
		if len(data) == 0 {
			start = 1
		}
		p.fail(Diagnostic{start, "文件", "empty_file", "没有数据行"})
	}
	// 状态在原位置覆盖，按最终保留的行号恢复同一毫秒内的文件顺序。
	slices.SortFunc(p.Events, func(a, b Event) int {
		return cmp.Or(cmp.Compare(a.TimeMs, b.TimeMs), cmp.Compare(a.Line, b.Line))
	})
	return p.Result, p.err
}

func (p *parser) fail(d Diagnostic) {
	p.Diagnostics = append(p.Diagnostics, d)
	if p.err == nil {
		p.err = fmt.Errorf("第 %d 行，字段 %s：%s", d.Line, d.Field, d.Message)
	}
}

func (p *parser) reject(d Diagnostic) {
	p.Rejected++
	p.fail(d)
}

func (p *parser) required(f Field) bool {
	return f.Required || f.Key == p.spec.Replay.TimeField || f.Key == p.spec.Replay.BusinessKey
}

func (p *parser) add(line int, row map[string]any, isJSON bool) {
	r := p.spec.Replay
	e := Event{Line: line, Fields: make(map[string]any, len(p.spec.Fields)), Quality: map[string]string{}}
	for _, f := range p.spec.Fields {
		raw, present := row[f.Key]
		str, isString := raw.(string)
		if !present || raw == nil || isString && strings.TrimSpace(str) == "" {
			d := Diagnostic{line, f.Key, "missing", "字段缺失"}
			if present {
				d.Code, d.Message = "empty", "字段为空"
				e.Fields[f.Key] = raw
			}
			if p.required(f) {
				d.Code += "_required"
				d.Message = "必填" + d.Message
				p.reject(d)
				return
			}
			e.Quality[f.Key] = d.Code
			p.Diagnostics = append(p.Diagnostics, d)
			continue
		}
		if f.Key == r.BusinessKey {
			e.BusinessKey = str
		}
		if f.Key == r.TimeField {
			_, isNumber := raw.(json.Number)
			if isJSON && (f.Type == "number" && !isNumber || f.Type == "string" && !isString) {
				p.reject(Diagnostic{line, f.Key, "invalid_time", "时间类型应为 " + f.Type})
				return
			}
			ms, err := parseTime(strings.TrimSpace(fmt.Sprint(raw)), r.TimeFormat, p.loc)
			if err != nil {
				p.reject(Diagnostic{line, f.Key, "invalid_time", err.Error()})
				return
			}
			e.TimeMs, e.Fields[f.Key] = ms, raw
			continue
		}
		value, ok := convert(raw, f.Type, isJSON)
		if !ok {
			p.reject(Diagnostic{line, f.Key, "invalid_type", "无法解析为 " + f.Type + " 类型"})
			return
		}
		e.Fields[f.Key] = value
		if f.Type == "enum" && !slices.ContainsFunc(f.Values, func(v EnumValue) bool { return v.Value == str }) {
			e.Quality[f.Key] = "unknown_enum"
			p.Diagnostics = append(p.Diagnostics, Diagnostic{line, f.Key, "unknown_enum", fmt.Sprintf("未知枚举值 %.80q，已保留原值", str)})
		}
	}
	p.accept(e)
}

func convert(raw any, kind string, isJSON bool) (any, bool) {
	switch kind {
	case "string", "enum":
		v, ok := raw.(string)
		return v, ok
	case "bool":
		if isJSON {
			v, ok := raw.(bool)
			return v, ok
		}
		v, err := strconv.ParseBool(strings.TrimSpace(raw.(string)))
		return v, err == nil
	case "number":
		if _, ok := raw.(json.Number); isJSON && !ok {
			return nil, false
		}
		s := strings.TrimSpace(fmt.Sprint(raw))
		// Go 的 ParseFloat 还接受十六进制和下划线，文件内只认十进制。
		if strings.ContainsAny(s, "xX_") {
			return nil, false
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, false
		}
		if math.Abs(n) >= 1<<53 {
			return json.Number(s), json.Valid([]byte(s))
		}
		return n, true
	}
	return nil, false
}

// 先按文件顺序处理业务键，避免乱序补发改变首条事件或覆盖顺序。
func (p *parser) accept(e Event) {
	r := p.spec.Replay
	if r.BusinessKey != "" {
		id := identity{key: e.BusinessKey}
		if r.Mode == "state" {
			id.ms = e.TimeMs
		}
		if i, ok := p.seen[id]; ok {
			p.Duplicates++
			line := p.Events[i].Line
			d := Diagnostic{e.Line, r.BusinessKey, "duplicate_event", fmt.Sprintf("事件业务键重复，保留第 %d 行", line)}
			if r.Mode == "state" {
				d.Code, d.Message = "duplicate_state", fmt.Sprintf("业务键和时间重复，本行覆盖第 %d 行", line)
				p.Events[i] = e
			}
			p.Diagnostics = append(p.Diagnostics, d)
			return
		}
		p.seen[id] = len(p.Events)
	}
	p.Events = append(p.Events, e)
}
