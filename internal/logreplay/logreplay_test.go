package logreplay

import (
	"fmt"
	"math"
	"reflect"
	"testing"
	"testing/synctest"
	"time"
)

func TestParseCSV(t *testing.T) {
	csv := `created_at,query_no,channel_code,product_code,query_type,cache_hit,status,response_time,amount,customer_id
2026-12-16 09:00:05,Q1,XUNFENG,TRACK_QUERY,REALTIME,NO,SUCCESS,3200,8.5,3
2026-12-16 09:00:11,Q2,LANJING,ROUTE_PLAN,CACHE,YES,SUCCESS,120,1.2,5
2026-12-16 09:00:20,Q3,FEIYU,ETA_PREDICT,REALTIME,NO,FAILED,4800,0,1
bad row
2026-12-16 09:00:33,Q4,SELF,SIGN_PROOF,REALTIME,YES,TIMEOUT,8000,0,2`
	events, skipped, err := Parse([]byte(csv))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	if skipped != 1 {
		t.Fatalf("跳过行 %d != 1", skipped)
	}
	if len(events) != 4 {
		t.Fatalf("事件数 %d != 4", len(events))
	}
	want := time.Date(2026, 12, 16, 9, 0, 5, 0, time.Local).Unix()
	if events[0].Time != want {
		t.Fatalf("首事件时间 %d != %d", events[0].Time, want)
	}
	if !events[1].CacheHit || events[0].CacheHit {
		t.Fatalf("缓存命中解析错误: %+v / %+v", events[0], events[1])
	}
	if events[3].Status != "TIMEOUT" || events[3].Channel != "SELF" {
		t.Fatalf("状态/渠道解析错误: %+v", events[3])
	}
}

func TestParseCSVChineseHeader(t *testing.T) {
	csv := "查询时间,查询编号,渠道,产品,状态,耗时,扣费金额,客户\n2026-12-16 10:00:00,Q9,QIANLI,TRACK_QUERY,SUCCESS,2100,6.5,7\n"
	events, _, err := Parse([]byte(csv))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	if len(events) != 1 || events[0].Channel != "QIANLI" || events[0].ResponseTime != 2100 || events[0].Amount != 6.5 {
		t.Fatalf("中文表头解析错误: %+v", events[0])
	}
}

func TestParseTSV(t *testing.T) {
	// mysql --batch 导出格式（制表符分隔）
	tsv := "time\tquery_no\tchannel\tstatus\tresponse_time\tamount\tcustomer_id\n" +
		"2026-12-16 09:00:05\tQ1\tXUNFENG\tSUCCESS\t2200\t7.5\t3\n" +
		"2026-12-16 09:00:11\tQ2\tFEIYU\tSUCCESS\t95\t1.0\t4\n"
	events, _, err := Parse([]byte(tsv))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	if len(events) != 2 || events[0].Channel != "XUNFENG" || events[1].ResponseTime != 95 {
		t.Fatalf("TSV 解析错误: %+v", events)
	}
}

