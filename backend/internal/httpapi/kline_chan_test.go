package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"easy-stock/backend/internal/foundation"
	gochan "gochan"
)

type chanStubKLine struct {
	bars []foundation.KLine
	err  error
}

func (s chanStubKLine) KLine(context.Context, string, string, int) ([]foundation.KLine, error) {
	return s.bars, s.err
}

var chanBase = time.Date(2024, 1, 2, 15, 0, 0, 0, time.FixedZone("CST", 8*3600))

// chanWave 生成有涨有跌的锯齿波 K 线：约 60 根一个大波段、13 根一个小波段，足够分出笔、段和笔中枢。
func chanWave(n int) []foundation.KLine {
	bars := make([]foundation.KLine, n)
	for i := range bars {
		price := 100 + 12*math.Sin(float64(i)/9.5) + 5*math.Sin(float64(i)/2.1+0.7) + 2*math.Sin(float64(i)*0.9)
		bars[i] = foundation.KLine{Symbol: "600519.SH", Time: chanBase.AddDate(0, 0, i), Open: price - 0.4, High: price + 0.8, Low: price - 1.2, Close: price, Volume: 1000, Amount: 10000}
	}
	return bars
}

func chanGet(t *testing.T, server *Server, target string) (int, chanStructure, string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	server.klineChan(recorder, klineRequest(target))
	var payload struct {
		Data chanStructure
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &payload)
	return recorder.Code, payload.Data, recorder.Body.String()
}

func chanCount(s chanStructure) string {
	return "strokes=" + itoa(len(s.Strokes)) + " segments=" + itoa(len(s.Segments))
}

func itoa(n int) string { return string(rune('0' + n%10)) }

func TestChanStructureAnchorsEveryPointToItsBar(t *testing.T) {
	server := &Server{marketKLine: chanStubKLine{bars: chanWave(420)}}
	status, s, body := chanGet(t, server, "/api/v1/quotes/kline/chan?symbol=600519.SH&period=day&limit=420")
	if status != http.StatusOK {
		t.Fatalf("status=%d body=%s", status, body)
	}
	if s.Bars != 420 || len(s.Strokes) == 0 || len(s.Segments) == 0 || len(s.Levels["bi"].Signals) == 0 || len(s.Levels["bi"].Pivots) == 0 {
		t.Fatalf("结构不完整：bars=%d strokes=%d segments=%d bi.pivots=%d bi.signals=%d", s.Bars, len(s.Strokes), len(s.Segments), len(s.Levels["bi"].Pivots), len(s.Levels["bi"].Signals))
	}
	check := func(what string, index int, when time.Time) {
		t.Helper()
		if index < 0 || index >= s.Bars {
			t.Errorf("%s index=%d 超出 K 线范围", what, index)
		}
		if when.IsZero() {
			t.Errorf("%s index=%d 没有回填时间", what, index)
		}
		if !when.Equal(chanBase.AddDate(0, 0, index)) {
			t.Errorf("%s index=%d 的时间应为对应 K 线的时间，实际 %v", what, index, when)
		}
	}
	for i, stroke := range s.Strokes {
		check("笔起点", stroke.From.Index, stroke.From.Time)
		check("笔终点", stroke.To.Index, stroke.To.Time)
		if stroke.From.Index >= stroke.To.Index {
			t.Errorf("笔 %d→%d 起点应在终点之前", stroke.From.Index, stroke.To.Index)
		}
		if stroke.Up != (stroke.To.Value > stroke.From.Value) {
			t.Errorf("笔 %d→%d 方向与价格不一致", stroke.From.Index, stroke.To.Index)
		}
		// 笔和笔必须首尾相接：上一笔的终点就是下一笔的起点。
		// 分笔器的 EndIndex 是扫描位置而不是极值，直接拿它当终点会让相邻两根笔在时间上交叉。
		if i+1 < len(s.Strokes) {
			next := s.Strokes[i+1]
			if stroke.To.Index != next.From.Index || stroke.To.Value != next.From.Value {
				t.Errorf("笔 %d 的终点（%d, %.2f）与笔 %d 的起点（%d, %.2f）没有接上", i, stroke.To.Index, stroke.To.Value, i+1, next.From.Index, next.From.Value)
			}
			if stroke.Up == next.Up {
				t.Errorf("相邻的笔 %d 和 %d 方向应交替，实际都是向上=%v", i, i+1, stroke.Up)
			}
		}
	}
	for _, segment := range s.Segments {
		check("线段起点", segment.From.Index, segment.From.Time)
		check("线段终点", segment.To.Index, segment.To.Time)
	}
	for name, level := range s.Levels {
		for _, pivot := range level.Pivots {
			check(name+" 中枢起点", pivot.From.Index, pivot.From.Time)
			check(name+" 中枢终点", pivot.To.Index, pivot.To.Time)
			if pivot.High < pivot.Low {
				t.Errorf("%s 中枢 ZG %.2f 低于 ZD %.2f", name, pivot.High, pivot.Low)
			}
		}
		for _, signal := range level.Signals {
			check(name+" 买卖点", signal.Index, signal.Time)
			if signal.Value == 0 || signal.Edge == 0 {
				t.Errorf("%s 买卖点 index=%d 没有回填价格或方向", name, signal.Index)
			}
			if signal.Label == "" {
				t.Errorf("%s 买卖点 index=%d kind=%d 没有名称", name, signal.Index, signal.Kind)
			}
		}
	}
}

