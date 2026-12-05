// market_test.go 对应 rust-chan/src/tests/market_tests.rs
// 大数组数据在 testdata_test.go 中（由 Rust 源机械提取，逐字一致）。
// pivot_demo 与 sample 使用的 demo.rs 即 demo.rs.sample 的内容（4 根K线）。
package gochan

import (
	"fmt"
	"reflect"
	"testing"
)

// demoMarket 对应 include!("demo.rs")（即 demo.rs.sample 的内容）
func demoMarket() *Market {
	return createMarket(4, []float32{2.0, 2.5, 2.1, 2.3}, []float32{1.0, 1.5, 2., 2.2})
}

func TestMergeUpLeftInclude(t *testing.T) { // merge_up_left_include
	market := createMarket(4, []float32{2.0, 2.5, 2.1, 2.3}, []float32{1.0, 1.5, 2., 2.2})
	want := []int8{-1, 0, 1, 2}
	if !reflect.DeepEqual(want, market.MergedIndex) {
		t.Fatalf("assert_eq! failed:\n left: %v\nright: %v", want, market.MergedIndex)
	}
}

func TestMergeUpRightInclude(t *testing.T) { // merge_up_right_include
	market := createMarket(4, []float32{2.0, 2.5, 2.1, 2.3}, []float32{1.0, 1.5, 1.8, 2.2})
	want := []int8{-1, 0, 1, 2}
	if !reflect.DeepEqual(want, market.MergedIndex) {
		t.Fatalf("assert_eq! failed:\n left: %v\nright: %v", want, market.MergedIndex)
	}
	// 注意：Rust 原测试断言的 Debug 字符串（days/segmented 字段）在当前 Stroke 定义中已不存在，
	// 该测试在 Rust 基线中即为失败状态，Go 版保持一致的失败行为。
	wantStr := "[Stroke { index: 0, high: 2.5, low: 1.0, up: true, count: 2, days: 4, segmented: false }]"
	if got := fmt.Sprintf("%v", market.Strokes()); got != wantStr {
		t.Fatalf("assert_eq! failed:\n left: %s\nright: %s", wantStr, got)
	}
}

func TestZigzag(t *testing.T) { // zigzag
	market := createMarket(40, dataZigzagHigh, dataZigzagLow)
	assertEqPoles(t, []Pole{
		SimplePole(0, EdgePeak),
		SimplePole(14, EdgeTrough),
		SimplePole(27, EdgePeak),
		SimplePole(39, EdgeTrough),
	}, market.ZigzagWithSignals().Spins)
}

func TestZigzagGap(t *testing.T) { // zigzag_gap
	market := createMarket(37, dataZigzagGapHigh, dataZigzagGapLow)
	// 注意：该测试在 Rust 基线中即为失败状态（期望极点 index=1，实际 index=3），Go 版保持一致。
	assertEqPoles(t, []Pole{
		SimplePole(1, EdgePeak),
		SimplePole(36, EdgeTrough),
	}, market.ZigzagWithSignals().Spins)
}

func TestZigzagDapan(t *testing.T) { // zigzag_dapan
	market := createMarket(46, dataZigzagDapanHigh, dataZigzagDapanLow)
	// 注意：该测试在 Rust 基线中即为失败状态（期望 9 个极点，实际 3 个），Go 版保持一致。
	assertPolesFullyEqual(t, []Pole{
		NewPole(0, EdgeTrough, 2635.09, false),
		NewPole(12, EdgePeak, 3163.14, false),
		NewPole(31, EdgeTrough, 2689.7, false),
		NewPole(34, EdgePeak, 3674.4, false),
		NewPole(35, EdgeTrough, 3152.82, false),
		NewPole(39, EdgePeak, 3509.82, false),
		NewPole(41, EdgeTrough, 3227.36, false),
		NewPole(43, EdgePeak, 3494.87, false),
		NewPole(44, EdgeTrough, 3346.47, false),
	}, market.ZigzagWithSignals().Spins)
}

func TestZigzagDapanMonthly(t *testing.T) { // test_zigzag_dapan_monthly
	market := createMarket(409, dataDapanMonthlyHigh, dataDapanMonthlyLow)
	zigzag := market.ZigzagWithSignals()
	fmt.Printf("zigzag: %+v\n", zigzag)
	if !(len(zigzag.Spins) > 1) {
		t.Fatal("assert!(spins.len() > 1) failed")
	}
}

func TestAverageIdx(t *testing.T) { // test_average_idx
	market := createMarket(420, dataAverageIdxHigh, dataAverageIdxLow)
	zigzag := market.ZigzagWithSignals()
	fmt.Printf("Zigzag: %+v\n", zigzag)
}

func TestPivotDemo(t *testing.T) { // pivot_demo
	market := demoMarket()
	zigzag := market.ZigzagWithFlag(false, PivotModeDUAN)
	zz := zigzag.BiZigzag
	fmt.Printf("pivots: %+v\n", zz.Pivots)
	fmt.Printf("signals: %v\n", zz.Signals)
}

func TestDapan30Minutes(t *testing.T) { // dapan_30_minutes
	market := createMarket(400, dataDapan30mHigh, dataDapan30mLow)
	zigzag := market.ZigzagWithFlag(false, PivotModeDUAN)
	fmt.Printf("Zigzag: %+v\n", zigzag)
}

func TestSample(t *testing.T) { // sample (market_tests.rs)
	market := createMarket(900, dataSampleHigh, dataSampleLow)
	zigzag := market.ZigzagWithFlag(true, PivotModeBI)
	fmt.Printf("Zigzag: %+v\n", zigzag)
	fmt.Printf("market: %v\n", market.FxIndexes)
}

func TestSecondHighBi(t *testing.T) { // test_second_high_bi
	market := MarketWithBiMode(len(dataSecondHighHigh), dataSecondHighHigh, dataSecondHighLow, BiMode{Cigao: true, Quekou: false})
	spins := market.ZigzagWithFlag(true, PivotModeBI).Spins
	fmt.Printf("Zigzag: %v\n", poleValuesOf(spins))
	if len(spins) != 5 {
		t.Fatalf("assert_eq! failed: 5 != %d (spins len)", len(spins))
	}
}

func TestBiMode(t *testing.T) { // test_bi_mode
	if mode := NewBiMode(1000); mode != (BiMode{Cigao: false, Quekou: false}) {
		t.Fatalf("NewBiMode(1000) = %+v", mode)
	}
	if mode := NewBiMode(4000); mode != (BiMode{Cigao: false, Quekou: true}) {
		t.Fatalf("NewBiMode(4000) = %+v", mode)
	}
	if mode := NewBiMode(2000); mode != (BiMode{Cigao: true, Quekou: false}) {
		t.Fatalf("NewBiMode(2000) = %+v", mode)
	}
	if mode := NewBiMode(6000); mode != (BiMode{Cigao: true, Quekou: true}) {
		t.Fatalf("NewBiMode(6000) = %+v", mode)
	}
}
