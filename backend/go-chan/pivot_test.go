// pivot_test.go 对应 rust-chan/src/tests/pivot_tests.rs
// Rust 的 sample 测试因与 market_tests.rs 的 sample 同名，这里命名为 TestPivotSample。
package gochan

import (
	"fmt"
	"testing"
)

// assertForestEq 对应 pivot_tests.rs 的 assert_forest_eq（额外打印中枢划分）
func assertForestEqPivots(t *testing.T, expected State, segmented []int, poleValues []float32) {
	t.Helper()
	forest := NewForest()
	poles := toPoles(poleValues)
	for i := range poles {
		forest.Step(&poles[i])
	}
	indexes := forest.Indexes()
	for i := range poles {
		if indexes[poles[i].Index] {
			poles[i].Segmented = true
		}
	}
	pivots := forest.Pivots(poles)
	fmt.Printf("pivots: %+v\n", pivots)
	for _, p := range pivots {
		fmt.Printf("pivot: %d-%d, high:%v, low:%v\n", p.Start(), p.End(), p.High(), p.Low())
	}
	seg := segmented
	if len(seg) < 3 {
		seg = nil
	} else {
		seg = seg[:len(seg)-1]
	}
	expectedSet := make(map[int]bool)
	for _, s := range seg {
		expectedSet[s*Steps] = true
	}
	assertIndexesEqual(t, expectedSet, indexes)
	if expected != forest.State() {
		t.Fatalf("state not equal: left(expected): %d, right(actual): %d", expected, forest.State())
	}
}

func TestPivot(t *testing.T) { // test_pivot
	assertForestEqPivots(t, StateS0, []int{0, 3, 6, 9}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 4.2, 3.5, 4.6})
}

func TestPivotEmpty(t *testing.T) { // test_pivot_empty
	samples := []float32{10., 11., 9., 9.5, 8., 8.5, 8.2, 9.8, 8.8, 10.}
	doPivotTest(t, samples)
}

func TestPivotEmptyMultiA0(t *testing.T) { // test_pivot_empty_multi_a0
	samples := []float32{11., 9., 9.5, 8., 10.9, 10., 12., 11.1, 12., 10., 11., 9., 9.5, 8., 8.9, 8.5, 9.5, 9., 10.}
	doPivotTest(t, samples)
}

func TestPivot1Pivot(t *testing.T) { // test_pivot_1_pivot
	samples := []float32{10., 11., 9., 9.5, 8., 8.5, 8.2, 8.8, 8.3, 8.7}
	doPivotTest(t, samples)
}

func TestPivot1Pivot3s(t *testing.T) { // test_pivot_1_pivot_3s
	samples := []float32{10., 11., 9., 9.5, 8., 8.5, 8.2, 8.8, 8.3, 8.7, 6., 7., 5.}
	doPivotTest(t, samples)
}

func TestPivot2Down(t *testing.T) { // test_pivot_2_down
	samples := []float32{15., 10., 11., 9., 10.5, 8., 8.5, 7., 8.8, 5., 5.5, 4.}
	doPivotTest(t, samples)
}

func TestPivot1Extended(t *testing.T) { // test_pivot_1_extended
	samples := []float32{15., 10., 12., 9., 11., 8., 11.5, 10.2, 11.3, 9.5, 10.8}
	doPivotTest(t, samples)
}

func TestPivot1Extended3b(t *testing.T) { // test_pivot_1_extended_3b
	samples := []float32{15., 10., 12., 9., 11., 8., 11.5, 10.2, 11.3, 9.5, 14., 13.}
	doPivotTest(t, samples)
}

func doPivotTest(t *testing.T, samples []float32) {
	t.Helper()
	poles := toPoles(samples)
	doPivotTestWithPoles(t, poles)
}

func doPivotTestWithPoles(t *testing.T, poles []Pole) {
	t.Helper()
	// 打印走 golden_test.go 的规范化格式化器（唯一一份 Rust-Debug 格式化）
	for _, line := range fmtEntries(poles) {
		fmt.Println(line)
	}
}

func TestPivotSample(t *testing.T) { // sample (pivot_tests.rs)
	market := demoMarket()
	poles := market.Tracer.Poles()
	fmt.Printf("poles: %v\n", poleValuesOf(poles))
	poles = market.StainDuan(poles)
	fmt.Printf("stained poles: %v\n", poleValuesOf(poles))
	doPivotTestWithPoles(t, poles)
}

func TestTjbfjEmpty(t *testing.T) { // tjbfj_empty
	// 注意：i==1 时 toPoles 与 Rust 版一样发生越界 panic（基线失败行为），Go 版保持一致。
	// Rust 中每个测试独立进程运行，此处 recover 使该失败不中断同一进程内的其它测试。
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panicked (same as Rust baseline): %v", r)
		}
	}()
	finder := NewPivotFinder()
	samples := []float32{1., 2., 1.5, 2.5, 2.2, 3.0, 2.7, 3.5, 3.2}
	length := len(samples)
	for i := 0; i < length; i++ {
		poles := toPoles(samples[0:i])
		pivots := finder.Find(poles)
		if len(pivots) != 0 {
			t.Fatalf("assert!(pivots.is_empty()) failed at i=%d", i)
		}
	}
}

func TestTjbfjSimple(t *testing.T) { // tjbfj_simple
	finder := NewPivotFinder()
	for _, last := range []float32{2.0, 1.7, 1.5, 1.0, 0.5} {
		samples := append([]float32{1.0, 2., 1.5, 2.5}, last)
		poles := toPoles(samples)
		pivots := finder.Find(poles)
		if len(pivots) == 0 {
			t.Fatalf("assert!(!pivots.is_empty()) failed: last: %v", last)
		}
	}
}
