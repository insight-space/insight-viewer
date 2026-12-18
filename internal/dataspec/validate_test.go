package dataspec

import (
	"strings"
	"testing"
)

func testSpec() Spec {
	return Spec{
		Replay: &Replay{Mode: "state", TimeField: "ts", TimeFormat: "unix_s", BusinessKey: "id"},
		Fields: []Field{
			{Key: "ts", Type: "number"},
			{Key: "id", Type: "string"},
			{Key: "active", Type: "bool"},
			{Key: "state", Type: "enum", Values: []EnumValue{{Value: "RUN"}, {Value: "STOP"}}},
			{Key: "flow", Type: "number"},
		},
	}
}

func TestValidate(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Spec)
		want string
	}{
		{"old spec", func(s *Spec) { s.Replay = nil }, ""},
		{"state", func(s *Spec) { s.Replay.TimeZone = "Asia/Shanghai" }, ""},
		{"event without key", func(s *Spec) { s.Replay.Mode = "event"; s.Replay.BusinessKey = "" }, ""},
		{"enum key", func(s *Spec) { s.Replay.BusinessKey = "state" }, ""},
		{"empty", func(s *Spec) { s.Fields = nil }, "字段"},
		{"blank key", func(s *Spec) { s.Fields[0].Key = "  " }, "key"},
		{"duplicate key", func(s *Spec) { s.Fields[0].Key = "id" }, "id"},
		{"unknown type", func(s *Spec) { s.Fields[4].Type = "int" }, "flow"},
		{"empty enum list", func(s *Spec) { s.Fields[3].Values = nil }, "state"},
		{"blank enum", func(s *Spec) { s.Fields[3].Values[1].Value = "  " }, "state"},
		{"duplicate enum", func(s *Spec) { s.Fields[3].Values[1].Value = "RUN" }, "RUN"},
		{"bad mode", func(s *Spec) { s.Replay.Mode = "pulse" }, "mode"},
		{"missing time", func(s *Spec) { s.Replay.TimeField = "other" }, "timeField"},
		{"wrong time type", func(s *Spec) { s.Replay.TimeField = "active" }, "active"},
		{"wrong local time type", func(s *Spec) { s.Replay.TimeFormat = "local"; s.Replay.TimeZone = "UTC" }, "ts"},
		{"bad time format", func(s *Spec) { s.Replay.TimeFormat = "auto" }, "timeFormat"},
		{"undefined key", func(s *Spec) { s.Replay.BusinessKey = "other" }, "businessKey"},
		{"empty state key", func(s *Spec) { s.Replay.BusinessKey = "" }, "businessKey"},
		{"numeric key", func(s *Spec) { s.Replay.BusinessKey = "flow" }, "businessKey"},
		{"no local zone", func(s *Spec) { s.Fields[0].Type = "string"; s.Replay.TimeFormat = "local" }, "timeZone"},
		{"host zone", func(s *Spec) { s.Replay.TimeZone = "Local" }, "timeZone"},
		{"invalid zone", func(s *Spec) { s.Replay.TimeZone = "Bad/Zone" }, "timeZone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testSpec()
			tc.edit(&s)
			err := s.Validate()
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("Validate()=%v, want %q", err, tc.want)
			}
		})
	}
}
