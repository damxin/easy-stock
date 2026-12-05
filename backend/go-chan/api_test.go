// api_test.go — 结构化 API（Analyze）与底层流水线的一致性验证。
// Analyze 本身不含新计算逻辑（薄 adapter），因此这里断言它与
// Market.Zigzag* 全等即可；等价性本身由 golden 测试承担。
package gochan

import (
	"reflect"
	"testing"
)

// TestAnalyzeDefaultBI Analyze(DefaultMode(BI)) ≡ Market.ZigzagWithSignals
func TestAnalyzeDefaultBI(t *testing.T) {
	res := Analyze(DefaultMode(PivotModeBI), dataDapanMonthlyHigh, dataDapanMonthlyLow)
	zr := createMarket(409, dataDapanMonthlyHigh, dataDapanMonthlyLow).ZigzagWithSignals()
	zz := zr.BiZigzag

	if !reflect.DeepEqual(res.Poles, zr.Spins) {
		t.Fatal("Poles 与 ZigzagResult.Spins 不一致")
	}
	if !reflect.DeepEqual(res.Pivots, zz.Pivots) {
		t.Fatal("Pivots 与 bi_zigzag.Pivots 不一致")
	}
	if !reflect.DeepEqual(res.Signals, zz.Signals) {
		t.Fatalf("Signals 不一致: got %v want %v", res.Signals, zz.Signals)
	}
	if res.State != zz.State || res.Tip != zz.Tip {
		t.Fatalf("State/Tip 不一致: got %d/%d want %d/%d", res.State, res.Tip, zz.State, zz.Tip)
	}
	if !reflect.DeepEqual(res.Intermediate, zz.Intermediate) {
		t.Fatal("Intermediate 不一致")
	}
}

// TestAnalyzeDuan Analyze(DefaultMode(DUAN)) 的中枢/信号取自 duan_zigzag，极点全集不变
func TestAnalyzeDuan(t *testing.T) {
	res := Analyze(DefaultMode(PivotModeDUAN), dataDapan30mHigh, dataDapan30mLow)
	zr := createMarket(400, dataDapan30mHigh, dataDapan30mLow).ZigzagWithFlag(false, PivotModeDUAN)
	duan := zr.DuanZigzag

	if !reflect.DeepEqual(res.Poles, zr.Spins) {
		t.Fatal("Poles 应为笔级极点全集（Spins）")
	}
	if !reflect.DeepEqual(res.Pivots, duan.Pivots) {
		t.Fatal("Pivots 应取 duan_zigzag.Pivots")
	}
	if !reflect.DeepEqual(res.Signals, duan.Signals) {
		t.Fatal("Signals 应取 duan_zigzag.Signals")
	}
	if res.State != duan.State || res.Tip != duan.Tip {
		t.Fatalf("State/Tip 不一致: got %d/%d want %d/%d", res.State, res.Tip, duan.State, duan.Tip)
	}
}

// TestAnalyzeNoSignals WithSignals=false 时 Signals 为 nil（对应 Rust None）
func TestAnalyzeNoSignals(t *testing.T) {
	res := Analyze(Mode{Kind: PivotModeBI, WithEntry: true}, dataZigzagDapanHigh, dataZigzagDapanLow)
	if res.Signals != nil {
		t.Fatalf("WithSignals=false 时 Signals 应为 nil, got %v", res.Signals)
	}
	if res.Poles == nil || len(res.Poles) == 0 {
		t.Fatal("Poles 不应为空")
	}
}

// TestAnalyzeInputReadOnly Analyze 不得修改调用方输入切片
func TestAnalyzeInputReadOnly(t *testing.T) {
	high := append([]float32(nil), dataSecondHighHigh...)
	low := append([]float32(nil), dataSecondHighLow...)
	_ = Analyze(DefaultMode(PivotModeBI), high, low)
	if !reflect.DeepEqual(high, dataSecondHighHigh) || !reflect.DeepEqual(low, dataSecondHighLow) {
		t.Fatal("Analyze 修改了输入切片")
	}
}
