// forest.go — 分段器（Forest）与分段状态（State）。
// 对应 rust-chan/src/market.rs:112-164（State 枚举）、253-798（Forest 状态机）。
// 拆分自 market.go（架构评审候选 A）：同包移动，声明顺序与 Rust 一致，不改变任何行为。
package gochan

import (
	"math"
	"sort"
)

// State 分段状态（对应 Rust enum State，数值保持一致）
type State int

const (
	StateNone    State = 555
	StateS0      State = 60
	StateS1      State = 61
	StateS11     State = 611
	StateS12     State = 612
	StateS121    State = 6121
	StateS122    State = 6122
	StateS1221   State = 61221
	StateS12211  State = 612211
	StateS122111 State = 6122111
	StateS122112 State = 6122112
	StateS122113 State = 6122113
	StateS122114 State = 6122114
	StateS12212  State = 612212
	StateS12213  State = 612213
	StateS12214  State = 612214
	StateS1222   State = 61222
	StateS12221  State = 612221
	StateS122211 State = 6122211
	StateS122212 State = 6122212
	StateS122213 State = 6122213
	StateS122214 State = 6122214
	StateS12222  State = 612222
	StateS12223  State = 612223
	StateS12224  State = 612224
	StateS1223   State = 61223
	StateS1224   State = 61224
	StateS123    State = 6123
	StateS1231   State = 61231
	StateS12311  State = 612311
	StateS12312  State = 612312
	StateS123121 State = 6123121
	StateS123122 State = 6123122
	StateS123123 State = 6123123
	StateS123124 State = 6123124
	StateS1232   State = 61232
	StateS12321  State = 612321
	StateS12322  State = 612322
	StateS123221 State = 6123221
	StateS123222 State = 6123222
	StateS123223 State = 6123223
	StateS1233   State = 61233
	StateS1234   State = 61234
	StateS124    State = 6124
	StateS2      State = 62
	StateS21     State = 621
	StateS22     State = 622
	StateS221    State = 6221
	StateS222    State = 6222
	StateS223    State = 6223
)

// Forest 分段器（对应 Rust struct Forest）
/* 极值，四个极值构成一个 N, 连续三个 N 需要最多 10 个极值 */
type Forest struct {
	poles              []Pole
	state              State  // 最新分段状态，对应图谱中的编号
	withEntry          bool   // 是否设置进入段，如果设置中枢从下一段开始，否则从当前段开始
	withSignals        bool   // 是否输出买卖点
	segmentedIndex     []int  // 已分段的索引位置
	mergedFeaturePoles []Pole // 存放被合并的反向特征序列极值，生成新段时清空
}

// NewForest 对应 Rust Forest::new()
func NewForest() *Forest {
	return &Forest{state: StateNone, withEntry: true, withSignals: true}
}

// ForestWith 对应 Rust Forest::with(with_entry, with_signals)
func ForestWith(withEntry, withSignals bool) *Forest {
	return &Forest{state: StateNone, withEntry: withEntry, withSignals: withSignals}
}

// State 对应 Rust Forest::state()
func (f *Forest) State() State { return f.state }

