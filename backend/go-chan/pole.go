// pole.go — 极点（Pole）、方向（Edge）与买卖点信号（Signal）。
// 对应 rust-chan/src/market.rs:86-110（Edge）、799-811（Signal）、812-885（Pole）。
// 拆分自 market.go（架构评审候选 A）：同包移动，声明顺序与 Rust 一致，不改变任何行为。
package gochan

// Edge 极点方向（对应 Rust enum Edge）
type Edge int8

const (
	EdgePeak   Edge = 1  // PEAK
	EdgeTrough Edge = -1 // TROUGH
)

// EdgeFrom 对应 Rust impl From<bool> for Edge：向上笔的起点是谷
func EdgeFrom(up bool) Edge {
	if up {
		return EdgeTrough
	}
	return EdgePeak
}

// Oppsite 对应 Rust Edge::oppsite
func (e Edge) Oppsite() Edge {
	if e == EdgePeak {
		return EdgeTrough
	}
	return EdgePeak
}

// Signal 买卖点信号（对应 Rust enum Signal，数值保持一致）
type Signal int

const (
	SignalBuy1   Signal = 1
	SignalSell1  Signal = -1
	SignalBuy2   Signal = 2
	SignalBuy22  Signal = 22
	SignalSell22 Signal = -22
	SignalSell2  Signal = -2
	SignalBuy3   Signal = 3
	SignalSell3  Signal = -3
	SignalBuy23  Signal = 23
	SignalSell23 Signal = -23
)

// Pole 极点（对应 Rust struct Pole）
type Pole struct {
	Index         int
	Edge          Edge
	Value         float32
	Segmented     bool // 段极点
	Trended       bool // 趋势极点
	TrendUpgraded bool // 更大级别趋势极点
}

// SimplePole 对应 Rust Pole::simple
func SimplePole(index int, edge Edge) Pole {
	return NewPole(index, edge, 0, false)
}

// NewPole 对应 Rust Pole::new
func NewPole(index int, edge Edge, value float32, segmented bool) Pole {
	return Pole{
		Index:     index,
		Edge:      edge,
		Value:     value,
		Segmented: segmented,
	}
}

// HasGap 对于 N 线段，有极点 a,b,c,d,e, 使用极值 b 和 e(self) 判断两个特征笔之间是否有缺口
// return true if there is a gap, false if bc and be overlap
func (p *Pole) HasGap(b float32) bool {
	if p.Edge == EdgePeak {
		return p.Value < b
	}
	return p.Value > b
}

// Signal3By 对应 Rust Pole::signal3_by
func (p *Pole) Signal3By(pv *Pivot) (Signal, bool) {
	if p.Edge == EdgePeak {
		if p.Value < pv.Low() {
			return SignalSell3, true
		}
		return 0, false
	}
	if p.Value > pv.High() {
		return SignalBuy3, true
	}
	return 0, false
}

// Signal1 对应 Rust Pole::signal1
func (p *Pole) Signal1() Signal {
	if p.Edge == EdgePeak {
		return SignalSell1
	}
	return SignalBuy1
}

// Signal2By 对应 Rust Pole::signal2_by
func (p *Pole) Signal2By(pv *Pivot) Signal {
	if p.Edge == EdgePeak {
		if p.Value < pv.Low() {
			return SignalSell23
		}
		return SignalSell2
	}
	if p.Value > pv.High() {
		return SignalBuy23
	}
	return SignalBuy2
}

// Signal2 对应 Rust Pole::signal2
func (p *Pole) Signal2() Signal {
	if p.Edge == EdgePeak {
		return SignalSell2
	}
	return SignalBuy2
}

// Forward 继续新低或新高（对应 Rust Pole::forward）
func (p *Pole) Forward(prevPole *Pole) bool {
	if p.Edge != prevPole.Edge {
		return false
	}
	if p.Edge == EdgePeak {
		return p.Value > prevPole.Value
	}
	return p.Value < prevPole.Value
}