func TestParseTextLog(t *testing.T) {
	log := `2026-12-16T00:14:27.574+08:00 [INFO] {999c63807479f11821523669fe4b1bea} [LOG] POST /open/query
2026-12-16T00:14:27.585+08:00 [INFO] {999c63807479f11821523669fe4b1bea} 定价策略: model=COST_PLUS, source=customer_product, price=1.00
2026-12-16T00:14:27.592+08:00 [DEBU] {999c63807479f11821523669fe4b1bea} [XunfengAdapter] 加密前的请求参数: {"waybill":"WB2026121600001"}
2026-12-16T00:14:28.071+08:00 [DEBU] {999c63807479f11821523669fe4b1bea} [XunfengAdapter] 响应状态码: 200
2026-12-16T00:14:28.077+08:00 [INFO] {999c63807479f11821523669fe4b1bea} 查询完成: queryNo=Q20261216001427000001, product=ETA_PREDICT, customerId=8, waybillNo=WB2026121600001, cacheHit=false, queryType=FRESH, amount=0.08, responseTime=492ms
2026-12-16T00:14:25.591+08:00 [INFO] {6a817a097479f11820523669469ca38f} 查询完成: queryNo=Q20261216001425000002, product=TRACK_QUERY, customerId=8, waybillNo=WB2026121600002, cacheHit=true, queryType=CACHE, amount=0.00, responseTime=3ms
2026-12-16T08:30:55.067+08:00 [ERRO] {db02a9df8b94f118325e3669c6acada7} 查询失败退款: customerId=1, amount=0.10, queryNo=Q20261216083054000003, reason=2-单号格式不正确[5005]
2026-12-16T09:00:00.000+08:00 [DEBU] {abc} [SelfapiAdapter] 加密前的请求参数: x
2026-12-16T09:00:01.000+08:00 [INFO] {abc} 查询完成: queryNo=Q9, product=LABEL_PRINT, customerId=2, waybillNo=WB9, cacheHit=false, queryType=FRESH, amount=0.01, responseTime=1.5s
2026-12-16T10:00:00.000+08:00 [INFO] {bad} 查询完成: 无效行无kv
`
	events, skipped, err := Parse([]byte(log))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	if skipped != 1 || len(events) != 4 {
		t.Fatalf("事件 %d / 跳过 %d != 4/1", len(events), skipped)
	}
	// 时间升序：00:14:25 缓存命中（无渠道）在前
	if events[0].QueryNo != "Q20261216001425000002" || !events[0].CacheHit || events[0].ResponseTime != 3 {
		t.Fatalf("缓存命中事件解析错误: %+v", events[0])
	}
	if events[0].Channel != "" {
		t.Fatalf("缓存命中不应带渠道: %+v", events[0])
	}
	// 次序：迅风实时查询（渠道聚合 + responseTime 492ms）
	ev := events[1]
	if ev.QueryNo != "Q20261216001427000001" || ev.Channel != "XUNFENG" || ev.ResponseTime != 492 || ev.Status != "SUCCESS" {
		t.Fatalf("迅风事件解析错误: %+v", ev)
	}
	// 失败退款事件
	ev = events[2]
	if ev.Status != "FAILED" || ev.QueryNo != "Q20261216083054000003" || ev.Amount != 0.10 || ev.CustomerID != 1 {
		t.Fatalf("失败事件解析错误: %+v", ev)
	}
	// SelfapiAdapter → SELF + 1.5s → 1500ms
	ev = events[3]
	if ev.Channel != "SELF" || ev.ResponseTime != 1500 {
		t.Fatalf("自营事件解析错误: %+v", ev)
	}
}

func TestParseJSONL(t *testing.T) {
	jsonl := `{"time":"2026-12-16T09:00:05","queryNo":"Q1","channel":"xunfeng","status":"SUCCESS","responseTime":1500,"amount":5.5,"customerId":2}
{"time":1797387660,"channel":"SELF","cacheHit":true,"status":"SUCCESS","responseTime":90,"amount":0.8}
broken
{"time":"","channel":"FEIYU"}`
	events, skipped, err := Parse([]byte(jsonl))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	if skipped != 2 {
		t.Fatalf("跳过行 %d != 2", skipped)
	}
	if len(events) != 2 {
		t.Fatalf("事件数 %d != 2", len(events))
	}
	if events[0].Channel != "XUNFENG" {
		t.Fatalf("渠道大写归一失败: %q", events[0].Channel)
	}
	if !events[1].CacheHit {
		t.Fatal("JSONL cacheHit=true 解析失败")
	}
}