// Step 森林漫步，寻找分段点（对应 Rust Forest::step）
func (f *Forest) Step(pole *Pole) {
	f.poles = append(f.poles, *pole)
	switch f.state {
	case StateNone:
		if len(f.poles) >= NPoleSize {
			// 寻找 N 再开始
			if f.searchStartPoint() {
				f.state = StateS0
			}
		}
	case StateS0:
		if f.hasFeatureGap(0) {
			f.state = StateS1
		} else {
			f.state = StateS2
		}
	case StateS1:
		if f.forward() {
			f.state = StateS11
			f.mergeN(nFirst)
			f.state = StateS0
		} else {
			f.state = StateS12
			// 如果已经多次合并且出现反向顶底分型，则线段结束于反向顶底位置
			f.checkFeatureReverse()
		}
	case StateS2:
		if f.forward() {
			f.state = StateS21
			f.mergeN(nFirst)
			f.state = StateS0
		} else {
			f.state = StateS22
		}
	case StateS12:
		if f.converge() {
			f.state = StateS121
			f.mergeN(nSecond)
			f.state = StateS1
		} else if f.hasFeatureGap(2) {
			f.state = StateS122
		} else if f.backward() {
			f.state = StateS124
			f.pushSegment()
			f.state = StateS0
		} else {
			f.state = StateS123
		}
	case StateS22:
		if f.converge() {
			if f.hasFeatureGap(2) {
				f.state = StateS221
				f.state = StateS1
			} else {
				f.state = StateS222
				f.state = StateS2
			}
			f.mergeN(nSecond)
		} else {
			f.pushSegment()
			f.state = StateS0
		}
	case StateS122:
		if f.hasFeatureGap(0) {
			f.state = StateS1221
		} else if f.converge() {
			f.state = StateS1222
		} else {
			f.mergeN(nSecond)
			if f.forward() {
				f.state = StateS1224
				f.mergeN(nFirst)
				f.state = StateS0
			} else {
				f.state = StateS1223
				f.state = StateS12
			}
		}
	case StateS123:
		if f.hasFeatureGap(0) {
			f.state = StateS1231
		} else if f.converge() {
			f.state = StateS1232
		} else {
			f.mergeN(nSecond)
			if f.forward() {
				f.state = StateS1234
				f.mergeN(nFirst)
				f.state = StateS0
			} else {
				f.state = StateS1233
				f.state = StateS22
			}
		}
	case StateS1221:
		if f.converge() {
			f.state = StateS12211
		} else if f.hasFeatureGap(4) {
			f.state = StateS12212
			f.mergeN(nSecond)
			f.state = StateS122
		} else if f.backward() {
			f.state = StateS12214
			f.pushSegment()
			f.mergeN(nFirst)
			f.state = StateS0
		} else {
			f.state = StateS12213
			f.mergeN(nSecond)
			f.state = StateS123
		}
	case StateS1231:
		if f.converge() {
			f.state = StateS12312
		} else {
			f.state = StateS12311
			f.pushSegment()
			f.mergeN(nFirst)
			f.state = StateS0
		}
	case StateS1232:
		if f.converge() {
			f.state = StateS12322
		} else {
			f.state = StateS12321
			f.pushSegment()
			f.mergeN(nFirst)
			f.state = StateS0
		}
	case StateS12211:
		if f.converge() {
			f.state = StateS122111
			f.mergeN(nThird)
			f.state = StateS1221
		} else {
			f.pushSegment()
			if f.hasFeatureGap(2) {
				f.state = StateS122112
				f.state = StateS122
			} else if f.backward() {
				f.state = StateS122114
				f.pushSegment()
				f.state = StateS0
			} else {
				f.state = StateS122113
				f.state = StateS123
			}
		}
	case StateS1222:
		if f.backward() {
			f.state = StateS12224
			f.pushSegment()
			f.mergeN(nFirst)
			f.state = StateS0
		} else if f.hasFeatureGap(4) {
			if f.converge() {
				f.state = StateS12221
			} else {
				f.state = StateS12222
				f.state = StateS122
				f.mergeN(nSecond)
			}
		} else {
			f.state = StateS12223
			f.mergeN(nSecond)
			f.state = StateS123
		}
	case StateS12221:
		if f.converge() {
			if f.hasFeatureGap(2) {
				f.state = StateS122211
				f.state = StateS1221
			} else {
				f.state = StateS122212
				f.state = StateS1222
			}
			f.mergeN(nThird)
		} else {
			f.state = StateS122213
			f.pushSegment()
			f.pushSegment()
			f.state = StateS0
		}
	case StateS12312:
		if f.forward() {
			f.state = StateS123124
			f.pushSegment()
			f.pushSegment()
			f.state = StateS0
		} else if f.converge() {
			f.state = StateS123121
			f.mergeN(nThird)
			f.state = StateS1231
		} else if f.hasFeatureGap(2) {
			f.state = StateS123122
			f.pushSegment()
			f.state = StateS122
		} else {
			f.state = StateS123123
			f.pushSegment()
			f.state = StateS123
		}
	case StateS12322:
		if f.converge() {
			if f.hasFeatureGap(2) {
				f.state = StateS123221
				f.state = StateS1231
			} else {
				f.state = StateS123222
				f.state = StateS1232
			}
			f.mergeN(nThird)
		} else {
			f.state = StateS123223
			f.pushSegment()
			f.pushSegment()
			f.state = StateS0
		}
	default:
	}
	if f.state == StateS0 { // 顺向创新高或新低后，将中阴极点去除
		f.mergedFeaturePoles = f.mergedFeaturePoles[:0]
	}
}

