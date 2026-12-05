// golden_test.go — golden 等价性验证模块（架构评审候选 B 的落地）。
//
// 这个模块的 interface 是"与 rust-chan 逐字节等价"这一性质本身：
//   - seam：testdata/golden/*.txt 里的规范化 Rust Debug 输出；
//   - adapter 1（重新生成）：go run ./tools/capture 在 rust-chan 上运行
//     `cargo test -- --nocapture --test-threads=1`，捕获并规范化后写入 golden；
//   - adapter 2（断言）：本文件的 TestGolden* 用同一套规范化格式化器
//     （唯一的一份 Rust-Debug 格式化器，合并自原 helpers_test.go 与 dump_test.go）
//     生成 Go 侧输出并与 golden 逐字节比较。
//
// 规范化只做两件事，均为消除 Rust HashMap 随机打印序：
//  1. Some({...}) / {...} 中的 k: v 对按 key 排序；
//  2. fx_indexes map 按 key 排序。
//
// 任何未来重构（拆文件、改内部结构）只要 `go test -run Golden` 仍绿，
// 即证明未破坏与 Rust 的等价性。
package gochan

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// ─── 唯一的 Rust Debug 格式化器（原 helpers_test.go 的 formatPole/formatPoles
// 与 dump_test.go 的 debugPoleRust/debugPolesRust 两套实现合并于此） ───

