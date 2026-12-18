package dataspec

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestCSVQuality(t *testing.T) {
	input := "\ufeff\n ts ,id,flow,active,state,note\r\n1.25,001,0,false,RUN,x\r\n2,P01,,,OTHER,y\n"
	s := testSpec()
	s.Fields = append(s.Fields, Field{Key: "absent", Type: "number"})
	got, err := Parse([]byte(input), s)
	if err != nil || len(got.Events) != 2 {
		t.Fatalf("Parse() = %+v, %v", got, err)
	}
	a, b := got.Events[0], got.Events[1]
	want := map[string]any{"ts": "1.25", "id": "001", "flow": float64(0), "active": false, "state": "RUN"}
	if a.Line != 3 || a.TimeMs != 1250 || a.BusinessKey != "001" || !reflect.DeepEqual(a.Fields, want) || !reflect.DeepEqual(a.Quality, map[string]string{"absent": "missing"}) {
		t.Errorf("first event = %+v", a)
	}
	q := map[string]string{"absent": "missing", "active": "empty", "flow": "empty", "state": "unknown_enum"}
	if b.BusinessKey != "P01" || b.Fields["state"] != "OTHER" || b.Fields["flow"] != "" || !reflect.DeepEqual(b.Quality, q) {
		t.Errorf("second event = %+v", b)
	}
	checkDiagnostic(t, got, 4, "state", "unknown_enum")
}

func TestTSVPhysicalLines(t *testing.T) {
	input := "ts\tid\tflow\n2\t\"a,b\nc\"\t0\n\n1\tP02\t12.5\n"
	got, err := Parse([]byte(input), testSpec())
	if err != nil || len(got.Events) != 2 || got.Events[0].Line != 5 || got.Events[1].Line != 2 || got.Events[1].Fields["id"] != "a,b\nc" || got.Events[0].Fields["flow"] != 12.5 {
		t.Fatalf("Parse() = %+v, %v", got, err)
	}
}

func TestInvalidUTF8DoesNotReusePreviousRow(t *testing.T) {
	input := "ts,id,flow\n1,A,12\n2,\xff,3\n3,C,4"
	r, err := Parse([]byte(input), testSpec())
	if err == nil || r.Rejected != 1 || len(r.Events) != 2 || r.Events[0].Line != 2 || r.Events[1].Line != 4 {
		t.Fatalf("Parse() = %+v, %v", r, err)
	}
	checkDiagnostic(t, r, 3, "id", "invalid_csv")
}

func TestStringTimestampAsEventKey(t *testing.T) {
	s := testSpec()
	s.Replay = &Replay{Mode: "event", TimeField: "ts", TimeFormat: "local", TimeZone: "Asia/Shanghai", BusinessKey: "ts"}
	s.Fields = []Field{{Key: "ts", Type: "string"}}
	input := "ts\n1970-01-01 08:00:00\n1970-01-01 08:00:00.001"
	r, err := Parse([]byte(input), s)
	if err != nil || len(r.Events) != 2 || r.Events[0].BusinessKey != "1970-01-01 08:00:00" || r.Events[1].TimeMs != 1 {
		t.Fatalf("Parse() = %+v, %v", r, err)
	}
}