// hasFeatureGap 相邻两个同向笔有缺口，跳过 skip 个同向笔 Pole 数量, 跳过一个同向笔则 skip=2
func (f *Forest) hasFeatureGap(skip int) bool {
	first := f.lastPole(NPoleSize + skip)
	last := f.lastPole(1)
	if first == nil || last == nil {
		return false
	}
	if first.Edge == EdgePeak {
		return last.Value > first.Value
	}
	return last.Value < first.Value
}

func (f *Forest) lastPole(toEnd int) *Pole {
	idx := len(f.poles) - toEnd
	if idx < 0 || idx >= len(f.poles) {
		return nil
	}
	return &f.poles[idx]
}

// forward 第一个 N 方向顺势突破
func (f *Forest) forward() bool {
	if len(f.poles) < NPoleSize {
		return false
	}
	prev := &f.poles[NPoleSize-1]
	last := f.lastPole(1)
	if last == nil {
		return false
	}
	if prev.Edge == EdgePeak {
		return last.Value > prev.Value
	}
	return last.Value < prev.Value
}

// searchStartPoint 搜索第一段起点，向上段还是向下段，从第一个点开始还是从第二个点开始
// 如果搜索到返回 true, 并对起点进行必要的修正
func (f *Forest) searchStartPoint() bool {
	if f.hasFeatureGap(0) {
		f.poles = f.poles[1:] // poles.remove(0)
		return false
	}
	first := f.lastPole(NPoleSize)
	second := f.lastPole(NPoleSize - 1)
	last := f.lastPole(1)
	if first == nil || second == nil || last == nil {
		return false
	}
	found := false
	if first.Edge == EdgePeak {
		found = last.Value < second.Value
	} else {
		found = last.Value > second.Value
	}
	if found {
		f.poles = f.poles[len(f.poles)-NPoleSize:] // drain(0..len-4)
	}
	return found
}

// backward 第一个 N 逆势突破
func (f *Forest) backward() bool {
	if len(f.poles) == 0 {
		return false
	}
	first := &f.poles[0]
	last := f.lastPole(1)
	if last == nil {
		return false
	}
	if first.Edge == EdgePeak {
		return last.Value >= first.Value
	}
	return last.Value <= first.Value
}

// mergeN 合并第 n 个 N 为一笔, n 从 1 开始
func (f *Forest) mergeN(n int) {
	from := (n-1)*(NPoleSize-1) + 1
	to := from + 2
	drained := append([]Pole(nil), f.poles[from:to]...)
	f.poles = append(f.poles[:from], f.poles[to:]...)
	if n > 1 {
		f.mergedFeaturePoles = append(f.mergedFeaturePoles, drained...)
	}
}

// Indexes 对应 Rust Forest::indexes
func (f *Forest) Indexes() map[int]bool {
	result := make(map[int]bool, len(f.segmentedIndex)+2)
	for _, idx := range f.segmentedIndex {
		result[idx] = true
	}
	return result
}

