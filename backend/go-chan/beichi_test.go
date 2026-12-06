// beichi_test.go — 背驰检测单元测试（纯新增模块，无 Rust 基线，手工构造场景验证）。
package gochan

import (
	"math"
	"testing"
)

func approxEq(a, b float32) bool {
	return math.Abs(float64(a-b)) <= 1e-4*(1+math.Abs(float64(b)))
}

// TestMacdHistSeriesHandComputed 手工推演值锁定 EMA 播种语义（SMA 种子 + DIF 暖机置 0）。
// close=[1,2,3,4,5], fast=2, slow=3, signal=2：
// emaF=[0,1.5,2.5,3.5,4.5] emaS=[0,0,2,3,4] dif(掩码 i<2)=[0,0,0.5,0.5,0.5]
// dea=[0,0,1/3,4/9,13/27] hist=dif-dea
func TestMacdHistSeriesHandComputed(t *testing.T) {
	close := []float32{1, 2, 3, 4, 5}
	hist := macdHistSeries(close, 2, 3, 2)
	want := []float32{0, 0, 0.1666667, 0.0555556, 0.0185185}
	for i, w := range want {
		if !approxEq(hist[i], w) {
			t.Fatalf("hist[%d] = %v, want %v (full: %v)", i, hist[i], w, hist)
		}
	}
}

func TestMacdHistSeriesConstant(t *testing.T) {
	close := make([]float32, 60)
	for i := range close {
		close[i] = 100
	}
	hist := macdHistSeries(close, 12, 26, 9)
	for i, h := range hist {
		if absF32(h) > 1e-5 {
			t.Fatalf("hist[%d] = %v, want ~0", i, h)
		}
	}
}

// beichiFixture 结构：k0 趋势下跌笔（大力度）→ k1/k2/k3 中枢内部 →
// k4 趋势下跌笔（创新低 + 力度衰竭）；中枢内 k3 相对 k1 新高 + 力度衰竭。
// 注意相邻笔共享边界 K 线（k0 终点 = k1 起点 = bar 9），面积含两端求和，
// 共享 bar 的 hist 单值计入两笔——与 pine calcMacdArea 的语义一致：
//
//	hist 实际值：bar0-8=-10, bar9=10（被后段覆盖）, bar10-18=10, bar19=5,
//	bar20-28=5, bar29=2, bar30-38=2, bar39=-4, bar40-49=-4
//	k0(0..9)=9×(-10)+10=-80→80  k1(9..19)=10+90+5=105
//	k3(29..39)=2+18-4=16         k4(39..49)=-4-40=-44→44
//
// 预期：1 个趋势底背驰（k0→k4，ratio 44/80=0.55）+
// 1 个盘整顶背驰（k1→k3，ratio 16/105≈0.152）。
func beichiFixture() (strokes []Stroke, pivots []Pivot, hist []float32) {
	strokes = []Stroke{
		SampleStroke(0, 110, 100, 10, false),  // k0 DOWN 0..9   终点价 100
		SampleStroke(9, 120, 100, 11, true),   // k1 UP 9..19    终点价 120
		SampleStroke(19, 120, 102, 11, false), // k2 DOWN 19..29
		SampleStroke(29, 125, 102, 11, true),  // k3 UP 29..39   终点价 125（>k1）
		SampleStroke(39, 125, 97, 11, false),  // k4 DOWN 39..49 终点价 97（<k0）
	}
	pivots = []Pivot{{
		Poles: []Pole{ // 覆盖起点 9..29 的三笔（k1/k2/k3）
			SimplePole(9, EdgePeak),
			SimplePole(19, EdgeTrough),
			SimplePole(29, EdgePeak),
		},
	}}
	hist = make([]float32, 50)
	for i := 0; i <= 9; i++ {
		hist[i] = -10
	}
	for i := 9; i <= 19; i++ {
		hist[i] = 10
	}
	for i := 19; i <= 29; i++ {
		hist[i] = 5 // k2（不参与比较）
	}
	for i := 29; i <= 39; i++ {
		hist[i] = 2
	}
	for i := 39; i <= 49; i++ {
		hist[i] = -4
	}
	return
}

func TestDetectTrendBeiChiSynthetic(t *testing.T) {
	strokes, pivots, hist := beichiFixture()
	got := detectTrendBeiChi(strokes, pivots, hist, DefaultAreaRatioThreshold, false)
	if len(got) != 1 {
		t.Fatalf("trend beichi count = %d, want 1: %+v", len(got), got)
	}
	s := got[0]
	if s.StrokeIdx != 4 || s.RefStrokeIdx != 0 || s.BarIndex != 49 || s.IsTop {
		t.Fatalf("unexpected signal: %+v", s)
	}
	if !approxEq(s.RefArea, 80) || !approxEq(s.CurrentArea, 44) || !approxEq(s.AreaRatio, 0.55) {
		t.Fatalf("unexpected areas: %+v", s)
	}
}

func TestDetectConsolidationBeiChiSynthetic(t *testing.T) {
	strokes, pivots, hist := beichiFixture()
	got := detectConsolidationBeiChi(strokes, pivots, hist, DefaultAreaRatioThreshold, false)
	if len(got) != 1 {
		t.Fatalf("consolidation beichi count = %d, want 1: %+v", len(got), got)
	}
	s := got[0]
	if s.StrokeIdx != 3 || s.RefStrokeIdx != 1 || s.BarIndex != 39 || !s.IsTop {
		t.Fatalf("unexpected signal: %+v", s)
	}
	if !approxEq(s.RefArea, 105) || !approxEq(s.CurrentArea, 16) || !approxEq(s.AreaRatio, 0.1523810) {
		t.Fatalf("unexpected areas: %+v", s)
	}
}