func TestJSONLTypes(t *testing.T) {
	input := `
{"ts":1.001,"id":"01","active":false,"state":null,"flow":9007199254740993,"extra":{"nested":true}}
{"ts":2,"id":"P01","flow":0}`
	got, err := Parse([]byte(input), testSpec())
	if err != nil || len(got.Events) != 2 {
		t.Fatalf("Parse() = %+v, %v", got, err)
	}
	a, b := got.Events[0], got.Events[1]
	want := map[string]any{"ts": json.Number("1.001"), "id": "01", "active": false, "state": nil, "flow": json.Number("9007199254740993")}
	if a.Line != 2 || a.TimeMs != 1001 || !reflect.DeepEqual(a.Fields, want) || !reflect.DeepEqual(a.Quality, map[string]string{"state": "empty"}) {
		t.Errorf("first event = %+v", a)
	}
	if b.Fields["flow"] != float64(0) || b.Quality["active"] != "missing" || b.Quality["state"] != "missing" {
		t.Errorf("second event = %+v", b)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
}

func TestOrderAndDuplicates(t *testing.T) {
	const input = "ts,id,flow\n2,a,1\n1,b,2\n2,c,3\n2,a,4\n0,a,5"
	for _, tc := range []struct {
		mode, key string
		lines     []int
		code      string
	}{
		{"state", "id", []int{6, 3, 4, 5}, "duplicate_state"},
		{"event", "id", []int{3, 2, 4}, "duplicate_event"},
		{"event", "", []int{6, 3, 2, 4, 5}, ""},
	} {
		t.Run(tc.mode+tc.key, func(t *testing.T) {
			s := testSpec()
			s.Replay.Mode, s.Replay.BusinessKey = tc.mode, tc.key
			got, err := Parse([]byte(input), s)
			var lines []int
			for _, e := range got.Events {
				lines = append(lines, e.Line)
			}
			if err != nil || got.Rejected != 0 || got.Duplicates != 5-len(tc.lines) || !slices.Equal(lines, tc.lines) {
				t.Fatalf("Parse() = %+v, %v; want %v", got, err, tc.lines)
			}
			if tc.code != "" {
				d := checkDiagnostic(t, got, 5, "id", tc.code)
				if !strings.Contains(d.Message, "第 2 行") {
					t.Errorf("expected earlier line in %+v", d)
				}
			}
		})
	}
}

func TestInvalidRowsRejectReplacement(t *testing.T) {
	s := testSpec()
	s.Fields[4].Required = true
	input := `{"ts":1,"id":"A","flow":0}
{"ts":2,"id":"B","flow":"oops"}

{"ts":3,"id":"C","flow":null}
{"ts":4,"id":"D"}
{"ts":5,"id":"E","flow":10}`
	got, err := Parse([]byte(input), s)
	if err == nil || !strings.Contains(err.Error(), "第 2 行") || !strings.Contains(err.Error(), "flow") || got.Rejected != 3 || len(got.Events) != 2 || got.Events[1].Line != 6 {
		t.Fatalf("Parse() = %+v, %v", got, err)
	}
	checkDiagnostic(t, got, 2, "flow", "invalid_type")
	checkDiagnostic(t, got, 4, "flow", "empty_required")
	checkDiagnostic(t, got, 5, "flow", "missing_required")
}

func TestFileErrors(t *testing.T) {
	for _, tc := range []struct {
		input       string
		line        int
		field, code string
	}{
		{" \n", 1, "文件", "empty_file"},
		{"ts,id\n", 1, "文件", "empty_file"},
		{"\n\nts,id\n", 3, "文件", "empty_file"},
		{"\n\n", 1, "文件", "empty_file"},
		{"ts,id,flow\n1,A,0x2p1", 2, "flow", "invalid_type"},
		{"ts,id,flow\n1,A,1_0", 2, "flow", "invalid_type"},
		{`{"ts":"1","id":"x"}`, 1, "ts", "invalid_time"},
		{"\nts,x\n0,A", 2, "id", "missing_column"},
		{"ts,id, id\n0,A,A", 1, "id", "duplicate_column"},
		{"ts,id\n1,A,X", 2, "记录", "invalid_csv"},
		{"ts,id\n1,\"A", 2, "记录", "invalid_csv"},
		{"ts,id\n1,   ", 2, "id", "empty_required"},
		{"ts,id\ninvalid,A", 2, "ts", "invalid_time"},
		{"ts,id,flow\n1,A,NaN", 2, "flow", "invalid_type"},
		{"ts,id,flow\n1,A,Inf", 2, "flow", "invalid_type"},
		{"ts,id,active\n1,A,x", 2, "active", "invalid_type"},
		{`{"ts":1,"id":"x","id":"y"}`, 1, "id", "duplicate_key"},
		{`{"ts":1,"id":"x"}{}`, 1, "记录", "invalid_json"},
		{`{"ts":1,`, 1, "记录", "invalid_json"},
		{`[{"ts":1}]`, 1, "记录", "invalid_json"},
		{`{"ts":1,"id":123}`, 1, "id", "invalid_type"},
		{`{"ts":1,"id":"A","active":0}`, 1, "active", "invalid_type"},
		{`{"ts":1,"id":"A","flow":"1.2"}`, 1, "flow", "invalid_type"},
		{`{"ts":1,"id":"A","state":[]}`, 1, "state", "invalid_type"},
		{`{"ts":1,"id":"A","flow":1e309}`, 1, "flow", "invalid_type"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := Parse([]byte(tc.input), testSpec())
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("第 %d 行", tc.line)) || !strings.Contains(err.Error(), tc.field) || len(got.Events) != 0 {
				t.Fatalf("Parse() = %+v, %v", got, err)
			}
			checkDiagnostic(t, got, tc.line, tc.field, tc.code)
		})
	}
}

func TestParseRequiresReplay(t *testing.T) {
	s := testSpec()
	s.Replay = nil
	if _, err := Parse([]byte("ts,id\n1,A"), s); err == nil || !strings.Contains(err.Error(), "replay") {
		t.Fatalf("expected missing replay error, got %v", err)
	}
}

func checkDiagnostic(t *testing.T, r Result, line int, field, code string) Diagnostic {
	t.Helper()
	for _, d := range r.Diagnostics {
		if d.Line == line && d.Field == field && d.Code == code && d.Message != "" {
			return d
		}
	}
	t.Fatalf("missing diagnostic (%d,%s,%s) in %+v", line, field, code, r.Diagnostics)
	return Diagnostic{}
}
