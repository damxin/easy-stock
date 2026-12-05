// zigzag.go — 笔/段/趋势三级中枢编排。
// 对应 rust-chan/src/market.rs:1296-1429（ZigzagResult、PivotMode、zigzag()、
// zigzag_internal()、Signals、Zigzag）。
// 拆分自 market.go（架构评审候选 A）：同包移动，声明顺序与 Rust 一致，不改变任何行为。
package gochan

// ZigzagResult 对应 Rust struct ZigzagResult
type ZigzagResult struct {
	Spins       []Pole
	BiZigzag    *Zigzag
	DuanZigzag  *Zigzag
	TrendZigzag *Zigzag
}

// NewZigzagResult 对应 Rust ZigzagResult::new
func NewZigzagResult() ZigzagResult {
	return ZigzagResult{}
}

// PivotMode 中枢划分级别，按笔、段或走势进行划分
type PivotMode int

const (
	PivotModeBI PivotMode = iota
	PivotModeDUAN
	PivotModeTREND
)

// NewPivotMode 对应 Rust PivotMode::new
// {0 - 笔中枢, 1 - 段中枢, 2 - 走势中枢}
func NewPivotMode(mode int) PivotMode {
	switch mode % 100 / 10 {
	case 1:
		return PivotModeDUAN
	case 2:
		return PivotModeTREND
	default:
		return PivotModeBI
	}
}

// IsBi 对应 Rust PivotMode::is_bi
func (m PivotMode) IsBi() bool { return m == PivotModeBI }

// IsDuan 对应 Rust PivotMode::is_duan
func (m PivotMode) IsDuan() bool { return m == PivotModeDUAN }

// IsTrend 对应 Rust PivotMode::is_trend
func (m PivotMode) IsTrend() bool { return m == PivotModeTREND }

// zigzag 根据小级别的极值信息和中枢模式进行中枢划分和买卖信号识别
// 根据需要从笔中枢逐步升级至段中枢和走势中枢（对应 Rust 自由函数 zigzag）
func zigzag(spins []Pole, mode PivotMode, withSignals, withEntry bool) ZigzagResult {
	zz := NewZigzagResult()
	forest, pivots, signals, intermediate := zigzagInternal(withSignals, withEntry, spins)
	zz.BiZigzag = &Zigzag{Intermediate: intermediate, Pivots: pivots, Signals: signals, State: forest.State(), Tip: forest.Tip()}
	if mode != PivotModeBI {
		tip := forest.Tip()
		segments := make([]Pole, 0)
		for _, pole := range spins {
			if pole.Segmented || (tip > 0 && pole.Index == tip) {
				p := pole
				p.Segmented = false
				segments = append(segments, p)
			}
		}
		forest, pivots, signals, intermediate := zigzagInternal(withSignals, withEntry, segments)
		zz.DuanZigzag = &Zigzag{Intermediate: intermediate, Pivots: pivots, Signals: signals, State: forest.State(), Tip: forest.Tip()}
		segmentedIndexes := make(map[int]bool)
		for _, p := range segments {
			if p.Segmented {
				segmentedIndexes[p.Index] = true
			}
		}
		for i := range spins {
			if segmentedIndexes[spins[i].Index] {
				spins[i].Trended = true
			}
			if spins[i].Index == tip {
				spins[i].Segmented = true
			}
		}
		if mode != PivotModeDUAN {
			tip := forest.Tip()
			segments2 := make([]Pole, 0)
			for _, pole := range segments {
				if pole.Segmented || (tip > 0 && pole.Index == tip) {
					p := pole
					p.Segmented = false
					segments2 = append(segments2, p)
				}
			}
			forest2, pivots2, signals2, intermediate2 := zigzagInternal(withSignals, withEntry, segments2)
			segmentedIndexes2 := make(map[int]bool)
			for _, p := range segments2 {
				if p.Segmented {
					segmentedIndexes2[p.Index] = true
				}
			}
			for i := range spins {
				if segmentedIndexes2[spins[i].Index] {
					spins[i].TrendUpgraded = true
				}
				if spins[i].Index == tip {
					spins[i].Trended = true
				}
			}
			zz.TrendZigzag = &Zigzag{Intermediate: intermediate2, Pivots: pivots2, Signals: signals2, State: forest2.State(), Tip: forest2.Tip()}
		}
	}
	zz.Spins = spins
	return zz
}

// zigzagInternal 对应 Rust 自由函数 zigzag_internal
func zigzagInternal(withSignals, withEntry bool, spins []Pole) (Forest, []Pivot, map[int]Signal, []Pole) {
	forest := *ForestWith(withEntry, withSignals)
	for i := range spins {
		forest.Step(&spins[i])
	}
	indexes := forest.Indexes()
	for i := range spins {
		if indexes[spins[i].Index] {
			spins[i].Segmented = true
		}
	}
	pivots := forest.Pivots(spins)
	signals := forest.Signals(spins, pivots)
	intermediate := forest.Intermediate()
	return forest, pivots, signals, intermediate
}

// Signals 买卖点集合（对应 Rust type Signals = HashMap<usize, Signal>）
type SignalsMap = map[int]Signal

// Zigzag 对应 Rust struct Zigzag
type Zigzag struct {
	Intermediate []Pole
	Pivots       []Pivot
	Signals      map[int]Signal
	State        State
	Tip          int // 最后段的临时终结点
}
