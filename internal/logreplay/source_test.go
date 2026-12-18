package logreplay

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLegacyDoesNotTurnTelemetryIntoSuccess(t *testing.T) {
	s := NewService(nil, nil)
	if _, err := s.LoadFile("testdata/B-pump.csv"); err == nil {
		t.Fatal("泵站采样被当作成功查询")
	}
}

func replayService() *Service {
	return NewProjectService(nil, nil, func() string { return "testdata" })
}

func testSource(t *testing.T, data string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "回放.csv")
	if err := os.WriteFile(name, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestProjectFiles(t *testing.T) {
	s := replayService()
	list, err := s.ReplaySpecs()
	if err != nil || len(list) != 2 {
		t.Fatalf("规范列表 %+v, %v", list, err)
	}
	a, err := s.LoadSpecFile("testdata/A-logistics.jsonl", "logistics-query")
	if err != nil || a.Count != 6 || a.TimeZone != "Asia/Shanghai" {
		t.Fatalf("A %+v, %v", a, err)
	}
	if ev := s.Snapshot()[0]; ev.QueryNo != "Q1" || ev.BusinessKey != "Q1" || ev.Fields["cacheHit"] != false || ev.TimeMs != 1800000000000 || ev.Line != 1 {
		t.Fatalf("Q1 %+v", ev)
	}
	if st := s.Seek(1); st.Stats.AmountCents != 400 || st.Stats.Pending != 1 || st.Stats.Fail != 2 {
		t.Fatalf("样例 A 统计 %+v", st.Stats)
	}
	b, err := s.LoadSpecFile("testdata/B-pump.csv", "pump-state")
	if err != nil || b.Mode != "state" || b.Count != 6 || b.Source != "B-pump.csv" || b.SpecID != "pump-state" || b.EndTimeMs-b.StartTimeMs != 80000 {
		t.Fatalf("B %+v, %v", b, err)
	}
	snap := s.Snapshot()
	if ev := snap[0]; ev.BusinessKey != "P01" || ev.Fields["deviceId"] != "P01" || ev.Fields["flow"] != float64(12) || ev.Status != "" || ev.Line != 2 {
		t.Fatalf("P01 %+v", ev)
	}
	snap[0].Fields["flow"] = 99
	if s.Snapshot()[0].Fields["flow"] != float64(12) {
		t.Fatal("快照改动污染回放")
	}
	if st := s.Seek(0.25); st.Index != 4 || st.VirtualTimeMs != 1800000020000 || st.Current == nil || st.Current.BusinessKey != "P01" || st.Current.Fields["state"] != "ALARM" {
		t.Fatalf("B +20s %+v", st)
	}
}

func TestSpecFileRejectsBeforeReplacingFeed(t *testing.T) {
	s := replayService()
	if _, err := s.LoadSpecFile("testdata/B-pump.csv", "pump-state"); err != nil {
		t.Fatal(err)
	}
	before := s.Seek(0.5)
	for _, tc := range []struct{ id, body, reason string }{
		{"pump-state", "time,deviceId,state\n1,P01,RUN", "flow"},
		{"pump-state", "time,deviceId,state,flow\n1,P01,RUN,1\n2,P02,RUN,abc", "flow"},
		{"pump-state", "time,deviceId,state,flow\n1,P01,RUN,", "flow"},
		{"../pump-state", "time,deviceId,state,flow\n1,P01,RUN,0", "规范"},
	} {
		if _, err := s.LoadSpecFile(testSource(t, tc.body), tc.id); err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("缺少错误定位 %s: %v", tc.reason, err)
		}
		if !reflect.DeepEqual(s.GetState(), before) {
			t.Fatal("错误文件覆盖了旧数据")
		}
	}
}

func TestMillisClockAndQuality(t *testing.T) {
	s := replayService()
	path := testSource(t, "time\tdeviceId\tstate\tflow\n1800000000.999\tP01\tSTOP\t0\n1800000000.101\tP01\tRUN\t8\n1800000000.101\tP02\tSTOP\t0\n1800000000.101\tP01\tOTHER\t9\n1800000000.202\tP02\tRUN\t2\n")
	info, err := s.LoadSpecFile(path, "pump-state")
	if err != nil || info.Duplicates != 1 || len(info.Diagnostics) < 2 {
		t.Fatalf("诊断 %+v %v", info, err)
	}
	ev := s.Snapshot()
	if len(ev) != 4 || ev[0].BusinessKey != "P02" || ev[1].Line != 5 || ev[1].Quality["state"] != "unknown_enum" || ev[1].Fields["flow"] != float64(9) {
		t.Fatalf("稳定排序、后行覆盖或质量错误 %+v", ev)
	}
	s.SetSpeed(1)
	s.playing = true
	if p := s.advance(); p.VirtualTimeMs != 1800000000201 || p.Index != 2 || len(p.Events) != 2 || p.Done {
		t.Fatalf("提前派发 %+v", p)
	}
	if st := s.Seek(101.0 / 898); st.Index != 3 || st.VirtualTimeMs != 1800000000202 {
		t.Fatalf("跳转边界 %+v", st)
	}
	if st := s.Seek(0); st.Index != 2 {
		t.Fatalf("同毫秒首拍 %+v", st)
	}
}