// 三个级别的中枢与买卖点总是全部返回；趋势背驰只挂在所请求的级别上。
func TestChanBeichiOnlyOnRequestedLevel(t *testing.T) {
	server := &Server{marketKLine: chanStubKLine{bars: chanWave(420)}}
	for _, mode := range []string{"bi", "duan", "trend"} {
		status, s, body := chanGet(t, server, "/api/v1/quotes/kline/chan?symbol=600519.SH&period=day&limit=420&mode="+mode)
		if status != http.StatusOK {
			t.Fatalf("mode=%s status=%d body=%s", mode, status, body)
		}
		for _, name := range []string{"bi", "duan", "trend"} {
			level, ok := s.Levels[name]
			if !ok {
				t.Fatalf("mode=%s 缺少 %s 级别", mode, name)
			}
			if level.Pivots == nil || level.Signals == nil || level.Beichi == nil {
				t.Fatalf("mode=%s %s 级别的数组应为空而不是 null", mode, name)
			}
			if name != mode && len(level.Beichi) != 0 {
				t.Errorf("mode=%s 却在 %s 级别返回了背驰", mode, name)
			}
		}
		for _, b := range s.Levels[mode].Beichi {
			if b.Index < 0 || b.Index >= s.Bars || b.Time.IsZero() || b.Ref.Time.IsZero() {
				t.Errorf("mode=%s 背驰 index=%d ref=%d 没有落到 K 线上", mode, b.Index, b.Ref.Index)
			}
			if b.Ratio <= 0 || b.Ratio >= 1 {
				t.Errorf("mode=%s 背驰 index=%d 比值 %.2f 应在 (0,1) 内", mode, b.Index, b.Ratio)
			}
		}
	}
}

func TestChanRejectsUnknownMode(t *testing.T) {
	server := &Server{marketKLine: chanStubKLine{bars: chanWave(60)}}
	status, _, body := chanGet(t, server, "/api/v1/quotes/kline/chan?symbol=600519.SH&mode=xyz")
	if status != http.StatusBadRequest || !contains(body, "缠论级别") {
		t.Fatalf("status=%d body=%s", status, body)
	}
}

func TestChanPropagatesQuotationError(t *testing.T) {
	server := &Server{marketKLine: chanStubKLine{err: errors.New("行情源不可用")}}
	status, _, body := chanGet(t, server, "/api/v1/quotes/kline/chan?symbol=600519.SH")
	if status != http.StatusBadGateway || !contains(body, "行情源不可用") {
		t.Fatalf("status=%d body=%s", status, body)
	}
}

func TestChanSignalLabels(t *testing.T) {
	cases := map[int]string{1: "1b", -1: "1s", 2: "2b", -2: "2s", 3: "3b", -3: "3s", 22: "2lb", -22: "2ls", 23: "2/3b", -23: "2/3s", 99: ""}
	for kind, want := range cases {
		if got := chanSignalLabel(kind); got != want {
			t.Errorf("chanSignalLabel(%d)=%q，期望 %q", kind, got, want)
		}
	}
	if mode, ok := chanModeFrom("DUAN"); !ok || mode != gochan.PivotModeDUAN {
		t.Errorf("chanModeFrom 应不区分大小写，实际 %v %v", mode, ok)
	}
	if _, ok := chanModeFrom("nope"); ok {
		t.Error("chanModeFrom 不应接受未知级别")
	}
	for _, kind := range []string{"", "duan", "segment"} {
		if mode, ok := chanModeFrom(kind); !ok || mode != gochan.PivotModeDUAN {
			t.Errorf("chanModeFrom(%q) 应为缺省的段中枢，实际 %v %v", kind, mode, ok)
		}
	}
}

// 不传 mode 等价于显式 mode=duan：整个结构与显式请求逐字段相同，
// 这样不依赖具体数据在段级别上碰巧有没有背驰。
func TestChanDefaultsToDuanLevel(t *testing.T) {
	server := &Server{marketKLine: chanStubKLine{bars: chanWave(420)}}
	_, implicit, body := chanGet(t, server, "/api/v1/quotes/kline/chan?symbol=600519.SH&period=day&limit=420")
	status, explicit, _ := chanGet(t, server, "/api/v1/quotes/kline/chan?symbol=600519.SH&period=day&limit=420&mode=duan")
	if status != http.StatusOK {
		t.Fatalf("status=%d body=%s", status, body)
	}
	left, _ := json.Marshal(implicit)
	right, _ := json.Marshal(explicit)
	if string(left) != string(right) {
		t.Errorf("不传 mode 的结果应与 mode=duan 相同\n got %s\nwant %s", left, right)
	}
	// 再和一个确实不同的级别对照，确认比较本身有区分力。
	_, other, _ := chanGet(t, server, "/api/v1/quotes/kline/chan?symbol=600519.SH&period=day&limit=420&mode=bi")
	third, _ := json.Marshal(other)
	if string(third) == string(right) {
		t.Error("mode=bi 与 mode=duan 的结果不应相同，否则上面的相等断言没有区分力")
	}
}

func contains(text, part string) bool {
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
