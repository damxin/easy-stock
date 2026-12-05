// pivot.go — 中枢（Pivot）与 N 结构常量。
// 对应 rust-chan/src/market.rs:166-252（Pivot 及 N_POLE_SIZE/N_FIRST/... 常量）。
// 拆分自 market.go（架构评审候选 A）：同包移动，声明顺序与 Rust 一致，不改变任何行为。
package gochan

// 一个 N 需要 a, b, c, d 四个极值，最多需要三个 N
const (
	NPoleSize = 4
	nFirst    = 1 // 第一个 N
	nSecond   = 2
	nThird    = 3
)

// Pivot 中枢（对应 Rust struct Pivot）
type Pivot struct {
	Poles       []Pole
	Extended    bool
	contains3bs bool // 是否包含第三类买卖点，两个中枢重叠排除第三类买卖点的重叠
}

// Start 对应 Rust Pivot::start
func (pv *Pivot) Start() int { return pv.Poles[0].Index }

// End 对应 Rust Pivot::end
func (pv *Pivot) End() int { return pv.Poles[len(pv.Poles)-1].Index }

// PreEnd 对应 Rust Pivot::pre_end
func (pv *Pivot) PreEnd() int { return pv.Poles[len(pv.Poles)-2].Index }

// Converge 回落笔的 pole 极值，是否在中枢内（对应 Rust Pivot::converge）
func (pv *Pivot) Converge(d, e *Pole) bool {
	if e.Edge == EdgeTrough {
		return e.Value <= pv.High() && d.Value >= pv.Low()
	}
	return e.Value >= pv.Low() && d.Value <= pv.High()
}

// Reverse 回落笔的 pole 极值，是否反穿中枢（对应 Rust Pivot::reverse）
func (pv *Pivot) Reverse(d, e *Pole) bool {
	if e.Edge == EdgeTrough {
		return e.Value < pv.Low() && d.Value >= pv.Low()
	}
	return e.Value > pv.High() && d.Value <= pv.High()
}

// High 中枢 ZG = min(g1, g2)，只需取前面四个极值进行判定
func (pv *Pivot) High() float32 {
	min := float32(0)
	found := false
	n := len(pv.Poles)
	if n > 4 {
		n = 4
	}
	for i := 0; i < n; i++ {
		p := &pv.Poles[i]
		if p.Edge == EdgePeak {
			if !found || totalCmp(p.Value, min) < 0 {
				min = p.Value
				found = true
			}
		}
	}
	if !found {
		panic("Pivot::high: no PEAK pole")
	}
	return min
}

// Low 中枢 ZD = max(d1, d2)，只需取前面四个极值进行判定
func (pv *Pivot) Low() float32 {
	max := float32(0)
	found := false
	n := len(pv.Poles)
	if n > 4 {
		n = 4
	}
	for i := 0; i < n; i++ {
		p := &pv.Poles[i]
		if p.Edge == EdgeTrough {
			if !found || totalCmp(p.Value, max) > 0 {
				max = p.Value
				found = true
			}
		}
	}
	if !found {
		panic("Pivot::low: no TROUGH pole")
	}
	return max
}

// expand 中枢扩张判定（对应 Rust Pivot::expand）
func (pv *Pivot) expand(next *Pivot) bool {
	return (next.High() < pv.Low() && next.Highest(true) >= pv.Lowest(false)) ||
		(next.Low() > pv.High() && next.Lowest(true) <= pv.Highest(false))
}

// merge 对应 Rust Pivot::merge
func (pv *Pivot) merge(next Pivot) {
	pv.Poles = append(pv.Poles, next.Poles...)
}

// Highest 中枢 GG，判定中枢扩张时排除第三类买卖点
func (pv *Pivot) Highest(skip3bs bool) float32 {
	skip := 0
	if skip3bs && pv.contains3bs {
		skip = 2
	}
	max := float32(0)
	found := false
	for i := skip; i < len(pv.Poles); i++ {
		p := &pv.Poles[i]
		if p.Edge == EdgePeak {
			if !found || totalCmp(p.Value, max) > 0 {
				max = p.Value
				found = true
			}
		}
	}
	if !found {
		panic("Pivot::highest: no PEAK pole")
	}
	return max
}

// Lowest 中枢 DD，判定中枢扩张时排除第三类买卖点
func (pv *Pivot) Lowest(skip3bs bool) float32 {
	skip := 0
	if skip3bs && pv.contains3bs {
		skip = 2
	}
	min := float32(0)
	found := false
	for i := skip; i < len(pv.Poles); i++ {
		p := &pv.Poles[i]
		if p.Edge == EdgeTrough {
			if !found || totalCmp(p.Value, min) < 0 {
				min = p.Value
				found = true
			}
		}
	}
	if !found {
		panic("Pivot::lowest: no TROUGH pole")
	}
	return min
}

func (pv *Pivot) lastEdge() Edge {
	return pv.Poles[len(pv.Poles)-1].Edge
}

// CheckExtended 对应 Rust Pivot::check_extended
func (pv *Pivot) CheckExtended() {
	if !pv.Extended && len(pv.Poles) >= NPoleSize*3-2 {
		pv.Extended = true
	}
}

// Forward 对应 Rust Pivot::forward
func (pv *Pivot) Forward(f *Pole) bool {
	if pv.lastEdge() == EdgePeak {
		return f.Edge == EdgePeak && f.Value > pv.Highest(true)
	}
	return f.Edge == EdgeTrough && f.Value < pv.Lowest(true)
}