func TestLegacyMillis(t *testing.T) {
	for _, data := range []string{
		"2026-12-16T09:00:00.901+08:00 [INFO] {a} 查询完成: queryNo=B\n2026-12-16T09:00:00.011+08:00 [INFO] {a} 查询完成: queryNo=A",
		"time,queryNo\n1800000000901,B\n1800000000011,A",
		"{\"time\":1800000000901,\"queryNo\":\"B\"}\n{\"time\":1800000000011,\"queryNo\":\"A\"}",
	} {
		ev, _, err := Parse([]byte(data))
		if err != nil || len(ev) != 2 || ev[0].QueryNo != "A" || ev[0].TimeMs%1000 != 11 || ev[1].TimeMs%1000 != 901 || ev[0].BusinessKey != "A" {
			t.Fatalf("旧日志毫秒 %+v %v", ev, err)
		}
	}
}

func TestCustomerNumber(t *testing.T) {
	s := replayService()
	data, err := os.ReadFile("testdata/A-logistics.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"1000000", "9007199254740993"} {
		body := strings.Replace(string(data), `"customerId":1`, `"customerId":`+id, 1)
		if _, err := s.LoadSpecFile(testSource(t, body), "logistics-query"); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(s.Snapshot()[0].CustomerID) != id {
			t.Fatal("客户编号精度丢失")
		}
	}
}

func TestPumpLoopClock(t *testing.T) {
	s := replayService()
	if _, err := s.LoadSpecFile("testdata/B-pump.csv", "pump-state"); err != nil {
		t.Fatal(err)
	}
	s.SetSpeed(300)
	s.SetLoop(true)
	s.playing = true
	for i, want := range []struct {
		seconds     int64
		index, line int
		looped      bool
	}{{30, 4, 5, false}, {60, 5, 6, false}, {80, 6, 7, false}, {30, 4, 5, true}} {
		p := s.advance()
		if p.VirtualTimeMs != 1800000000000+want.seconds*1000 || p.Index != want.index || p.Current == nil || p.Current.Line != want.line || p.Looped != want.looped {
			t.Fatalf("第 %d 拍时间、记录、轮次不一致 %+v", i+1, p)
		}
	}
}

func TestLegacyBOM(t *testing.T) {
	events, _, err := Parse([]byte("\ufeff\n\ntime,queryNo\n1800000000,A"))
	if err != nil || len(events) != 1 || events[0].QueryNo != "A" {
		t.Fatalf("BOM 文件读取失败 %v %v", events, err)
	}
	if _, _, err := Parse([]byte("\ufeff\n")); err == nil {
		t.Fatal("只有 BOM 的文件应拒绝")
	}
}

func TestCompatibilityProtectsVerifiedData(t *testing.T) {
	s := replayService()
	if _, err := s.LoadSpecFile("testdata/B-pump.csv", "pump-state"); err != nil {
		t.Fatal(err)
	}
	before := s.Seek(.25)
	for _, body := range []string{`{"time":1800000000,"deviceId":"P01","status":"RUN","flow":12}`, "time,queryNo,status\n1,,RUN"} {
		if _, err := s.LoadFile(testSource(t, body)); err == nil || !reflect.DeepEqual(s.GetState(), before) {
			t.Fatal("非云港记录取代原数据")
		}
	}
}

func TestLargeNumberDisplay(t *testing.T) {
	s := replayService()
	if _, err := s.LoadSpecFile(testSource(t, "time,deviceId,state,flow\n1,P01,RUN,9007199254740993"), "pump-state"); err != nil {
		t.Fatal(err)
	}
	st := s.Seek(1)
	if st.Current.Fields["flow"] != "9007199254740993" {
		t.Fatal("前端读数必须以十进制字符串保留不安全整数")
	}
	if _, ok := s.Snapshot()[0].Fields["flow"].(string); ok {
		t.Fatal("原始数值变为字符串")
	}
}
