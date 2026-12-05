// api.go — gochan 的结构化 Go API（非 TDX 语义）。
//
// Tdx* 三个入口保留通达信的 float32 缓冲区 + mode 整数语义，用于与 rust-chan
// lib.rs 逐行对照；Go 程序请使用 Mode + Analyze：输入 high/low 切片，
// 直接拿到结构化的极点、中枢与买卖点，不需要预分配输出缓冲区、
// 也不需要了解 mode 的千位/百位/十位/个位打包规则。
//
// Analyze 是 Market → Tracer → Forest → zigzag 整条流水线之上的薄 adapter：
// 不引入新行为，所有计算仍由 golden 等价测试（golden_test.go）覆盖的实现承担。
package gochan

// Mode 结构化分析配置，对应 Rust ZigzagConfig 对 mode 整数的拆包结果。
//
// 零值 Mode{Bi:{}, Kind:PivotModeBI, WithEntry:false, WithSignals:false}
// 中 WithEntry/WithSignals 与 TDX 默认语义（均为 true）不同；
// 需要 TDX 默认行为时使用 DefaultMode。
type Mode struct {
	Bi          BiMode    // 分笔模式：Cigao 次高成笔 / Quekou 缺口突破成笔
	Kind        PivotMode // 中枢级别：PivotModeBI 笔 / PivotModeDUAN 段 / PivotModeTREND 走势
	WithEntry   bool      // 是否设置进入段（中枢从下一段 vs 当前段开始）
	WithSignals bool      // 是否计算买卖点
}

// DefaultMode 返回与 TDX 默认语义一致的 Mode：严格笔 + 指定级别 + 进入段 + 买卖点。
func DefaultMode(kind PivotMode) Mode {
	return Mode{Bi: BiMode{}, Kind: kind, WithEntry: true, WithSignals: true}
}

// Result Analyze 的结构化结果，字段取自所请求级别（Mode.Kind）的 Zigzag。
type Result struct {
	// Poles 笔级极点全集（含 Segmented 段极点 / Trended 趋势极点 / TrendUpgraded 标记），
	// 对应 ZigzagResult.Spins
	Poles []Pole
	// Intermediate 中阴阶段被合并的反向特征序列极点，对应 Zigzag.Intermediate
	Intermediate []Pole
	// Pivots 所请求级别 Kind 的中枢划分，对应该级别 Zigzag.Pivots
	Pivots []Pivot
	// Signals 买卖点：K线索引 → 信号（Mode.WithSignals 为 false 时为 nil）
	Signals map[int]Signal
	// State 分段状态（对应图谱编号，见 State 常量）
	State State
	// Tip 最后虚段（未完成段）的临时终结点 K线索引
	Tip int
}

// Analyze 对 high/low 两组等长 K 线序列做缠论分析（只读输入，不修改调用方切片）。
//
// 级别语义（与 TdxPivot 一致）：
//   - Kind=PivotModeBI：Pivots/Signals/State/Tip 取笔中枢（bi_zigzag）
//   - Kind=PivotModeDUAN：取段中枢（duan_zigzag），Poles 仍为笔级极点全集
//   - Kind=PivotModeTREND：取走势中枢（trend_zigzag）
func Analyze(mode Mode, high, low []float32) *Result {
	if len(high) != len(low) {
		panic("gochan: high/low length mismatch")
	}
	if len(high) == 0 {
		panic("gochan: empty input")
	}
	market := MarketWithBiMode(len(high), high, low, mode.Bi)
	zr := market.Zigzag(mode.Kind, mode.WithSignals, mode.WithEntry)
	var zz *Zigzag
	switch mode.Kind {
	case PivotModeBI:
		zz = zr.BiZigzag
	case PivotModeDUAN:
		zz = zr.DuanZigzag
	default:
		zz = zr.TrendZigzag
	}
	return &Result{
		Poles:        zr.Spins,
		Intermediate: zz.Intermediate,
		Pivots:       zz.Pivots,
		Signals:      zz.Signals,
		State:        zz.State,
		Tip:          zz.Tip,
	}
}