// TestDetectBeiChiThreshold 阈值收紧后两个信号都应被过滤
// （趋势 ratio 0.55 vs 阈值 0.3；盘整 ratio ≈0.152 vs 阈值 0.1）。
func TestDetectBeiChiThreshold(t *testing.T) {
	strokes, pivots, hist := beichiFixture()
	if got := detectTrendBeiChi(strokes, pivots, hist, 0.3, false); len(got) != 0 {
		t.Fatalf("threshold 0.3 should filter ratio 0.55, got %+v", got)
	}
	if got := detectConsolidationBeiChi(strokes, pivots, hist, 0.1, false); len(got) != 0 {
		t.Fatalf("threshold 0.1 should filter ratio 0.152, got %+v", got)
	}
}

// TestDetectTrendBeiChiNoPivot 无中枢时趋势背驰不产生（pine 同样提前返回）。
func TestDetectTrendBeiChiNoPivot(t *testing.T) {
	strokes, _, hist := beichiFixture()
	if got := detectTrendBeiChi(strokes, nil, hist, DefaultAreaRatioThreshold, false); len(got) != 0 {
		t.Fatalf("no pivot should yield no trend beichi, got %+v", got)
	}
}

// TestDetectBeiChiNoDivergence 力度不衰竭（面积相当）时不应有信号。
func TestDetectBeiChiNoDivergence(t *testing.T) {
	strokes, pivots, hist := beichiFixture()
	for i := 39; i <= 49; i++ {
		hist[i] = -10 // k4 面积与 k0 相当
	}
	if got := detectTrendBeiChi(strokes, pivots, hist, DefaultAreaRatioThreshold, false); len(got) != 0 {
		t.Fatalf("equal areas should yield no beichi, got %+v", got)
	}
}

// TestAnalyzeExposesStrokes Analyze 应透出 Strokes（含初始笔）。
func TestAnalyzeExposesStrokes(t *testing.T) {
	high := []float32{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	low := high
	res := Analyze(DefaultMode(PivotModeBI), high, low)
	if len(res.Strokes) == 0 {
		t.Fatalf("Analyze should expose strokes, got %+v", res.Strokes)
	}
}

// TestAnalyzeBeichiPipeline 全流水线结构自洽性：合成锯齿波上验证索引/方向/面积的
// 不变量。不断言具体信号数（数量取决于 Tracer/Forest 行为，由移植测试另行锁定）。
func TestAnalyzeBeichiPipeline(t *testing.T) {
	const n = 240
	high := make([]float32, n)
	low := make([]float32, n)
	closeP := make([]float32, n)
	price := float32(100)
	for leg := 0; leg < n/12; leg++ {
		amp := float32(8 + leg) // 幅度逐段递增，制造"价格更极端"
		step := amp / 12
		up := leg%2 == 0
		for k := 0; k < 12; k++ {
			i := leg*12 + k
			if up {
				price += step
			} else {
				price -= step
			}
			high[i] = price + 1
			low[i] = price - 1
			closeP[i] = price
		}
	}

	res := AnalyzeBeichi(DefaultMode(PivotModeBI), high, low, closeP, DefaultBeichiOptions())
	if len(res.Strokes) < 10 {
		t.Fatalf("expected >=10 done strokes on 20-leg zigzag, got %d", len(res.Strokes))
	}
	for i := range res.Strokes {
		if !res.Strokes[i].Done() {
			t.Fatalf("unfinished stroke leaked into result: %+v", res.Strokes[i])
		}
	}
	for _, s := range res.Trend {
		assertBeiChiInvariant(t, res, s)
	}
	for _, s := range res.Consolidation {
		assertBeiChiInvariant(t, res, s)
	}
}

func assertBeiChiInvariant(t *testing.T, res *BeichiResult, s BeiChiSignal) {
	t.Helper()
	if s.StrokeIdx < 0 || s.StrokeIdx >= len(res.Strokes) || s.RefStrokeIdx < 0 || s.RefStrokeIdx >= len(res.Strokes) {
		t.Fatalf("signal index out of range: %+v (len strokes %d)", s, len(res.Strokes))
	}
	a := res.Strokes[s.RefStrokeIdx]
	b := res.Strokes[s.StrokeIdx]
	if b.EndIndex != s.BarIndex {
		t.Fatalf("BarIndex %d != stroke EndIndex %d: %+v", s.BarIndex, b.EndIndex, s)
	}
	if a.Up != b.Up {
		t.Fatalf("pair not same-direction: %+v", s)
	}
	if s.RefArea <= 0 || s.CurrentArea <= 0 || s.AreaRatio >= DefaultAreaRatioThreshold {
		t.Fatalf("inconsistent areas: %+v", s)
	}
	if s.IsTop && b.Stop() <= a.Stop() {
		t.Fatalf("top beichi requires higher stop: %+v (a=%v b=%v)", s, a.Stop(), b.Stop())
	}
	if !s.IsTop && b.Stop() >= a.Stop() {
		t.Fatalf("bottom beichi requires lower stop: %+v (a=%v b=%v)", s, a.Stop(), b.Stop())
	}
}
