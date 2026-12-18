package dataspec

import (
	"encoding/json"
	"testing"
)

func checkJSON[T any](t *testing.T, input string) {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(input), &v); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(v)
	if err != nil || string(out) != input {
		t.Fatalf("JSON round trip got %s, %v; want %s", out, err, input)
	}
}

func TestJSONContracts(t *testing.T) {
	checkJSON[Spec](t, `{"version":"1.0","id":"a","name":"A","description":"sample","source":{"type":"log-replay","note":"A"},"fields":[{"key":"x","label":"X","type":"number","unit":"m"}]}`)
	checkJSON[Spec](t, `{"version":"1.0","id":"a","name":"A","source":{"type":"log-replay"},"fields":[{"key":"ts","label":"时间","type":"string","required":true},{"key":"id","label":"编号","type":"enum","values":[{"value":"01","label":"一"}]}],"revision":3,"replay":{"mode":"state","timeField":"ts","timeFormat":"local","timeZone":"Asia/Shanghai","businessKey":"id"}}`)
	checkJSON[Result](t, `{"events":[{"timeMs":42,"line":3,"businessKey":"01","fields":{"id":"01"},"quality":{"x":"missing"}}],"diagnostics":[{"line":3,"field":"x","code":"missing","message":"缺少字段"}],"duplicates":1,"rejected":0}`)
}
