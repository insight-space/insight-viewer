// Package dataspec 按数据规范将 CSV、TSV 和 JSONL 转换为毫秒时间线。
package dataspec

type EnumValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Field struct {
	Key      string      `json:"key"`
	Label    string      `json:"label"`
	Type     string      `json:"type"`
	Unit     string      `json:"unit,omitempty"`
	Values   []EnumValue `json:"values,omitempty"`
	Required bool        `json:"required,omitempty"`
}

type Source struct {
	Type string `json:"type"`
	Note string `json:"note,omitempty"`
}

type Spec struct {
	Version     string  `json:"version"`
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	Source      Source  `json:"source"`
	Fields      []Field `json:"fields"`
	Revision    int     `json:"revision,omitempty"`
	Replay      *Replay `json:"replay,omitempty"`
}

type Replay struct {
	Mode        string `json:"mode"`
	TimeField   string `json:"timeField"`
	TimeFormat  string `json:"timeFormat"`
	TimeZone    string `json:"timeZone,omitempty"`
	BusinessKey string `json:"businessKey,omitempty"`
}

type Result struct {
	Events      []Event      `json:"events"`
	Diagnostics []Diagnostic `json:"diagnostics"`
	Duplicates  int          `json:"duplicates"`
	Rejected    int          `json:"rejected"`
}

type Event struct {
	TimeMs      int64             `json:"timeMs"`
	Line        int               `json:"line"`
	BusinessKey string            `json:"businessKey"`
	Fields      map[string]any    `json:"fields"`
	Quality     map[string]string `json:"quality"`
}

type Diagnostic struct {
	Line    int    `json:"line"`
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}