// converge 最后 Point 落在左笔中, 被包含
func (f *Forest) converge() bool {
	prev := f.lastPole(3)
	last := f.lastPole(1)
	if prev == nil || last == nil {
		return false
	}
	if prev.Edge == EdgePeak {
		return prev.Value > last.Value
	}
	return prev.Value < last.Value
}

// pushSegment 将第一个 N 入段并移除
func (f *Forest) pushSegment() {
	if len(f.poles) > 0 {
		pole := &f.poles[0]
		if len(f.segmentedIndex) == 0 {
			f.segmentedIndex = append(f.segmentedIndex, pole.Index) // 段开始索引，避免首尾重复
		}
		f.poles = f.poles[NPoleSize-1:] // drain(..N_POLE_SIZE-1)
		if len(f.poles) > 0 {
			f.segmentedIndex = append(f.segmentedIndex, f.poles[0].Index) // 段结束索引
		}
	}
	f.mergedFeaturePoles = f.mergedFeaturePoles[:0]
}

// Pivots 按照分段进行内部中枢划分（对应 Rust Forest::pivots）
func (f *Forest) Pivots(poles []Pole) []Pivot {
	pivots := make([]Pivot, 0)
	lastSegmentedIndex := math.MaxInt
	tip := f.Tip()
	// 根据是否设置进入段，设定至少需要的极点数量
	minPoleSize := NPoleSize
	if f.withEntry {
		minPoleSize++
	}
	for index := 0; index < len(poles); index++ {
		pole := &poles[index]
		if lastSegmentedIndex == math.MaxInt {
			lastSegmentedIndex = index
		} else if pole.Segmented || (tip > 0 && pole.Index == tip) || index == len(poles)-1 {
			if (index - lastSegmentedIndex + 1) >= minPoleSize {
				pivots = append(pivots, f.findPivots(poles, lastSegmentedIndex, index)...)
			}
			lastSegmentedIndex = index
		}
	}
	return pivots
}

// findPivots 将段内的极点进行中枢划分
func (f *Forest) findPivots(poles []Pole, start, end int) []Pivot {
	pivots := make([]Pivot, 0)
	// 如果设置进入段，那中枢区间划分从第二笔开始，否则直接从第一笔开始
	i := start + 1
	for i+3 <= end {
		b, c, d, e := &poles[i], &poles[i+1], &poles[i+2], &poles[i+3]
		if !e.HasGap(b.Value) {
			newPivot := true
			if len(pivots) > 0 {
				last := &pivots[len(pivots)-1]
				if last.Converge(d, e) { // 中枢延申
					last.Poles = append(last.Poles, *d, *e)
					last.CheckExtended()
					newPivot = false
				} else if b.Index > last.End() { // 新中枢
					newPivot = true
				} else {
					newPivot = false
				}
			}
			if newPivot {
				// 第三类买卖点可以跌破或升破中枢的高高或低低点，但是中枢扩张时后续的极点不允许
				// 记录下第三类买卖点帮助后面区别对待
				contains3bs := len(pivots) > 0 && poles[i-1].Index == pivots[len(pivots)-1].End()
				pivots = append(pivots, Pivot{Poles: []Pole{*b, *c, *d, *e}, contains3bs: contains3bs})
			}
		}
		i += 2
	}
	// 中枢扩张为更高级别中枢检查
	for i := 0; len(pivots) > 1 && i <= len(pivots)-2; i++ {
		prev := &pivots[i]
		next := &pivots[i+1]
		if prev.expand(next) {
			prev.Extended = true
			next.Extended = true
		}
	}
	return pivots
}

/* Signals 根据极值和中枢寻找买卖点：
 * 1. 一类买卖点，在两个同向中枢后的分段点 segmented 处设置
 * 2. 二类买卖点，在一类买卖点之后的首个和分段点同向点处，根据最后一个中枢位置判定
 * 3. 三类买卖点，根据最后一个中枢对拉回中枢的极值点进行判定
 * 4. 二三买卖点可能重合
 * 5. 考虑类二买卖点?
 */