// advance/seek/结束 逻辑：不启动 goroutine，直接驱动状态机。
func TestPlaybackAdvance(t *testing.T) {
	s := NewService(func(string, any) {}, func(string) (string, error) { return "", nil })
	var emitted []TickPayload
	s.emit = func(name string, data any) {
		if p, ok := data.(TickPayload); ok {
			emitted = append(emitted, p)
		}
	}
	if _, err := s.DemoFeed(); err != nil {
		t.Fatal(err)
	}
	st := s.GetState()
	if st.Total < 2000 || st.Playing {
		t.Fatalf("DemoFeed 状态异常: %+v", st)
	}
	// 不经 Start/goroutine，直接驱动状态机：3000 倍速下 8h = 28800s 需 96 拍
	s.SetSpeed(3000)
	s.mu.Lock()
	s.playing = true
	s.mu.Unlock()
	for i := 0; i < 200; i++ {
		p := s.advance()
		if p == nil {
			t.Fatal("playing 状态下 advance 不应返回 nil")
		}
		if p.Done {
			if p.Index != p.Total || p.Playing {
				t.Fatalf("结束状态异常: %+v", p)
			}
			return
		}
	}
	t.Fatal("3000 倍速 200 拍未结束")
}

// 《企业离线交付验收手册》§2 样例 A，六条记录跨两个自然分钟。
const sampleStart = 1800000000

func sampleReplay(t *testing.T) *Service {
	t.Helper()
	const data = `{"time":1800000000,"queryNo":"Q1","channel":"XUNFENG","product":"TRACK_QUERY","cacheHit":false,"status":"SUCCESS","responseTime":1600,"amount":1.25,"customerId":1}
{"time":1800000001,"queryNo":"Q2","channel":"XUNFENG","product":"TRACK_QUERY","cacheHit":true,"status":"SUCCESS","responseTime":80,"amount":0.25,"customerId":2}
{"time":1800000002,"queryNo":"Q3","channel":"FEIYU","product":"TRACK_QUERY","cacheHit":false,"status":"FAILED","responseTime":1200,"amount":0,"customerId":1}
{"time":1800000003,"queryNo":"Q4","channel":"SELF","product":"TRACK_QUERY","cacheHit":false,"status":"TIMEOUT","responseTime":4000,"amount":0,"customerId":1}
{"time":1800000060,"queryNo":"Q5","channel":"QIANLI","product":"TRACK_QUERY","cacheHit":false,"status":"PENDING","responseTime":0,"amount":0,"customerId":2}
{"time":1800000061,"queryNo":"Q6","channel":"LANJING","product":"TRACK_QUERY","cacheHit":true,"status":"SUCCESS","responseTime":200,"amount":2.50,"customerId":2}`
	events, skipped, err := Parse([]byte(data))
	if err != nil || skipped != 0 || len(events) != 6 {
		t.Fatalf("样例 A 解析异常: %v，跳过 %d 行，解析 %d 行", err, skipped, len(events))
	}
	s := NewService(func(string, any) {}, nil)
	s.setFeed(events, 0, "sample-A")
	return s
}

func TestSampleTime(t *testing.T) {
	for _, tc := range []struct {
		speed   float64
		ticks   int
		seconds int64
		index   int
		cents   int64
	}{
		{1, 30, 3, 4, 150},
		{1, 610, 61, 6, 400},
		{300, 3, 61, 6, 400},
		{maxSpeed, 1, 61, 6, 400},
	} {
		t.Run(fmt.Sprintf("%gx_%d", tc.speed, tc.ticks), func(t *testing.T) {
			s := sampleReplay(t)
			s.SetSpeed(tc.speed)
			s.playing = true
			var p *TickPayload
			for range tc.ticks {
				p = s.advance()
				if p == nil {
					t.Fatal("提前结束")
				}
			}
			st := s.GetState()
			if p.VirtualTime != sampleStart+tc.seconds || p.Index != tc.index || p.Done != (tc.index == 6) ||
				st.VirtualTime != p.VirtualTime || st.Index != p.Index || st.Playing != p.Playing || st.Done != p.Done ||
				st.Generation != p.Generation {
				t.Fatalf("预期 +%ds %d 条，末拍 +%ds %d 条，状态 +%ds %d 条", tc.seconds, tc.index,
					p.VirtualTime-sampleStart, p.Index, st.VirtualTime-sampleStart, st.Index)
			}
			if st.Stats == nil || st.Stats.Total != tc.index || st.Stats.AmountCents != tc.cents {
				t.Fatalf("预期 %d 条 %d 分，实际 %+v", tc.index, tc.cents, st.Stats)
			}
			if tc.index == 6 && (st.Stats.Success != 3 || st.Stats.Fail != 2 || st.Stats.Pending != 1 ||
				st.Stats.Cache != 2 || !reflect.DeepEqual(st.Stats.Minutes, []MinuteCount{{30000000, 4}, {30000001, 2}})) {
				t.Fatalf("样例 A 末尾累计统计异常: %+v", st.Stats)
			}
		})
	}
}

func TestSeekResumeAndRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := sampleReplay(t)
		defer s.Unload()
		s.SetSpeed(1)
		start := func() State {
			t.Helper()
			st, err := s.Start()
			if err != nil || !st.Playing || st.Stats == nil || st.Stats.Total != st.Index {
				t.Fatalf("开始回放状态异常: %+v，错误 %v", st, err)
			}
			synctest.Wait()
			return st
		}
		step := func(d time.Duration) {
			time.Sleep(d)
			synctest.Wait()
		}
		initial := start()
		step(1500 * time.Millisecond)
		paused := s.Pause()
		step(time.Second)
		if paused.Playing || paused.Index != 2 || paused.Generation <= initial.Generation || !reflect.DeepEqual(paused, s.GetState()) {
			t.Fatalf("暂停未保留快照: %+v", paused)
		}
		resumed := start()
		if resumed.Index != paused.Index || resumed.Generation <= paused.Generation || !reflect.DeepEqual(resumed.Stats, paused.Stats) {
			t.Fatalf("继续回放丢失进度: %+v", resumed)
		}
		step(1500 * time.Millisecond)
		if st := s.GetState(); st.Index != 4 || st.VirtualTime != sampleStart+3 || st.Stats.AmountCents != 150 {
			t.Fatalf("继续回放应到第 3 秒: %+v", st)
		}
		generation := resumed.Generation
		for _, tc := range []struct {
			seconds int64
			index   int
			cents   int64
		}{{60, 5, 150}, {3, 4, 150}, {0, 1, 125}, {61, 6, 400}} {
			st := s.Seek(float64(tc.seconds) / 61)
			step(time.Second)
			if st.Playing || st.Done != (tc.index == 6) || st.Generation <= generation || st.Index != tc.index || st.VirtualTime != sampleStart+tc.seconds ||
				st.Stats.Total != tc.index || st.Stats.AmountCents != tc.cents || !reflect.DeepEqual(st, s.GetState()) {
				t.Fatalf("跳转至第 %d 秒的快照异常: %+v", tc.seconds, st)
			}
			generation = st.Generation
		}
		if st := start(); st.Generation <= generation || st.Done || st.Index != 0 || st.VirtualTime != sampleStart || st.Stats.Total != 0 || st.Stats.AmountCents != 0 {
			t.Fatalf("从末尾重播应清空统计: %+v", st)
		}
		step(tickInterval)
		if st := s.GetState(); st.Index != 1 || st.Stats.AmountCents != 125 {
			t.Fatalf("重播首拍应仅含 Q1: %+v", st)
		}
	})
}

