// finder.go — 中枢入口查找器（PivotFinder）。
// 对应 rust-chan/src/market.rs:1431-1625（Entry、PivotFinder、mark_signals）。
// 拆分自 market.go（架构评审候选 A）：同包移动，声明顺序与 Rust 一致，不改变任何行为。
package gochan

// Entry 对应 Rust struct Entry
type Entry struct {
	Entry   []Pole
	Pivot   *Pivot
	Signals map[int]Signal
}

// NewEntry 对应 Rust Entry::new
func NewEntry() *Entry {
	return &Entry{}
}

// AddSegment 对应 Rust Entry::add_segment
func (e *Entry) AddSegment(a, b *Pole) {
	e.Entry = append(e.Entry, *a, *b)
}

// SetPivot 对应 Rust Entry::set_pivot
func (e *Entry) SetPivot(pv *Pivot) {
	e.Pivot = pv
}

// AddSignal 对应 Rust Entry::add_signal
func (e *Entry) AddSignal(index int, signal Signal) {
	if e.Signals == nil {
		e.Signals = make(map[int]Signal)
	}
	e.Signals[index] = signal
}

// PopLastPivotPole 对应 Rust Entry::pop_last_pivot_pole
func (e *Entry) PopLastPivotPole() {
	if e.Pivot != nil {
		e.Pivot.Poles = e.Pivot.Poles[:len(e.Pivot.Poles)-1]
	}
}

// AddPivotPole 对应 Rust Entry::add_pivot_pole
func (e *Entry) AddPivotPole(pole *Pole) {
	if e.Pivot != nil {
		e.Pivot.Poles = append(e.Pivot.Poles, *pole)
	}
}

// PivotFinder 对应 Rust struct PivotFinder
type PivotFinder struct{}

// NewPivotFinder 对应 Rust PivotFinder::new
func NewPivotFinder() *PivotFinder { return &PivotFinder{} }

// finderStatus 对应 Rust enum Status（PivotFinder 内部状态）
type finderStatus int

const (
	finderNone  finderStatus = iota // Status::None
	finderA0                        // Status::A0
	finderPIVOT                     // Status::PIVOT
)

func getPole(poles []Pole, i int) *Pole {
	if i < 0 || i >= len(poles) {
		return nil
	}
	return &poles[i]
}

// Find 查找枢轴点（中枢）入口（对应 Rust PivotFinder::find）
func (pf *PivotFinder) Find(poles []Pole) []*Entry {
	if len(poles) < NPoleSize {
		return []*Entry{}
	}

	entries := []*Entry{}

	i := 0
	status := finderNone

loop:
	for i < len(poles) {
		switch status {
		case finderNone:
			a, b, d := getPole(poles, i), getPole(poles, i+1), getPole(poles, i+3)
			if a != nil && b != nil && d != nil {
				if !d.HasGap(a.Value) {
					a0 := NewEntry()
					a0.AddSegment(a, b)
					entries = append(entries, a0)
					status = finderA0
				}
			} else {
				break loop
			}
		case finderA0:
			a, b, c := getPole(poles, i), getPole(poles, i+1), getPole(poles, i+2)
			if a != nil && b != nil && c != nil {
				a0 := entries[len(entries)-1]
				d := getPole(poles, i+3)
				if d != nil {
					if d.HasGap(a.Value) {
						a0.AddSegment(b, c)
						i++
					} else {
						e := getPole(poles, i+4)
						if e != nil {
							if e.HasGap(b.Value) { // 反向 a0
								a0.AddSegment(b, c)
								n0 := NewEntry()
								n0.AddSegment(c, d)
								entries = append(entries, n0)
							} else { // 中枢
								pivot := &Pivot{Poles: []Pole{*a, *b, *c, *d}}
								a0.SetPivot(pivot)
								status = finderPIVOT
							}
							i += 2
						}
					}
				} else if c.Forward(a) {
					a0.AddSegment(b, c)
					break loop
				}
			}
		case finderPIVOT:
			b := getPole(poles, i+1)
			if b != nil {
				a0 := entries[len(entries)-1]
				pivot := a0.Pivot
				if signal, ok := b.Signal3By(pivot); ok {
					a0.AddSignal(b.Index, signal)
					a0.PopLastPivotPole()
					n0 := NewEntry()
					n0.AddSegment(&poles[i-1], &poles[i])
					i--
					entries = append(entries, n0)
					status = finderA0
				} else {
					a0.AddPivotPole(b)
				}
			}
		}
		i++
	}

	markSignals(entries)
	return entries
}

// markSignals 对应 Rust 自由函数 mark_signals
func markSignals(entries []*Entry) {
	var lastDD, lastGG float32
	var lastEdge Edge
	hasLastEdge := false
	bs1 := false
	for _, entry := range entries {
		if bs1 || len(entry.Entry) > NPoleSize {
			index := entry.Entry[len(entry.Entry)-1].Index
			var signal Signal
			if bs1 {
				if lastEdge == EdgePeak {
					signal = SignalBuy1
				} else {
					signal = SignalSell1
				}
			} else {
				if entry.Entry[len(entry.Entry)-1].Edge == EdgePeak {
					signal = SignalBuy1
				} else {
					signal = SignalSell1
				}
			}
			entry.AddSignal(index, signal)
			bs1 = false
		}
		var signals map[int]Signal
		if entry.Pivot != nil {
			pivot := entry.Pivot
			pivotLastEdge := pivot.lastEdge()
			pivot.CheckExtended()
			entryLen := len(entry.Entry)
			if entryLen >= NPoleSize {
				pb := &entry.Entry[entryLen-2]
				if len(pivot.Poles) >= 3 {
					a, b, c := &pivot.Poles[0], &pivot.Poles[1], &pivot.Poles[2]
					if b.HasGap(pb.Value) && c.Forward(a) {
						var bs1Sig, bs3Sig Signal
						if c.Edge == EdgeTrough {
							bs1Sig, bs3Sig = SignalBuy1, SignalSell3
						} else {
							bs1Sig, bs3Sig = SignalSell1, SignalBuy3
						}
						if signals == nil {
							signals = make(map[int]Signal)
						}
						signals[c.Index] = bs1Sig
						signals[b.Index] = bs3Sig
					}
				}
			}

			if hasLastEdge {
				if pivotLastEdge == lastEdge &&
					(pivot.Highest(true) < lastDD || pivot.Lowest(true) > lastGG) {
					bs1 = true
				} else {
					lastEdge = pivot.lastEdge()
					lastGG = pivot.Highest(true)
					lastDD = pivot.Lowest(true)
				}
			} else {
				lastEdge = pivotLastEdge
				lastGG = pivot.Highest(true)
				lastDD = pivot.Lowest(true)
				hasLastEdge = true
			}
		}
		for index, signal := range signals {
			entry.AddSignal(index, signal)
		}
	}
}
