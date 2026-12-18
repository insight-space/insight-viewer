package dataspec

import (
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // 离线 Windows 环境可能没有 IANA 时区库。
)

// Validate 校验字段和回放约定。没有 replay 的旧规范仍可供场景绑定。
func (s Spec) Validate() error {
	_, err := s.validate()
	return err
}

func (s Spec) validate() (*time.Location, error) {
	if len(s.Fields) == 0 {
		return nil, fmt.Errorf("规范字段 fields 不能为空")
	}
	types := make(map[string]string, len(s.Fields))
	for i, f := range s.Fields {
		if f.Key == "" || strings.TrimSpace(f.Key) != f.Key {
			return nil, fmt.Errorf("字段[%d] 的 key 不能为空或带首尾空白", i)
		}
		if _, ok := types[f.Key]; ok {
			return nil, fmt.Errorf("字段 key 重复：%s", f.Key)
		}
		types[f.Key] = f.Type
		switch f.Type {
		case "number", "string", "bool":
		case "enum":
			if len(f.Values) == 0 {
				return nil, fmt.Errorf("枚举字段 %s 缺少 values", f.Key)
			}
			seen := make(map[string]bool, len(f.Values))
			for _, v := range f.Values {
				if strings.TrimSpace(v.Value) == "" || seen[v.Value] {
					return nil, fmt.Errorf("字段 %s 的枚举值为空或重复：%q", f.Key, v.Value)
				}
				seen[v.Value] = true
			}
		default:
			return nil, fmt.Errorf("字段 %s 类型非法：%s", f.Key, f.Type)
		}
	}
	r := s.Replay
	if r == nil {
		return nil, nil
	}
	if r.Mode != "event" && r.Mode != "state" {
		return nil, fmt.Errorf("回放 mode 必须为 event 或 state")
	}
	if r.Mode == "state" && r.BusinessKey == "" {
		return nil, fmt.Errorf("状态回放需要业务键 businessKey")
	}
	if key := r.BusinessKey; key != "" && types[key] != "string" && types[key] != "enum" {
		return nil, fmt.Errorf("业务键 businessKey %q 必须指向 string 或 enum 字段", key)
	}
	switch r.TimeFormat {
	case "unix_s", "unix_ms":
		if types[r.TimeField] != "number" {
			return nil, fmt.Errorf("时间字段 timeField %q 必须指向 number 字段", r.TimeField)
		}
	case "rfc3339", "local":
		if types[r.TimeField] != "string" {
			return nil, fmt.Errorf("时间字段 timeField %q 必须指向 string 字段", r.TimeField)
		}
	default:
		return nil, fmt.Errorf("不支持的时间格式 timeFormat %q", r.TimeFormat)
	}
	if r.TimeFormat == "local" && r.TimeZone == "" || r.TimeZone == "Local" {
		return nil, fmt.Errorf("请指定明确的 IANA 时区 timeZone，如 Asia/Shanghai")
	}
	loc, err := time.LoadLocation(r.TimeZone)
	if err != nil {
		return nil, fmt.Errorf("无法识别时区 timeZone %q", r.TimeZone)
	}
	return loc, nil
}
