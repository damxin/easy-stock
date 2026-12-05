// Package gochan 是 rust-chan (zen_stock) 缠论引擎的一比一 Go 移植。
// 各概念模块拆分自本文件（架构评审候选 A）：stroke（笔）、pole（极点/信号）、
// pivot（中枢）、forest（分段器）、tracer（分笔器）、zigzag（三级编排）、
// finder（中枢入口查找）、numeric（数值辅助）；chan.go 为 TDX 计算入口，
// api.go 为结构化 Go API。
//
// market.go — 行情与 K 线包含合并（Market）。
// 对应 rust-chan/src/market.rs:1073-1294（Market、get_prev_value、K线合并、
// zigzag 入口、stain_duan）。
package gochan

// Market 市场行情数据（对应 Rust struct Market）
type Market struct {
	High        []float32
	Low         []float32
	Len         int
	MergedIndex []int8       // 合并关系
	FxIndexes   map[int]int8 // 顶底分型位置
	Tracer      Tracer
}

// getPrevValue 根据合并关系获取前笔高低值
//
// 参数说明：
//
//	values: 价格数组（最高价或最低价）
//	index: K线合并关系数组，元素的值表示该K线属于哪一个合并段（负值表示合并段顶点，绝对值递增）
//	i: 当前K线索引
//	up: 方向（true为向上，false为向下）
//
// 返回值：合并方向上（向上取高点、向下取低点）的前笔高低值
func getPrevValue(values []float32, index []int8, i int, up bool) float32 {
	// 初始化当前值为当前K线对应的值
	value := values[i]
	// 当前K线的合并标记
	lastMi := index[i]
	// 从当前K线向前遍历
	for j := i; j >= 0; j-- {
		// 如果遇到合并关系标记为负值（新合并段）或者标记大于上次的标记（已经离开当前合并段），则停止
		if index[j] < 0 || index[j] > lastMi {
			break
		}
		currValue := values[j]
		// 根据方向更新值：若为向上，则取更高值；若为向下，则取更低值
		if (currValue > value && up) || (currValue < value && !up) {
			value = currValue
		}
		// 更新合并标记
		lastMi = index[j]
	}
	return value
}

// NewMarket 对应 Rust Market::new
func NewMarket(length int, high, low []float32) *Market {
	return MarketWithBiMode(length, high, low, BiMode{})
}

// MarketWithBiMode 对应 Rust Market::with_bi_mode
func MarketWithBiMode(length int, high, low []float32, biMode BiMode) *Market {
	result := &Market{
		High:        high,
		Low:         low,
		Len:         length,
		MergedIndex: make([]int8, length),                // 创建一个长度为 len 的数组，所有元素初始化为 -1
		Tracer:      *TracerWithBiMode(length/7, biMode), // 根据笔模式，初始容量为 len/7
		FxIndexes:   make(map[int]int8),                  // 创建空的分型位置字典
	}
	for i := range result.MergedIndex {
		result.MergedIndex[i] = -1
	}

	// 执行 K 线合并
	result.merge()
	// 遍历 tracer 中的所有笔（除第一笔外，因为第一笔 index 为 0 不处理）进行处理
	for i := range result.Tracer.Strokes {
		s := &result.Tracer.Strokes[i]
		if s.Index == 0 {
			continue // 跳过第一笔（初始笔）
		}
		if s.Up {
			// 对于向上笔，计算其前向下方向的最低点（limit）作为阈值
			limit := getPrevValue(result.High, result.MergedIndex, s.Index-1, !s.Up)
			if s.High > limit {
				// 如果当前向上笔的高点突破了阈值，则在分型位置字典中将其乘以2（表示强势）
				if v, ok := result.FxIndexes[s.Index]; ok {
					result.FxIndexes[s.Index] = v * 2
				}
			}
		} else {
			// 对于向下笔，计算其前向上方向的最高点（limit）作为阈值
			limit := getPrevValue(result.Low, result.MergedIndex, s.Index-1, !s.Up)
			if s.Low < limit {
				// 如果当前向下笔的低点突破了阈值，则在分型位置字典中将其乘以2（表示强势）
				if v, ok := result.FxIndexes[s.Index]; ok {
					result.FxIndexes[s.Index] = v * 2
				}
			}
		}
	}
	return result
}

// Strokes 对应 Rust Market::strokes
func (m *Market) Strokes() []Stroke { return m.Tracer.Strokes }

func (m *Market) getPrevHigh(i int, up bool) float32 {
	return getPrevValue(m.High, m.MergedIndex, i, up)
}

func (m *Market) getPrevLow(i int, up bool) float32 {
	return getPrevValue(m.Low, m.MergedIndex, i, up)
}