func TestStoppedTickerCannotAdvanceNewPlayback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := sampleReplay(t)
		defer s.Unload()
		// 阻塞推送使时钟和停止信号同时就绪，反复切换以覆盖 select 的两条路径。
		for i := range 32 {
			s.Seek(0)
			s.SetSpeed(10)
			first := make(chan TickPayload)
			release := make(chan struct{})
			emitted := 0
			s.emit = func(_ string, data any) {
				emitted++
				if emitted == 1 {
					first <- data.(TickPayload)
					<-release
				}
			}
			st, err := s.Start()
			if err != nil {
				t.Fatal(err)
			}
			p := <-first
			time.Sleep(tickInterval)
			var stopped State
			if i%2 == 0 {
				stopped = s.Pause()
			} else {
				if _, err := s.DemoFeed(); err != nil {
					close(release)
					t.Fatal(err)
				}
				stopped = s.GetState()
			}
			resumed, err := s.Start()
			close(release)
			synctest.Wait()
			if err != nil || p.Generation != st.Generation || stopped.Playing || stopped.Generation <= p.Generation || resumed.Generation <= stopped.Generation {
				t.Fatalf("播放段编号异常: %d → %d → %d，错误 %v", st.Generation, stopped.Generation, resumed.Generation, err)
			}
			if got := s.GetState(); emitted != 1 || !reflect.DeepEqual(got, resumed) {
				t.Fatalf("旧时钟在继续播放后又推进了一拍: 收到 %d 拍，游标 %d → %d", emitted, resumed.Index, got.Index)
			}
		}
		before := s.GetState()
		s.Unload()
		if st := s.GetState(); st.Generation <= before.Generation || st.Playing || st.Done || st.Feed != nil || st.Stats.Total != 0 {
			t.Fatalf("卸载后仍有回放状态: %+v", st)
		}
	})
}

func TestSameSecondLoop(t *testing.T) {
	s := NewService(nil, nil)
	s.setFeed([]LogEvent{{Time: sampleStart}, {Time: sampleStart}}, 0, "same-second")
	s.SetLoop(true)
	s.SetSpeed(maxSpeed)
	s.playing = true
	for i := range 3 {
		p := s.advance()
		if p == nil || p.Index != 2 || p.Stats.Total != 2 || p.VirtualTime != sampleStart ||
			p.Done || !p.Playing || p.Looped != (i != 0) {
			t.Fatalf("同秒记录第 %d 轮异常: %+v", i+1, p)
		}
	}
	if st := s.Seek(0); st.Playing || st.Index != 2 || st.Stats.Total != 2 {
		t.Fatalf("跳转到起点应包括全部同秒记录: %+v", st)
	}
}

func TestLoopReplay(t *testing.T) {
	s := sampleReplay(t)
	s.SetSpeed(300)
	if st := s.SetLoop(true); !st.Loop {
		t.Fatal("SetLoop 未生效")
	}
	s.playing = true
	generation := s.GetState().Generation
	for round := 1; round <= 3; round++ {
		first := 0
		for i, index := range []int{4, 5, 6} {
			p := s.advance()
			wantTime := sampleStart + []int64{30, 60, 61}[i]
			if p == nil || p.Index != index || p.VirtualTime != wantTime || !p.Playing || p.Done || p.Looped != (round > 1 && i == 0) {
				t.Fatalf("第 %d 轮第 %d 拍应到 %d 共 %d 条，实际 %+v", round, i+1, wantTime, index, p)
			}
			st := s.GetState()
			if st.Index != index || !st.Playing || st.Done || st.VirtualTime != p.VirtualTime || st.Generation != generation || p.Generation != generation {
				t.Fatalf("循环状态异常: %+v", st)
			}
			if !reflect.DeepEqual(p.Events, s.events[first:index]) || !reflect.DeepEqual(p.Stats, summarize(s.events[first:index])) ||
				!reflect.DeepEqual(*st.Stats, summarize(s.events[:index])) {
				t.Fatalf("第 %d 轮第 %d 拍的增量或累计统计异常: %+v / %+v", round, i+1, p.Stats, st.Stats)
			}
			first = index
		}
		generation++
	}
	s.SetLoop(false)
	if p := s.advance(); p == nil || !p.Done || p.Playing || p.Looped || p.Stats.Total != 0 {
		t.Fatalf("轮末关闭循环后应结束且不重复事件: %+v", p)
	}
}

