// forest_test.go 对应 rust-chan/src/tests/forest_tests.rs
// 测试名映射：Rust go_xxx → Go TestGoXxx（如 go_12211 → TestGo12211）
package gochan

import "testing"

// assertForestEq 对应 forest_tests.rs 的 assert_forest_eq
func assertForestEq(t *testing.T, expected State, segmented []int, poleValues []float32) {
	t.Helper()
	forest := NewForest()
	poles := toPoles(poleValues)
	for i := range poles {
		forest.Step(&poles[i])
	}
	indexes := forest.Indexes()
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

func TestGoNone(t *testing.T) { // go_none
	assertForestEq(t, StateNone, []int{}, []float32{1.0, 3.0, 2.0})
}

func TestGoNone2(t *testing.T) { // go_none_2
	assertForestEq(t, StateNone, []int{}, []float32{1.0, 3.0, 2.0, 2.5})
}

func TestGo0(t *testing.T) { // go_0
	assertForestEq(t, StateS0, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0})
}

func TestGo0_1(t *testing.T) { // go_0_1
	assertForestEq(t, StateS0, []int{1, 4}, []float32{6., 1.0, 3.0, 2.0, 5.})
}

func TestGo0_2(t *testing.T) { // go_0_2
	assertForestEq(t, StateS0, []int{2, 5}, []float32{1.0, 3.0, 2.0, 2.8, 2.5, 5.})
}

func TestGo1(t *testing.T) { // go_1
	assertForestEq(t, StateS1, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0})
}

func TestGo2(t *testing.T) { // go_2
	assertForestEq(t, StateS2, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 2.5})
}

func TestGo11(t *testing.T) { // go_11
	assertForestEq(t, StateS0, []int{0, 5}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 6.0})
}

func TestGo12(t *testing.T) { // go_12
	assertForestEq(t, StateS12, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5})
}

func TestGo21(t *testing.T) { // go_21
	assertForestEq(t, StateS0, []int{0, 5}, []float32{1.0, 3.0, 2.0, 5.0, 2.5, 6.0})
}

func TestGo22(t *testing.T) { // go_22
	assertForestEq(t, StateS22, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 2.5, 4.5})
}

func TestGo121(t *testing.T) { // go_121
	assertForestEq(t, StateS1, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 4.2})
}

func TestGo122(t *testing.T) { // go_122
	assertForestEq(t, StateS122, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5})
}

func TestGo123(t *testing.T) { // go_123
	assertForestEq(t, StateS123, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5})
}

func TestGo124(t *testing.T) { // go_124
	assertForestEq(t, StateS0, []int{0, 3, 6}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 0.5})
}

func TestGo221(t *testing.T) { // go_221
	assertForestEq(t, StateS1, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 2.5, 4.5, 4.2})
}

func TestGo222(t *testing.T) { // go_222
	assertForestEq(t, StateS2, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 2.5, 4.5, 2.8})
}

func TestGo223(t *testing.T) { // go_223
	assertForestEq(t, StateS0, []int{0, 3, 6}, []float32{1.0, 3.0, 2.0, 5.0, 2.5, 4.5, 2.2})
}

func TestGo1221(t *testing.T) { // go_1221
	assertForestEq(t, StateS1221, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 3.8})
}

func TestGo1222(t *testing.T) { // go_1222
	assertForestEq(t, StateS1222, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.8, 4.2})
}

func TestGo1223(t *testing.T) { // go_1223
	assertForestEq(t, StateS12, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 4.6})
}

func TestGo1224(t *testing.T) { // go_1224
	assertForestEq(t, StateS0, []int{0, 7}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 6.})
}

func TestGo1231(t *testing.T) { // go_1231
	assertForestEq(t, StateS1231, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 3.8})
}

func TestGo1232(t *testing.T) { // go_1232
	assertForestEq(t, StateS1232, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 4.2})
}

func TestGo1233(t *testing.T) { // go_1233
	assertForestEq(t, StateS22, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 4.8})
}

func TestGo1234(t *testing.T) { // go_1234
	assertForestEq(t, StateS0, []int{0, 7}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 6.0})
}

func TestGo12211(t *testing.T) { // go_12211
	assertForestEq(t, StateS12211, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 3.8, 3.6})
}

func TestGo12212(t *testing.T) { // go_12212
	assertForestEq(t, StateS122, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 3.8, 3.4})
}