func (f *Forest) Signals(poles []Pole, pivots []Pivot) map[int]Signal {
	if !f.withSignals {
		return nil
	}
	tip := f.Tip()
	pivotIndex := 0
	segmentStart := math.MaxInt
	segmentStartIdx := math.MaxInt
	signals := make(map[int]Signal)

	for idx := 0; idx < len(poles); idx++ {
		pole := &poles[idx]
		segmented := pole.Segmented || (tip > 0 && pole.Index == tip)
		if segmented {
			if segmentStart != math.MaxInt {
				// 如果线段没有中枢但是笔数大于三笔，也设置一类买卖点（小级别）
				// 线段终结，如果是趋势终结，设置一类买卖点, 暂不考虑中枢扩展
				found := (idx - segmentStartIdx) > NPoleSize // 线段笔数5以上
				var lastPivot *Pivot
				if pivotIndex > 0 {
					prev := &pivots[pivotIndex-1]
					if prev.End() > segmentStart {
						found = false
						if pivotIndex > 1 {
							former := &pivots[pivotIndex-2]
							if former.lastEdge() == prev.lastEdge() && former.Start() > segmentStart && prev.End() < pole.Index {
								lastPivot = prev
								found = true
							}
						}
					}
				}
				if found {
					signals[pole.Index] = pole.Signal1()

					if idx+2 < len(poles) {
						next := &poles[idx+2]
						// 分段拐头后的第一个反向笔，检查二类买卖点，前一段可能没有中枢
						if lastPivot != nil {
							signals[next.Index] = next.Signal2By(lastPivot)
						} else {
							former := &poles[idx-2]
							prev := &poles[idx-1]
							// 本级别一类买卖点
							mockPivot := Pivot{Poles: []Pole{*former, *prev}}
							signals[next.Index] = next.Signal2By(&mockPivot)
						}
					}
				}
			}
			segmentStart = pole.Index
			segmentStartIdx = idx
		}

		if pivotIndex < len(pivots) {
			pivot := &pivots[pivotIndex]
			if pole.Index == pivot.End() {
				if idx+1 < len(poles) {
					next := &poles[idx+1]
					if signal, ok := next.Signal3By(pivot); ok {
						signals[next.Index] = signal
					}
				}
				if idx+2 < len(poles) {
					next := &poles[idx+2]
					if signal, ok := next.Signal3By(pivot); ok {
						signals[next.Index] = signal
					}
				}
				pivotIndex++
			}
		}
	}
	return signals
}

// Intermediate 返回中阴阶段被合并的 poles
func (f *Forest) Intermediate() []Pole {
	return append([]Pole(nil), f.mergedFeaturePoles...)
}

// Tip 最后虚段(未完成)的临时终结点
func (f *Forest) Tip() int {
	if f.state == StateNone {
		return 0
	}
	return f.poles[NPoleSize-1].Index
}

// checkFeatureReverse 特征序列具有反向顶底分型
func (f *Forest) checkFeatureReverse() bool {
	if len(f.mergedFeaturePoles) >= 4 {
		poles := append([]Pole(nil), f.mergedFeaturePoles...)
		poles = append(poles, f.poles[len(f.poles)-3:]...)
		sort.SliceStable(poles, func(i, j int) bool { return poles[i].Index < poles[j].Index })
		nf := NewForest()
		for i := range poles {
			nf.Step(&poles[i])
		}
		indexes := nf.Indexes()
		if len(indexes) > 0 {
			max := 0
			for k := range indexes {
				if k > max {
					max = k
				}
			}
			f.segmentedIndex = append(f.segmentedIndex, poles[0].Index)
			f.segmentedIndex = append(f.segmentedIndex, max)
			f.poles = append(f.poles[:0], nf.poles...)
			f.mergedFeaturePoles = append(f.mergedFeaturePoles[:0], nf.mergedFeaturePoles...)
			f.state = nf.state
			return true
		}
	}
	return false
}