func TestSeekAndSample(t *testing.T) {
	events := make([]LogEvent, 0, 100)
	base := int64(1000000)
	for i := 0; i < 100; i++ {
		events = append(events, LogEvent{Time: base + int64(i*10), QueryNo: fmt.Sprintf("Q%d", i)})
	}
	s := NewService(func(string, any) {}, nil)
	s.mu.Lock()
	s.setFeed(events, 0, "test")
	s.mu.Unlock()

	st := s.Seek(0.5)
	if st.Index != 50 {
		t.Fatalf("Seek(0.5) 后游标 %d != 50", st.Index)
	}
	// 一拍 600 倍速 = 60s 虚拟时间 → 覆盖 6 个事件
	s.SetSpeed(600)
	s.mu.Lock()
	s.playing = true
	s.mu.Unlock()
	p := s.advance()
	if p == nil || p.Index != 56 || len(p.Events) != 6 {
		t.Fatalf("advance 批次异常: %+v", p)
	}

	// 采样：构造超批量事件
	big := make([]LogEvent, maxBatch*2)
	for i := range big {
		big[i] = LogEvent{Time: base}
	}
	if got := sample(big, maxBatch); len(got) != maxBatch {
		t.Fatalf("采样数量 %d != %d", len(got), maxBatch)
	}
}

func TestBurstTotals(t *testing.T) {
	for _, n := range []int{299, 300, 301, 1000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			events := make([]LogEvent, n)
			for i := range events {
				events[i] = LogEvent{Time: 1800000000, QueryNo: fmt.Sprintf("Q%d", i), Status: "SUCCESS", Amount: 1}
			}
			s := NewService(nil, nil)
			s.setFeed(events, 0, "burst")
			s.playing = true
			p := s.advance()
			if p == nil {
				t.Fatal("未收到回放批次")
			}
			if !p.Done || p.Index != n || p.Total != n {
				t.Fatalf("回放进度异常: done=%v index=%d total=%d", p.Done, p.Index, p.Total)
			}
			if len(p.Events) != min(n, 300) {
				t.Fatalf("动画事件数 %d != %d", len(p.Events), min(n, 300))
			}
			got := p.Stats
			if got.Total != n || got.Success != n || got.Fail != 0 || got.Pending != 0 || got.AmountCents != int64(n)*100 {
				t.Fatalf("应统计 %d 条成功、%d 分，实际 %+v", n, n*100, got)
			}
		})
	}
}

func TestSuccessAmountCents(t *testing.T) {
	for _, tc := range []struct {
		amount float64
		want   int64
	}{
		{1.005, 101},
		{0.145, 15},
		{-1.005, -101},
		{-0.145, -15},
		{1.00499, 100},
		{-1.00499, -100},
		{0.125, 13},
		{0.29, 29},
		{2.5, 250},
		{1, 100},
		{math.NaN(), 0},
		{math.Inf(1), 0},
		{math.Inf(-1), 0},
	} {
		t.Run(fmt.Sprint(tc.amount), func(t *testing.T) {
			got := summarize([]LogEvent{{Status: "SUCCESS", Amount: tc.amount}})
			if got.Success != 1 || got.AmountCents != tc.want {
				t.Fatalf("%g 元应计 1 条成功、%d 分，实际 %+v", tc.amount, tc.want, got)
			}
		})
	}
}

