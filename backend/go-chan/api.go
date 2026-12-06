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
	// Strokes 分笔器输出的笔序列（含进行中的尾笔，Done()==false 者未完成）。
	// 纯新增字段：供背驰（AnalyzeBeichi）等下游模块使用，不影响 Tdx* 语义
	Strokes []Stroke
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
		Strokes:      market.Tracer.Strokes,
	}
}

// BeichiOptions 背驰检测配置，对应 chanlun_pine 的 "MACD / 背驰" 输入参数组。
// 零值不可用，请用 DefaultBeichiOptions()。
type BeichiOptions struct {
	MacdFast           int     // MACD 快线 EMA 周期（pine 默认 12）
	MacdSlow           int     // MACD 慢线 EMA 周期（pine 默认 26）
	MacdSignal         int     // MACD 信号线 EMA 周期（pine 默认 9）
	AreaRatioThreshold float32 // 面积比阈值，< 此值判定背驰（pine 默认 0.8）
	AbsoluteArea       bool    // true = 逐柱 |柱| 累加；false = 代数面积后取绝对值（pine 默认）
}

// DefaultBeichiOptions 与 chanlun_pine 默认参数一致的背驰配置。
func DefaultBeichiOptions() BeichiOptions {
	return BeichiOptions{MacdFast: 12, MacdSlow: 26, MacdSignal: 9, AreaRatioThreshold: DefaultAreaRatioThreshold}
}

// BeichiResult AnalyzeBeichi 的结果。
// Strokes 是参与判定的已完成笔列表，信号里的 StrokeIdx/RefStrokeIdx 均指向它。
type BeichiResult struct {
	Strokes       []Stroke       // 已完成（Done）的笔，信号的索引基准
	Trend         []BeiChiSignal // 趋势背驰：跨中枢的同向趋势笔力度衰竭（pine 默认显示）
	Consolidation []BeiChiSignal // 盘整背驰：中枢内部隔一笔的同向笔力度衰竭（pine 默认关闭）
}

// AnalyzeBeichi 在 Analyze 之上叠加 MACD 背驰检测（纯新增入口，不触碰 Tdx*/Analyze）。
//
// 语义说明：
//   - 笔/中枢用 go-chan 自有结构（Tracer 笔 + Forest 中枢），信号位置与
//     chanlun_pine 不逐点对齐——两边的笔集合与中枢延伸语义本就不同
//   - Mode.Kind=DUAN/TREND 时中枢升级为段/走势中枢，"趋势笔"语义随之放大级别
//   - 只吃 high/low 的 Analyze 无法算 MACD（基于收盘价），故为独立入口
func AnalyzeBeichi(mode Mode, high, low, close []float32, opts BeichiOptions) *BeichiResult {
	if len(high) != len(low) || len(high) != len(close) {
		panic("gochan: high/low/close length mismatch")
	}
	if len(high) == 0 {
		panic("gochan: empty input")
	}
	if opts.MacdFast <= 0 || opts.MacdSlow <= 0 || opts.MacdSignal <= 0 {
		def := DefaultBeichiOptions()
		if opts.MacdFast <= 0 {
			opts.MacdFast = def.MacdFast
		}
		if opts.MacdSlow <= 0 {
			opts.MacdSlow = def.MacdSlow
		}
		if opts.MacdSignal <= 0 {
			opts.MacdSignal = def.MacdSignal
		}
	}
	if opts.AreaRatioThreshold <= 0 {
		opts.AreaRatioThreshold = DefaultAreaRatioThreshold
	}

	base := Analyze(mode, high, low)
	strokes := make([]Stroke, 0, len(base.Strokes))
	for i := range base.Strokes {
		if base.Strokes[i].Done() {
			strokes = append(strokes, base.Strokes[i])
		}
	}
	hist := macdHistSeries(close, opts.MacdFast, opts.MacdSlow, opts.MacdSignal)
	return &BeichiResult{
		Strokes:       strokes,
		Trend:         detectTrendBeiChi(strokes, base.Pivots, hist, opts.AreaRatioThreshold, opts.AbsoluteArea),
		Consolidation: detectConsolidationBeiChi(strokes, base.Pivots, hist, opts.AreaRatioThreshold, opts.AbsoluteArea),
	}
}
