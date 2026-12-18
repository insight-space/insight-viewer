package dataspec

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"
)

func (p *parser) readTable(data, first []byte, start int) {
	r := csv.NewReader(bytes.NewReader(data))
	if bytes.ContainsRune(first, '\t') {
		r.Comma = '\t'
	}
	header, err := r.Read()
	if err != nil {
		p.fail(Diagnostic{start, "表头", "invalid_csv", "表头格式错误，请检查引号和分隔符"})
		return
	}
	columns := make(map[string]any, len(header))
	for i, key := range header {
		key = strings.TrimSpace(key)
		if key == "" || !utf8.ValidString(key) {
			p.fail(Diagnostic{start, "表头", "invalid_csv", "列名为空或不是 UTF-8 文本"})
			return
		}
		if _, exists := columns[key]; exists {
			p.fail(Diagnostic{start, key, "duplicate_column", "表头列名重复"})
			return
		}
		header[i] = key
		columns[key] = nil
	}
	for _, f := range p.spec.Fields {
		if _, ok := columns[f.Key]; !ok && p.required(f) {
			p.fail(Diagnostic{start, f.Key, "missing_column", "表头缺少必填列"})
		}
	}
	if p.err != nil {
		return
	}
records:
	for {
		values, err := r.Read()
		if err == io.EOF {
			return
		}
		if err != nil {
			line := start
			message := "引号格式错误"
			if e, ok := err.(*csv.ParseError); ok {
				line += e.Line - 1
				if e.Err == csv.ErrFieldCount {
					message = "列数与表头不一致"
				}
			}
			p.reject(Diagnostic{line, "记录", "invalid_csv", message})
			continue
		}
		line, _ := r.FieldPos(0)
		line += start - 1
		for i, v := range values {
			if !utf8.ValidString(v) {
				p.reject(Diagnostic{line, header[i], "invalid_csv", "字段不是 UTF-8 文本"})
				continue records
			}
			columns[header[i]] = v
		}
		p.add(line, columns, false)
	}
}

func (p *parser) readJSONL(data []byte, start int) {
	for b := range bytes.Lines(data) {
		line := start
		start++
		b = bytes.TrimSpace(b)
		if len(b) == 0 {
			continue
		}
		if b[0] != '{' || !utf8.Valid(b) || !json.Valid(b) {
			p.reject(Diagnostic{line, "记录", "invalid_json", "每行需要一个完整的 UTF-8 JSON 对象"})
			continue
		}
		row, duplicate := decodeObject(b)
		if row == nil {
			p.reject(Diagnostic{line, duplicate, "duplicate_key", "JSON 字段名重复"})
			continue
		}
		p.add(line, row, true)
	}
}

// 语法已通过 json.Valid。逐键解码，避免直接读入 map 时同名键被静默覆盖。
func decodeObject(b []byte) (map[string]any, string) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	dec.Token()
	row := map[string]any{}
	for dec.More() {
		token, _ := dec.Token()
		key := token.(string)
		if _, exists := row[key]; exists {
			return nil, key
		}
		var value any
		dec.Decode(&value)
		row[key] = value
	}
	return row, ""
}
