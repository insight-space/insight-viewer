package dataspec

import (
	"testing"
	"time"
)

func TestParseTime(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		format, raw string
		want        int64
	}{
		{"unix_s", "0", 0},
		{"unix_s", "-0.001", -1},
		{"unix_s", "1.1", 1100},
		{"unix_s", "1.01", 1010},
		{"unix_s", "1.001", 1001},
		{"unix_s", "1800000000.123", 1800000000123},
		{"unix_s", "-62135596800", -62135596800000},
		{"unix_ms", "253402300799999", 253402300799999},
		{"unix_ms", "123", 123},
		{"local", "1970-01-01 08:00:00.321", 321},
		{"local", "1970-01-01T08:00:00", 0},
		{"rfc3339", "1970-01-01T08:00:00.012+08:00", 12},
		{"rfc3339", "1970-01-01T00:00:00Z", 0},
	} {
		got, err := parseTime(tc.raw, tc.format, location)
		if err != nil || got != tc.want {
			t.Errorf("%s(%q) = %d, %v; want %d", tc.format, tc.raw, got, err, tc.want)
		}
	}
}

func TestInvalidTime(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for format, cases := range map[string][]string{
		"unix_s":  {"NaN", "Inf", "1.0001", "1.", "0.-1", "-.5", "9223372036854776", "-9223372036854776", "253402300800"},
		"unix_ms": {"1.2", "-62135596800001", "253402300800000", "9223372036854775808", "-9223372036854775809"},
		"local":   {"2025-03-09 02:15:00", "2025-02-29 15:30:15", "1970-01-01T08:00:00Z"},
		"rfc3339": {"1970-01-01T08:00:00", "1970-01-01T08:00:00+24:00", "1970-01-01T08:00:00+01:60", "0001-01-01T00:00:00+08:00"},
	} {
		for _, s := range cases {
			if got, err := parseTime(s, format, location); err == nil {
				t.Errorf("%s(%q) = %d, want error", format, s, got)
			}
		}
	}
}