// formatF32 模拟 Rust Debug ({:?}) 对 f32 的最短表示（整数值带 .0 后缀）
func formatF32(v float32) string {
	s := strconv.FormatFloat(float64(v), 'g', -1, 32)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

// debugF32Slice 模拟 Rust Debug 的 Vec<f32> 输出
func debugF32Slice(vs []float32) string {
	parts := make([]string, 0, len(vs))
	for _, v := range vs {
		parts = append(parts, formatF32(v))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// debugPole 模拟 Rust #[derive(Debug)] 的 Pole 输出
func debugPole(p Pole) string {
	return fmt.Sprintf("Pole { index: %d, edge: %s, value: %s, segmented: %t, trended: %t, trend_upgraded: %t }",
		p.Index, p.Edge, formatF32(p.Value), p.Segmented, p.Trended, p.TrendUpgraded)
}

// debugPoles 模拟 Rust Debug 的 Vec<Pole> 输出
func debugPoles(poles []Pole) string {
	parts := make([]string, 0, len(poles))
	for _, p := range poles {
		parts = append(parts, debugPole(p))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// debugPivot 模拟 Rust #[derive(Debug)] 的 Pivot 输出（含私有字段 contains_3bs）
func debugPivot(pv Pivot) string {
	return fmt.Sprintf("Pivot { poles: %s, extended: %t, contains_3bs: %t }",
		debugPoles(pv.Poles), pv.Extended, pv.contains3bs)
}

// debugPivots 模拟 Rust Debug 的 Vec<Pivot> 输出
func debugPivots(pvs []Pivot) string {
	parts := make([]string, 0, len(pvs))
	for _, p := range pvs {
		parts = append(parts, debugPivot(p))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// debugSignals 模拟 Rust Debug 的 Option<HashMap<usize, Signal>> 输出（map 按 key 排序）
func debugSignals(sig map[int]Signal) string {
	if sig == nil {
		return "None"
	}
	keys := make([]int, 0, len(sig))
	for k := range sig {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d: %s", k, sig[k]))
	}
	return "Some({" + strings.Join(parts, ", ") + "})"
}

// stateName 将 State 数值还原为 Rust 变体名（60→S0, 612211→S12211, 555→None）
func stateName(s State) string {
	if s == StateNone {
		return "None"
	}
	return "S" + strconv.Itoa(int(s))[1:]
}

// debugZigzag 模拟 Rust Debug 的 Option<Zigzag> 输出
func debugZigzag(zz *Zigzag) string {
	if zz == nil {
		return "None"
	}
	return fmt.Sprintf("Some(Zigzag { intermediate: %s, pivots: %s, signals: %s, state: %s, tip: %d })",
		debugPoles(zz.Intermediate), debugPivots(zz.Pivots), debugSignals(zz.Signals), stateName(zz.State), zz.Tip)
}

// debugZigzagResult 模拟 Rust Debug 的 ZigzagResult 输出
func debugZigzagResult(zr ZigzagResult) string {
	return fmt.Sprintf("ZigzagResult { spins: Some(%s), bi_zigzag: %s, duan_zigzag: %s, trend_zigzag: %s }",
		debugPoles(zr.Spins), debugZigzag(zr.BiZigzag), debugZigzag(zr.DuanZigzag), debugZigzag(zr.TrendZigzag))
}

// ─── PivotFinder entries 的规范化输出（与 capture_rust.py 的规范化一致） ───

// fmtEntries 对应 pivot_tests.rs 的 do_pivot_test_with_poles 打印（规范形）：
// signals 排序；有中枢时 extended 粘连在 "- pivot:" 之后（与 Rust
// print!("- pivot:") + println!("extended: ...") 的同一行输出一致）。
func fmtEntries(poles []Pole) []string {
	finder := NewPivotFinder()
	entries := finder.Find(poles)
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		line := fmt.Sprintf("entry: %s, signals: %s, - pivot:",
			debugF32Slice(poleValuesOf(e.Entry)), debugSignals(e.Signals))
		if e.Pivot != nil {
			line += fmt.Sprintf("extended: %t, %s",
				e.Pivot.Extended, debugF32Slice(poleValuesOf(e.Pivot.Poles)))
		}
		lines = append(lines, line)
	}
	return lines
}

// ─── golden 断言 ───

func loadGolden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "golden", name))
	if err != nil {
		t.Fatalf("读取 golden 失败（先运行 tools/capture_rust.py 生成）: %v", err)
	}
	return strings.TrimRight(string(b), "\r\n")
}

// assertGolden 逐行比较；失败时给出首个差异行
func assertGolden(t *testing.T, name, actual string) {
	t.Helper()
	want := loadGolden(t, name)
	got := strings.TrimRight(actual, "\n")
	if want == got {
		return
	}
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	limit := len(wantLines)
	if len(gotLines) < limit {
		limit = len(gotLines)
	}
	for i := 0; i < limit; i++ {
		if wantLines[i] != gotLines[i] {
			t.Fatalf("golden %s 第 %d 行不一致（与 rust-chan 输出出现漂移）：\n want: %s\n  got: %s", name, i+1, wantLines[i], gotLines[i])
		}
	}
	t.Fatalf("golden %s 行数不一致: want %d 行, got %d 行", name, len(wantLines), len(gotLines))
}

// ─── golden 用例：与 rust-chan 打印类测试一一对应 ───

func TestGoldenDapanMonthly(t *testing.T) { // rust: test_zigzag_dapan_monthly
	market := createMarket(409, dataDapanMonthlyHigh, dataDapanMonthlyLow)
	assertGolden(t, "dapan_monthly.txt", "zigzag: "+debugZigzagResult(market.ZigzagWithSignals()))
}

func TestGoldenDapan30Minutes(t *testing.T) { // rust: dapan_30_minutes
	market := createMarket(400, dataDapan30mHigh, dataDapan30mLow)
	assertGolden(t, "dapan_30m.txt", "Zigzag: "+debugZigzagResult(market.ZigzagWithFlag(false, PivotModeDUAN)))
}

func TestGoldenAverageIdx(t *testing.T) { // rust: test_average_idx
	market := createMarket(420, dataAverageIdxHigh, dataAverageIdxLow)
	assertGolden(t, "average_idx.txt", "Zigzag: "+debugZigzagResult(market.ZigzagWithSignals()))
}

func TestGoldenFxSample(t *testing.T) { // rust: market_tests::sample 的 fx_indexes
	market := createMarket(900, dataSampleHigh, dataSampleLow)
	_ = market.ZigzagWithFlag(true, PivotModeBI)
	keys := make([]int, 0, len(market.FxIndexes))
	for k := range market.FxIndexes {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d: %d", k, market.FxIndexes[k]))
	}
	assertGolden(t, "fx_sample.txt", "market: {"+strings.Join(parts, ", ")+"}")
}

func TestGoldenPivotDemo(t *testing.T) { // rust: pivot_demo
	zz := demoMarket().ZigzagWithFlag(false, PivotModeDUAN).BiZigzag
	assertGolden(t, "pivot_demo.txt", "pivots: "+debugPivots(zz.Pivots)+"\nsignals: "+debugSignals(zz.Signals))
}

func TestGoldenSecondHighBi(t *testing.T) { // rust: test_second_high_bi 的 poles values
	spins := MarketWithBiMode(len(dataSecondHighHigh), dataSecondHighHigh, dataSecondHighLow,
		BiMode{Cigao: true, Quekou: false}).ZigzagWithFlag(true, PivotModeBI).Spins
	assertGolden(t, "second_high_bi.txt", "Zigzag: "+debugF32Slice(poleValuesOf(spins)))
}

func TestGoldenPivotEntries(t *testing.T) { // rust: pivot_tests 的 8 个 entry 打印用例
	var sb strings.Builder
	section := func(name string, samples []float32) {
		sb.WriteString("### " + name + "\n")
		for _, line := range fmtEntries(toPoles(samples)) {
			sb.WriteString(line + "\n")
		}
	}
	section("test_pivot_empty", []float32{10., 11., 9., 9.5, 8., 8.5, 8.2, 9.8, 8.8, 10.})
	section("test_pivot_empty_multi_a0", []float32{11., 9., 9.5, 8., 10.9, 10., 12., 11.1, 12., 10., 11., 9., 9.5, 8., 8.9, 8.5, 9.5, 9., 10.})
	section("test_pivot_1_pivot", []float32{10., 11., 9., 9.5, 8., 8.5, 8.2, 8.8, 8.3, 8.7})
	section("test_pivot_1_pivot_3s", []float32{10., 11., 9., 9.5, 8., 8.5, 8.2, 8.8, 8.3, 8.7, 6., 7., 5.})
	section("test_pivot_2_down", []float32{15., 10., 11., 9., 10.5, 8., 8.5, 7., 8.8, 5., 5.5, 4.})
	section("test_pivot_1_extended", []float32{15., 10., 12., 9., 11., 8., 11.5, 10.2, 11.3, 9.5, 10.8})
	section("test_pivot_1_extended_3b", []float32{15., 10., 12., 9., 11., 8., 11.5, 10.2, 11.3, 9.5, 14., 13.})
	// rust: pivot_tests::sample（demo 市场 → stain_duan → entries）
	sb.WriteString("### sample\n")
	market := demoMarket()
	poles := market.Tracer.Poles()
	sb.WriteString("poles: " + debugF32Slice(poleValuesOf(poles)) + "\n")
	poles = market.StainDuan(poles)
	sb.WriteString("stained poles: " + debugF32Slice(poleValuesOf(poles)) + "\n")
	for _, line := range fmtEntries(poles) {
		sb.WriteString(line + "\n")
	}
	assertGolden(t, "pivot_entries.txt", sb.String())
}
