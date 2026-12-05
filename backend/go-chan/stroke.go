// stroke.go — 笔（Stroke）与分笔模式（BiMode）。
// 对应 rust-chan/src/market.rs:5-84（STEPS / Stroke / BiMode / impl Stroke）。
// 拆分自 market.go（架构评审候选 A）：同包移动，声明顺序与 Rust 一致，不改变任何行为。
package gochan

// Steps: 一笔所需的最少合并后 K 线数量（Rust STEPS）
const Steps = 5

// Stroke 笔（对应 Rust 的 Stroke）
type Stroke struct {
	Index    int
	High     float32
	Low      float32
	Up       bool
	Count    int
	EndIndex int
}

// BiMode 分笔模式
type BiMode struct {
	Cigao  bool // 次高成笔
	Quekou bool // 缺口突破直接成笔
}

// NewBiMode 对应 Rust BiMode::new(mode)
// bi_mode 千位拆分：默认严格笔 1，+次高成笔 2，+缺口突破 4，值相加组合
func NewBiMode(mode int) BiMode {
	return BiMode{
		Cigao:  mode/1000&2 == 2,
		Quekou: mode/1000&4 == 4,
	}
}

// NewStroke 对应 Rust Stroke::new
func NewStroke(index int, high, low float32, up bool) Stroke {
	initCount := 2
	if index == 0 {
		initCount = 1
	}
	return Stroke{
		Index:    index,
		High:     high,
		Low:      low,
		Up:       up,
		Count:    initCount,
		EndIndex: index + initCount - 1,
	}
}

// SampleStroke 对应 Rust Stroke::sample
func SampleStroke(index int, high, low float32, count int, up bool) Stroke {
	return Stroke{
		Index:    index,
		High:     high,
		Low:      low,
		Up:       up,
		Count:    count,
		EndIndex: index + count - 1,
	}
}

// Value 对应 Rust Stroke::value
func (s *Stroke) Value() float32 {
	if s.Up {
		return s.High
	}
	return s.Low
}

// Start 对应 Rust Stroke::start（笔起点值：向上笔取 low，向下笔取 high）
func (s *Stroke) Start() float32 {
	if s.Up {
		return s.Low
	}
	return s.High
}

// Stop 对应 Rust Stroke::stop（笔终点值：向上笔取 high，向下笔取 low）
func (s *Stroke) Stop() float32 {
	if s.Up {
		return s.High
	}
	return s.Low
}

// Done 对应 Rust Stroke::done
func (s *Stroke) Done() bool { return s.Count >= Steps }