// merge 使用分笔器合并K线并寻找笔顶底（对应 Rust Market::merge）
func (m *Market) merge() {
	// 确定第一根K线的方向：通过比较初始两根K线的高低点来确定
	initHigh := m.High[0]
	initLow := m.Low[0]
	up := true // 初始假设为向上

	// 寻找第二个K线，直到出现不包含的情况，从而确定方向（上升或下降）
	for i := 1; i < m.Len; i++ {
		if m.High[i] > initHigh && m.Low[i] > initLow {
			// 第二根K线高点和低点都高于第一根，则为上升
			break
		} else if m.High[i] < initHigh && m.Low[i] < initLow {
			up = false // 第二根K线高点和低点都低于第一根，则为下降
			break
		}
	}
	// 初始化分型记录器，添加第一根K线作为起始笔
	m.Tracer.Update(0, m.High[0], m.Low[0], up, false, false)

	// 遍历每一根K线（从索引1开始）
	for i := 1; i < m.Len; i++ {
		currHigh := m.High[i]
		currLow := m.Low[i]
		// 获取前一K线的有效高点（即经过合并后的前一K线）
		prevHigh := m.getPrevHigh(i-1, up) // 方向为当前方向，因为当前笔还在延续
		prevLow := m.getPrevLow(i-1, up)
		merged := false // 标记当前K线是否与前一K线产生包含关系
		gap := false    // 标记当前是否形成跳空缺口

		// 使用模式匹配判断当前K线与前一有效K线的关系：
		// 上升：当前K线的high和low都高于前一有效K线的high和low？
		// 下降：当前K线的high和low都低于前一有效K线的high和low？
		// 否则就是包含关系
		switch {
		case totalCmp(currHigh, prevHigh) > 0 && totalCmp(currLow, prevLow) > 0:
			// 当前K线完全在上一K线上方：上升
			// 如果之前是下降笔，则遇到此K线表示下降笔结束，向上转折，记录分型（前一K线为底分型）
			if !up {
				// 记录分型位置（底分型）
				m.FxIndexes[i-1] = -1 // 底分型标记为-1
			}
			up = true // 当前为上升笔
			// 检查是否形成缺口（当前K线最低价大于前一有效高点的最高价）
			gap = currLow > prevHigh
		case totalCmp(currHigh, prevHigh) < 0 && totalCmp(currLow, prevLow) < 0:
			// 当前K线完全在上一K线下方：下降
			// 如果之前是上升笔，则遇到此K线表示上升笔结束，向下转折，记录分型（前一K线为顶分型）
			if up {
				m.FxIndexes[i-1] = 1 // 顶分型标记为1
			}
			up = false // 当前为下降笔
			// 检查是否形成缺口（当前K线最高价小于前一有效低点的最低价）
			gap = currHigh < prevLow
		default:
			// 包含关系：当前K线的高点不高、低点不低（或者高点不低、低点不高等）
			merged = true // 标记包含
			// 在合并关系中，如果前一K线已被合并（合并关系标记大于0），则继续合并
			if m.MergedIndex[i-1] < 0 {
				m.MergedIndex[i-1]++ // ？这个逻辑需要再看
			}
			m.MergedIndex[i] = m.MergedIndex[i-1] + 1 // 当前K线的合并级数等于前一级数+1

			// 包含处理规则：上升时需要将两根K线的最高点合并保留两者最高点，最低点也取最高点
			// 下降时则取两者高点最小值，低点最小值
			// 这里重新计算当前K线的high和low值，按照包含规则合并
			if up {
				currHigh = f32Max(currHigh, prevHigh) // 上升取更高
				currLow = f32Max(currLow, prevLow)
			} else {
				currHigh = f32Min(currHigh, prevHigh) // 下降取更低
				currLow = f32Min(currLow, prevLow)
			}
		}
		// 将当前K线（经过包含处理后）更新到分型记录器中
		m.Tracer.Update(i, currHigh, currLow, up, merged, gap)
	}
}

// ZigzagWithSignals 对应 Rust Market::zigzag_with_signals
func (m *Market) ZigzagWithSignals() ZigzagResult {
	return m.ZigzagWithFlag(false, PivotModeBI)
}

// Zigzag 对应 Rust Market::zigzag
func (m *Market) Zigzag(mode PivotMode, withSignals, withEntry bool) ZigzagResult {
	return zigzag(m.Tracer.Poles(), mode, withSignals, withEntry)
}

// ZigzagWithFlag 对应 Rust Market::zigzag_with_flag
func (m *Market) ZigzagWithFlag(skipSignal bool, mode PivotMode) ZigzagResult {
	return m.Zigzag(mode, !skipSignal, true)
}

// StainDuan 对应 Rust Market::stain_duan：标记段极点并只保留段极点
func (m *Market) StainDuan(poles []Pole) []Pole {
	forest := ForestWith(false, false)
	for i := range poles {
		forest.Step(&poles[i])
	}
	indexes := forest.Indexes()
	for i := range poles {
		if indexes[poles[i].Index] {
			poles[i].Segmented = true
		}
	}
	tip := forest.Tip()
	out := poles[:0]
	for _, pole := range poles {
		if pole.Segmented || (tip > 0 && pole.Index == tip) {
			out = append(out, pole)
		}
	}
	return out
}
