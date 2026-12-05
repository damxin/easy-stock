// helpers_test.go 对应 rust-chan/src/tests/mod.rs 中的测试辅助
// （create_market! / create_market_with_bimode! 宏与 to_poles 函数），
// 以及模拟 Rust #[derive(Debug)] 输出格式的辅助函数。
package gochan

import (
	"fmt"
	"testing"
)

// createMarket 对应 Rust 宏 create_market!(cnt, [high], [low])
//
// 注意：Rust 宏直接把 vec 的可变指针交给 Market，当 cnt 大于数组长度时属于越界读
// （UB，实际运行通常读到 0.0）；Go 不允许越界读，这里以 0 填充到 cnt，
// 复现 Rust 实际运行时的行为。目前只有 market_tests.rs 的 zigzag 测试 (40, 39个元素) 触发。
func createMarket(cnt int, high, low []float32) *Market {
	l := len(high)
	if cnt > 0 {
		l = cnt
	}
	return NewMarket(l, padTo(high, l), padTo(low, l))
}

// createMarketWithBimode 对应 Rust 宏 create_market_with_bimode!
func createMarketWithBimode(cnt int, bimode BiMode, high, low []float32) *Market {
	l := len(high)
	if cnt > 0 {
		l = cnt
	}
	return MarketWithBiMode(l, padTo(high, l), padTo(low, l), bimode)
}

func padTo(src []float32, n int) []float32 {
	if len(src) >= n {
		return src[:n]
	}
	out := make([]float32, n)
	copy(out, src)
	return out
}

// toPoles 对应 Rust tests/mod.rs 的 to_poles（保留了数组长度为 1 时
// 访问 pole_values[i+1] 越界 panic 的行为，与 Rust 完全一致）
func toPoles(poleValues []float32) []Pole {
	poles := make([]Pole, 0, len(poleValues))
	edge := EdgeTrough
	for i := 1; i <= len(poleValues); i++ {
		j := i - 1
		if j == 0 && poleValues[j] > poleValues[j+1] {
			edge = EdgePeak
		}
		poles = append(poles, NewPole(j*Steps, edge, poleValues[j], false))
		edge = edge.Oppsite()
	}
	return poles
}

// Rust-Debug 格式化统一在 golden_test.go（formatF32/debugPole/debugPoles 等，唯一一份）

// String 模拟 Rust #[derive(Debug)] 的 Stroke 输出
func (s Stroke) String() string {
	return fmt.Sprintf("Stroke { index: %d, high: %s, low: %s, up: %t, count: %d, end_index: %d }",
		s.Index, formatF32(s.High), formatF32(s.Low), s.Up, s.Count, s.EndIndex)
}

// String 模拟 Rust Debug 对 Edge 的输出
func (e Edge) String() string {
	if e == EdgePeak {
		return "PEAK"
	}
	return "TROUGH"
}

// String 模拟 Rust Debug 对 Signal 的输出
func (s Signal) String() string {
	switch s {
	case SignalBuy1:
		return "BUY1"
	case SignalSell1:
		return "SELL1"
	case SignalBuy2:
		return "BUY2"
	case SignalBuy22:
		return "BUY22"
	case SignalSell22:
		return "SELL22"
	case SignalSell2:
		return "SELL2"
	case SignalBuy3:
		return "BUY3"
	case SignalSell3:
		return "SELL3"
	case SignalBuy23:
		return "BUY23"
	case SignalSell23:
		return "SELL23"
	}
	return fmt.Sprintf("Signal(%d)", int(s))
}

func poleValuesOf(poles []Pole) []float32 {
	values := make([]float32, 0, len(poles))
	for _, p := range poles {
		values = append(values, p.Value)
	}
	return values
}

// assertEqPoles 对应 market_tests.rs 的 assert_eq_poles：
// 先比较 index 与 edge，若不匹配则输出全字段比较（模拟 assert_eq! 的失败输出）
func assertEqPoles(t *testing.T, expected, actual []Pole) {
	t.Helper()
	passed := len(expected) == len(actual)
	if passed {
		for i := range expected {
			if expected[i].Index != actual[i].Index || expected[i].Edge != actual[i].Edge {
				passed = false
				break
			}
		}
	}
	if !passed {
		t.Fatalf("assert_eq! failed:\n left: %s\nright: %s", debugPoles(expected), debugPoles(actual))
	}
}

// assertPolesFullyEqual 对应 Rust 对 Vec<Pole> 的 assert_eq!（全字段比较）
func assertPolesFullyEqual(t *testing.T, expected, actual []Pole) {
	t.Helper()
	eq := len(expected) == len(actual)
	if eq {
		for i := range expected {
			if expected[i] != actual[i] {
				eq = false
				break
			}
		}
	}
	if !eq {
		t.Fatalf("assert_eq! failed:\n left: %s\nright: %s", debugPoles(expected), debugPoles(actual))
	}
}

// assertIndexesEqual 模拟 Rust assert_eq! 对 HashSet<usize> 的比较
func assertIndexesEqual(t *testing.T, expected map[int]bool, actual map[int]bool) {
	t.Helper()
	if len(expected) != len(actual) {
		t.Fatalf("segmented indexes not equal:\n left: %v\nright: %v", keysOf(expected), keysOf(actual))
	}
	for k := range expected {
		if !actual[k] {
			t.Fatalf("segmented indexes not equal:\n left: %v\nright: %v", keysOf(expected), keysOf(actual))
		}
	}
}

func keysOf(m map[int]bool) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