func TestGo12213(t *testing.T) { // go_12213
	assertForestEq(t, StateS123, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 3.8, 2.9})
}

func TestGo12214(t *testing.T) { // go_12214
	assertForestEq(t, StateS0, []int{0, 3, 8}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 3.8, 0.9})
}

func TestGo12221(t *testing.T) { // go_12221
	assertForestEq(t, StateS12221, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.8, 4.2, 3.9})
}

func TestGo12222(t *testing.T) { // go_12222
	assertForestEq(t, StateS122, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.8, 4.2, 3.2})
}

func TestGo12223(t *testing.T) { // go_12223
	assertForestEq(t, StateS123, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.8, 4.2, 2.9})
}

func TestGo12224(t *testing.T) { // go_12224
	assertForestEq(t, StateS0, []int{0, 3, 8}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.8, 4.2, 0.9})
}

func TestGo12311(t *testing.T) { // go_12311
	assertForestEq(t, StateS0, []int{0, 3, 8}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 3.8, 1.8})
}

func TestGo12312(t *testing.T) { // go_12312
	assertForestEq(t, StateS12312, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 3.8, 3.2})
}

func TestGo12321(t *testing.T) { // go_12321
	assertForestEq(t, StateS0, []int{0, 3, 8}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 4.2, 2.0})
}

func TestGo12322(t *testing.T) { // go_12322
	assertForestEq(t, StateS12322, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 4.2, 3.5})
}

func TestGo122111(t *testing.T) { // go_122111
	assertForestEq(t, StateS1221, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 3.8, 3.6, 3.7})
}

func TestGo122112(t *testing.T) { // go_122112
	assertForestEq(t, StateS122, []int{0, 3, 6}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 3.8, 3.6, 3.9})
}

func TestGo122113(t *testing.T) { // go_122113
	assertForestEq(t, StateS123, []int{0, 3, 6}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 3.8, 3.6, 4.3})
}

func TestGo122114(t *testing.T) { // go_122114
	assertForestEq(t, StateS0, []int{0, 3, 6, 9}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.5, 3.8, 3.6, 6.})
}

func TestGo122211(t *testing.T) { // go_122211
	assertForestEq(t, StateS1221, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.8, 4.2, 3.9, 3.95})
}

func TestGo122212(t *testing.T) { // go_122212
	assertForestEq(t, StateS1222, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.8, 4.2, 3.9, 4.1})
}

func TestGo122213(t *testing.T) { // go_122213
	assertForestEq(t, StateS0, []int{0, 3, 6, 9}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 3.8, 4.2, 3.9, 4.6})
}

func TestGo123121(t *testing.T) { // go_123121
	assertForestEq(t, StateS1231, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 3.8, 3.2, 3.6})
}

func TestGo123122(t *testing.T) { // go_123122
	assertForestEq(t, StateS122, []int{0, 3, 6}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 3.8, 3.2, 3.9})
}

func TestGo123123(t *testing.T) { // go_123123
	assertForestEq(t, StateS123, []int{0, 3, 6}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 3.8, 3.2, 4.8})
}

func TestGo123124(t *testing.T) { // go_123124
	assertForestEq(t, StateS0, []int{0, 3, 6, 9}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 3.8, 3.2, 6.0})
}

func TestGo123221(t *testing.T) { // go_123221
	assertForestEq(t, StateS1231, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 4.2, 3.5, 3.8})
}

func TestGo123222(t *testing.T) { // go_123222
	assertForestEq(t, StateS1232, []int{0, 3}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 4.2, 3.5, 4.1})
}

func TestGo123223(t *testing.T) { // go_123223
	assertForestEq(t, StateS0, []int{0, 3, 6, 9}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 4.5, 2.5, 4.2, 3.5, 4.6})
}

func TestGoOriginSample(t *testing.T) { // go_origin_sample
	assertForestEq(t, StateS0, []int{0, 5, 14, 19}, []float32{1.0, 3.0, 2.0, 5.0, 4.0, 6.0, 4.5, 5.5, 3.2, 4.8, 1.5, 6.2, 1.2, 3.5, 0.5, 1.3, 0.8, 5.6, 3.0, 7.})
}

func TestGoReverseNostandardFenxing(t *testing.T) { // go_reverse_nostandard_fenxing
	// Rust 原版为 todo!()，保持一致的失败行为
	t.Fatal("not yet implemented: todo!()")
}
