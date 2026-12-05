// numeric.go — 数值辅助（Go 移植引入，替换 Rust 标准库的对应语义）。
// 拆分自 market.go（架构评审候选 A）：同包移动，不改变任何行为。
package gochan

import "math"

// totalCmp 对应 Rust f32::total_cmp（IEEE totalOrder 语义）
func totalCmp(a, b float32) int {
	la := int32(math.Float32bits(a))
	lb := int32(math.Float32bits(b))
	la ^= int32(uint32(la>>31) >> 1)
	lb ^= int32(uint32(lb>>31) >> 1)
	if la < lb {
		return -1
	}
	if la > lb {
		return 1
	}
	return 0
}

func f32Max(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func f32Min(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
