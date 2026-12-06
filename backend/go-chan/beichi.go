// beichi.go — MACD 背驰检测（趋势背驰 + 盘整背驰）。
// 纯新增模块：不属于 rust-chan 移植范围，无 Rust 锚点。
// 算法移植自 chanlun_pine 的 detectTrendBeiChi / detectConsolidationBeiChi
// （_external/chanlun_pine/chanlun_core.pine:692 / :790），
// 笔与中枢改用 go-chan 自有结构（Tracer 笔 + Forest 中枢）。
// 因此信号位置与 pine 不逐点对齐——两边的笔集合与中枢延伸语义本就不同。
package gochan

// BeiChiSignal 单个背驰信号（对应 pine 的 BeiChiSignal）。
// StrokeIdx / RefStrokeIdx 是 BeichiResult.Strokes（已完成笔列表）中的下标。
type BeiChiSignal struct {
	StrokeIdx    int     // 离开段（力度衰竭的当前笔）下标
	RefStrokeIdx int     // 参考段（前一同向趋势笔 / 中枢内隔一笔的同向笔）下标
	BarIndex     int     // 背驰确认 K 线（离开段终点）
	CurrentArea  float32 // 离开段 MACD 面积（绝对值）
	RefArea      float32 // 参考段 MACD 面积（绝对值）
	AreaRatio    float32 // CurrentArea / RefArea，< 1 表示力度衰竭
	IsTop        bool    // true = 顶背驰（向上衰竭），false = 底背驰（向下衰竭）
}

// DefaultAreaRatioThreshold 背驰面积比默认阈值，与 chanlun_pine 默认一致
const DefaultAreaRatioThreshold float32 = 0.8

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// strokeMacdArea 笔区间 [s.Index, s.EndIndex]（含两端）的 MACD 柱面积。
// absolute=false 为代数面积后取绝对值（对应 pine 默认），
// true 为逐柱绝对值累加（对应 pine 的"MACD 绝对值面积"开关）。
// 区间越界（笔终点超出 hist 长度）返回 0，对应 pine 的边界守卫。
func strokeMacdArea(s *Stroke, hist []float32, absolute bool) float32 {
	if s.Index < 0 || s.EndIndex >= len(hist) || s.EndIndex < s.Index {
		return 0
	}
	area := float32(0)
	for i := s.Index; i <= s.EndIndex; i++ {
		if absolute {
			area += absF32(hist[i])
		} else {
			area += hist[i]
		}
	}
	return absF32(area)
}

// strokeInPivot 笔是否属于中枢：笔起点（极点）落在中枢 [Start(), End()] 内。
// 对应 pine 的 startStrokeIdx ∈ [zs.startStrokeIdx, zs.endStrokeIdx]
// （中枢的最后一个极点若为完成极点，其 bar 晚于末笔起点，判定略保守，可接受）。
func strokeInPivot(s *Stroke, pv *Pivot) bool {
	return s.Index >= pv.Start() && s.Index <= pv.End()
}

// beichiArea 笔对 (a, b) 的面积对与比值。
// 任一面积非正（含暖机段全 0 的笔）返回 ok=false——对应 pine 的
// areaA <= 0 or areaB <= 0 跳过（Pine 中 na 参与比较同样走不到信号分支）。
func beichiArea(a, b *Stroke, hist []float32, absolute bool) (areaA, areaB, ratio float32, ok bool) {
	areaA = strokeMacdArea(a, hist, absolute)
	areaB = strokeMacdArea(b, hist, absolute)
	if areaA <= 0 || areaB <= 0 {
		return 0, 0, 0, false
	}
	return areaA, areaB, areaB / areaA, true
}