func TestBurstStatsAcrossTicks(t *testing.T) {
	// 首拍跨分钟，最后 5 条未被采样，下一拍为空，末拍只有一条。
	const base = 1800000000
	events := make([]LogEvent, 1800)
	for i := range events {
		events[i] = LogEvent{Time: base - 1, QueryNo: fmt.Sprintf("Q%d", i), Status: "SUCCESS", Channel: "SELF", CustomerID: 1, Amount: 1}
	}
	events = append(events,
		LogEvent{Time: base, Status: "FAILED", Channel: "FEIYU", CustomerID: 2, Amount: 8},
		LogEvent{Time: base, Status: "TIMEOUT", Channel: "FEIYU", CustomerID: 2, Amount: 8},
		LogEvent{Time: base, Status: "PENDING", CustomerID: 1, Amount: 8},
		LogEvent{Time: base, Status: "SUCCESS", Channel: "SELF", CacheHit: true, CustomerID: 2, Amount: 0.125},
		LogEvent{Time: base, Status: "SUCCESS", CacheHit: true, CustomerID: 9007199254740993, Amount: 0.125},
		LogEvent{Time: base + 89, Status: "SUCCESS", Channel: "SELF", CustomerID: 1, Amount: 2.5},
	)
	s := NewService(nil, nil)
	s.setFeed(events, 0, "burst")
	s.SetSpeed(300) // 每拍 30 秒
	s.playing = true

	checkTick := func(index int, want BatchStats) {
		t.Helper()
		p := s.advance()
		if p == nil {
			t.Fatal("未收到回放批次")
		}
		if p.Index != index || p.Done != (index == len(events)) || len(p.Events) != min(want.Total, 300) {
			t.Fatalf("回放批次异常: index=%d done=%v events=%d", p.Index, p.Done, len(p.Events))
		}
		if !reflect.DeepEqual(p.Stats, want) {
			t.Fatalf("本拍统计 %+v，预期 %+v", p.Stats, want)
		}
	}
	first := BatchStats{
		Total: 1805, Success: 1802, Fail: 2, Pending: 1, Cache: 2, AmountCents: 180026,
		Channels:  map[string]int{"SELF": 1800, "FEIYU": 2, "__CACHE__": 2, "__UNKNOWN__": 1},
		Customers: map[string]int{"1": 1801, "2": 3, "9007199254740993": 1},
		Minutes:   []MinuteCount{{Minute: base/60 - 1, Count: 1800}, {Minute: base / 60, Count: 5}},
	}
	checkTick(1805, first)
	checkTick(1805, BatchStats{Channels: map[string]int{}, Customers: map[string]int{}, Minutes: []MinuteCount{}})
	checkTick(1806, BatchStats{
		Total: 1, Success: 1, AmountCents: 250,
		Channels:  map[string]int{"SELF": 1},
		Customers: map[string]int{"1": 1},
		Minutes:   []MinuteCount{{Minute: base/60 + 1, Count: 1}},
	})

	if st := s.Seek(0.5); st.Index != 1805 || !reflect.DeepEqual(st.Stats, &first) {
		t.Fatalf("跳转后应返回游标前的全量统计，游标 %d，实际 %+v", st.Index, st.Stats)
	}
	if st := s.GetState(); !reflect.DeepEqual(st.Stats, &first) {
		t.Fatalf("GetState 应与 Seek 返回相同的全量统计，实际 %+v", st.Stats)
	}
}

func TestPauseSeekKeepState(t *testing.T) {
	s := NewService(func(string, any) {}, nil)
	if _, err := s.DemoFeed(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(); err != nil {
		t.Fatal(err)
	}
	st := s.Seek(0.25)
	if st.Playing || st.Index == 0 || st.Index >= st.Total {
		t.Fatalf("Seek(0.25) 后游标异常: %+v", st)
	}
	paused := s.Pause()
	if paused.Playing || paused.Index != st.Index {
		t.Fatalf("Pause 应保留进度: %+v", paused)
	}
	resumed, err := s.Start()
	if err != nil || !resumed.Playing || resumed.Index != paused.Index {
		t.Fatalf("Start 应从暂停点继续: %+v", resumed)
	}
	s.Pause()
	if s.GetState().Playing {
		t.Fatal("Pause 失败")
	}
	s.Unload()
	if s.GetState().Total != 0 {
		t.Fatal("Unload 失败")
	}
}