// detectTrendBeiChi 趋势背驰：跨中枢的两根同向趋势笔力度比较
// （移植 pine detectTrendBeiChi）。strokes 必须全是已完成（Done）的笔。
// 判定四条件：
//  1. a、b 同向且都不属于任何中枢（趋势笔）
//  2. a 与 b 之间隔着至少一个完整中枢（firstPivotAfter[a].End() < b.Index）
//  3. b 终点价更极端（向上笔新高 / 向下笔新低）
//  4. areaB/areaA < threshold（MACD 力度衰竭）
func detectTrendBeiChi(strokes []Stroke, pivots []Pivot, hist []float32, threshold float32, absolute bool) []BeiChiSignal {
	signals := []BeiChiSignal{}
	n := len(strokes)
	if n < 3 || len(pivots) == 0 {
		return signals
	}

	// Step 1: 趋势笔 = 起点不在任何中枢内的笔（pine 的 inZS 反向标记）
	trendIdx := make([]int, 0, n)
	for i := 0; i < n; i++ {
		inside := false
		for p := range pivots {
			if strokeInPivot(&strokes[i], &pivots[p]) {
				inside = true
				break
			}
		}
		if !inside {
			trendIdx = append(trendIdx, i)
		}
	}
	if len(trendIdx) < 2 {
		return signals
	}

	// Step 2: firstPivotAfter[i] = 第一个 Start() > strokes[i].Index 的中枢下标
	// （-1 = 无）。对应 pine 的 firstZSAfter 查询表：中枢与笔起点均单调递增，
	// 双指针一趟扫描，O(1) 判定 a、b 之间有无完整中枢。
	firstPivotAfter := make([]int, n)
	zsIdx := 0
	for i := 0; i < n; i++ {
		for zsIdx < len(pivots) && pivots[zsIdx].Start() <= strokes[i].Index {
			zsIdx++
		}
		if zsIdx < len(pivots) {
			firstPivotAfter[i] = zsIdx
		} else {
			firstPivotAfter[i] = -1
		}
	}

	// Step 3: 同向趋势笔对 (a, b) 两两比较
	for x := 0; x < len(trendIdx)-1; x++ {
		i := trendIdx[x]
		a := &strokes[i]
		for y := x + 1; y < len(trendIdx); y++ {
			j := trendIdx[y]
			b := &strokes[j]
			if a.Up != b.Up {
				continue
			}
			zsAfterA := firstPivotAfter[i]
			if zsAfterA < 0 || pivots[zsAfterA].End() >= b.Index {
				continue // a、b 之间没有完整中枢
			}
			areaA, areaB, ratio, ok := beichiArea(a, b, hist, absolute)
			if !ok {
				continue
			}
			if a.Up {
				if b.Stop() > a.Stop() && ratio < threshold {
					signals = append(signals, BeiChiSignal{StrokeIdx: j, RefStrokeIdx: i, BarIndex: b.EndIndex, CurrentArea: areaB, RefArea: areaA, AreaRatio: ratio, IsTop: true})
				}
			} else if b.Stop() < a.Stop() && ratio < threshold {
				signals = append(signals, BeiChiSignal{StrokeIdx: j, RefStrokeIdx: i, BarIndex: b.EndIndex, CurrentArea: areaB, RefArea: areaA, AreaRatio: ratio, IsTop: false})
			}
		}
	}
	return signals
}

// detectConsolidationBeiChi 盘整背驰：同一中枢内部隔一笔的同向笔力度比较
// （移植 pine detectConsolidationBeiChi）。笔序列天然交替，i 与 i+2 必同向。
// strokes 必须全是已完成（Done）的笔。
func detectConsolidationBeiChi(strokes []Stroke, pivots []Pivot, hist []float32, threshold float32, absolute bool) []BeiChiSignal {
	signals := []BeiChiSignal{}
	for pv := range pivots {
		// 中枢内部的笔（按起点落入 [Start(), End()] 判定）
		inner := make([]int, 0, 8)
		for i := range strokes {
			if strokeInPivot(&strokes[i], &pivots[pv]) {
				inner = append(inner, i)
			}
		}
		for k := 0; k+2 < len(inner); k++ {
			a := &strokes[inner[k]]
			b := &strokes[inner[k+2]] // 隔一笔，必同向（笔交替）
			if a.Up != b.Up {
				continue
			}
			areaA, areaB, ratio, ok := beichiArea(a, b, hist, absolute)
			if !ok {
				continue
			}
			if a.Up {
				if b.Stop() > a.Stop() && ratio < threshold {
					signals = append(signals, BeiChiSignal{StrokeIdx: inner[k+2], RefStrokeIdx: inner[k], BarIndex: b.EndIndex, CurrentArea: areaB, RefArea: areaA, AreaRatio: ratio, IsTop: true})
				}
			} else if b.Stop() < a.Stop() && ratio < threshold {
				signals = append(signals, BeiChiSignal{StrokeIdx: inner[k+2], RefStrokeIdx: inner[k], BarIndex: b.EndIndex, CurrentArea: areaB, RefArea: areaA, AreaRatio: ratio, IsTop: false})
			}
		}
	}
	return signals
}
