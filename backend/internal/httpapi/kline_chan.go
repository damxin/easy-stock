package httpapi

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"easy-stock/backend/internal/foundation"
	gochan "gochan"
)

// kline_chan.go — K 线缠论结构：把 gochan 的笔 / 线段 / 中枢 / 买卖点 / 趋势背驰整理成
// 界面叠加层直接可用的形状。每个位置同时给出 K 线下标和时间：界面按时间锚定 K 线，
// 下标只用于核对。价格一律用引擎给的值——包含合并后的 K 线高低不等于原始 K 线。

type chanAnchor struct {
	Index int       `json:"index"`
	Time  time.Time `json:"time"`
}

type chanPoint struct {
	Index int       `json:"index"`
	Time  time.Time `json:"time"`
	Value float32   `json:"value"`
}

// chanSpan 一段走势：from 起点 pole，to 终点 pole；up 表示 to 高于 from。
type chanSpan struct {
	From chanPoint `json:"from"`
	To   chanPoint `json:"to"`
	Up   bool      `json:"up"`
}

// chanSegment 线段；tip=true 表示终点是未完成段的临时终结点，之后还会变。
type chanSegment struct {
	chanSpan
	Tip bool `json:"tip"`
}

// chanPivot 中枢：横向 From..To，纵向 ZG..ZD。
type chanPivot struct {
	From     chanAnchor `json:"from"`
	To       chanAnchor `json:"to"`
	High     float32    `json:"high"`
	Low      float32    `json:"low"`
	Extended bool       `json:"extended"`
}

type chanSignal struct {
	chanPoint
	Kind  int    `json:"kind"` // 与 gochan.Signal 数值一致：正数买、负数卖
	Label string `json:"label"`
	Edge  int    `json:"edge"` // 所在极点方向：1 顶 / -1 底
}

type chanBeichi struct {
	chanPoint
	Kind  string    `json:"kind"` // trend 趋势背驰
	Top   bool      `json:"top"`  // true 顶背驰，false 底背驰
	Ratio float32   `json:"ratio"`
	Ref   chanPoint `json:"ref"` // 参考段终点
}

// chanLevel 一个中枢级别（笔 / 段 / 走势）的中枢与买卖点。
type chanLevel struct {
	Pivots  []chanPivot  `json:"pivots"`
	Signals []chanSignal `json:"signals"`
	Beichi  []chanBeichi `json:"beichi"`
	State   int          `json:"state"`
	Tip     int          `json:"tip"`
}

type chanStructure struct {
	Symbol   string               `json:"symbol"`
	Period   string               `json:"period"`
	Bars     int                  `json:"bars"`
	First    time.Time            `json:"first_time"`
	Last     time.Time            `json:"last_time"`
	Strokes  []chanSpan           `json:"strokes"`
	Segments []chanSegment        `json:"segments"`
	Levels   map[string]chanLevel `json:"levels"`
}

func chanModeName(kind gochan.PivotMode) string {
	switch kind {
	case gochan.PivotModeDUAN:
		return "duan"
	case gochan.PivotModeTREND:
		return "trend"
	default:
		return "bi"
	}
}

// chanModeFrom 解析级别参数；ok=false 表示不是可识别的级别。缺省为段中枢：日线上一笔只覆盖几周，
// 段才是看趋势转折的常用级别；笔中枢和走势中枢按需指定。
func chanModeFrom(kind string) (mode gochan.PivotMode, ok bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "duan", "segment":
		return gochan.PivotModeDUAN, true
	case "trend":
		return gochan.PivotModeTREND, true
	case "bi", "stroke":
		return gochan.PivotModeBI, true
	default:
		return 0, false
	}
}

// chanSignalLabel 买卖点标签。数值正负决定方向：正数为买（b）、负数为卖（s）。
// 22 是类二买卖点，23 是二、三类重合（gochan.SignalBuy23 / SignalSell23）。
// 标签用数字加方向字母而不是汉字，宽度约为原来的一半，少遮挡旁边的 K 线。
func chanSignalLabel(kind int) string {
	side, code := "b", kind
	if kind < 0 {
		side, code = "s", -kind
	}
	switch code {
	case 1:
		return "1" + side
	case 2:
		return "2" + side
	case 3:
		return "3" + side
	case 22:
		return "2l" + side
	case 23:
		return "2/3" + side
	}
	return ""
}

// buildChanStructure 把一次 DUAN 级别的 Zigzag 结果整理成笔、线段、笔中枢和段中枢。
// 走势中枢不在这里：它需要另跑一次 TREND 级别（见 analyzeChanLines）。
//
// 线段端点取法与 Market.StainDuan 一致：已确认的段极点（Segmented）再加上最后虚段的
// 临时终结点（BiZigzag.Tip）。不能改用 TREND 级别的结果来取：那一级会把走势段的端点
// 也标成 Segmented，线段和走势就分不清了。
func buildChanStructure(lines []foundation.KLine, result *gochan.ZigzagResult, strokes []gochan.Stroke) chanStructure {
	response := chanStructure{
		Bars:     len(lines),
		Strokes:  []chanSpan{},
		Segments: []chanSegment{},
		Levels:   map[string]chanLevel{},
	}
	if len(lines) == 0 || result == nil {
		return response
	}
	response.First = lines[0].Time
	response.Last = lines[len(lines)-1].Time

	at := func(index int) chanAnchor {
		if index < 0 || index >= len(lines) {
			return chanAnchor{Index: index}
		}
		return chanAnchor{Index: index, Time: lines[index].Time}
	}
	point := func(pole gochan.Pole) chanPoint {
		return chanPoint{Index: pole.Index, Time: at(pole.Index).Time, Value: pole.Value}
	}
	span := func(a, b gochan.Pole) chanSpan {
		return chanSpan{From: point(a), To: point(b), Up: b.Value > a.Value}
	}

	// 笔：只画已完成的笔。strokes 是分笔器的输出，含进行中的尾笔。
	//
	// 一根笔的终点不能用它自己的 EndIndex：那是分笔器扫描到的位置，方向转折前会一直往后推，
	// 并不是极值所在。真正的转折点是下一根笔的起点（tracer.go 在转折处新建笔、起点取转折前一根），
	// 所以这里和 Tracer.Poles 的取法一致：每根笔的终点取下一根笔的起点，首尾严格相接；
	// 只有最后一根笔没有「下一根」，才用自己的 EndIndex。
	done := make([]gochan.Stroke, 0, len(strokes))
	for _, stroke := range strokes {
		if stroke.Done() {
			done = append(done, stroke)
		}
	}
	response.Strokes = make([]chanSpan, 0, len(done))
	for i, stroke := range done {
		a := gochan.NewPole(stroke.Index, gochan.EdgeFrom(stroke.Up), stroke.Start(), false)
		endIndex, endEdge := stroke.EndIndex, gochan.EdgeFrom(!stroke.Up)
		if i+1 < len(done) {
			endIndex, endEdge = done[i+1].Index, gochan.EdgeFrom(done[i+1].Up)
		}
		b := gochan.NewPole(endIndex, endEdge, stroke.Stop(), false)
		response.Strokes = append(response.Strokes, span(a, b))
	}

	// 线段：相邻两个段极点连成一段。段极点是笔 → 段这一级 Forest 的产出，
	// 对应 BiZigzag：已确认的（Segmented）加上最后虚段的临时终结点（BiZigzag.Tip），
	// 取法与 Market.StainDuan 一致。DuanZigzag.Tip 是段 → 走势那一级的虚段终点，不能混进来。
	biTip := 0
	if result.BiZigzag != nil {
		biTip = result.BiZigzag.Tip
	}
	spins := result.Spins
	segmentEnds := make([]gochan.Pole, 0, len(spins))
	for _, pole := range spins {
		if pole.Segmented || (biTip > 0 && pole.Index == biTip) {
			segmentEnds = append(segmentEnds, pole)
		}
	}
	for i := 0; i+1 < len(segmentEnds); i++ {
		segment := chanSegment{chanSpan: span(segmentEnds[i], segmentEnds[i+1])}
		segment.Tip = biTip > 0 && segmentEnds[i+1].Index == biTip
		response.Segments = append(response.Segments, segment)
	}

	response.Levels["bi"] = buildChanLevel("bi", result.BiZigzag, lines)
	response.Levels["duan"] = buildChanLevel("duan", result.DuanZigzag, lines)
	return response
}

// chanAttachBeichi 把趋势背驰挂到一个级别上。背驰信号只给笔序号，位置和价格
// 要经 BeichiResult.Strokes 换算回 K 线下标和笔终点值；时间由 fillLevelTimes 统一回填。
func chanAttachBeichi(target *chanLevel, beichi *gochan.BeichiResult) {
	target.Beichi = []chanBeichi{}
	if beichi == nil {
		return
	}
	// 引擎把每根趋势笔与之前所有同向趋势笔两两比较（只要求中间隔着至少一个中枢），
	// 同一根确认 K 线会报出很多对，参考段可能远在几年前。界面上一个点只画一个标记：
	// 取参考段最近的那一对——「紧邻的上一段同向走势力度衰竭」才是看背驰时关心的，
	// 和两年前的一段比力度没有操作意义。
	best := map[int]chanBeichi{}
	bestRef := map[int]int{}
	for _, signal := range beichi.Trend {
		current, ref := signal.StrokeIdx, signal.RefStrokeIdx
		if current < 0 || current >= len(beichi.Strokes) || ref < 0 || ref >= len(beichi.Strokes) {
			continue
		}
		item := chanBeichi{
			chanPoint: chanPoint{Index: signal.BarIndex, Value: beichi.Strokes[current].Stop()},
			Kind:      "trend",
			Top:       signal.IsTop,
			Ratio:     signal.AreaRatio,
			Ref:       chanPoint{Index: beichi.Strokes[ref].EndIndex, Value: beichi.Strokes[ref].Stop()},
		}
		if prevRef, ok := bestRef[item.Index]; !ok || ref > prevRef {
			best[item.Index] = item
			bestRef[item.Index] = ref
		}
	}
	indexes := make([]int, 0, len(best))
	for index := range best {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, index := range indexes {
		target.Beichi = append(target.Beichi, best[index])
	}
}

// fillLevelTimes 给买卖点补上所在极点的方向和价格：Signals 只有 K 线下标，
// 价格和方向从这一级别的极点全集里找。
func fillLevelTimes(level *chanLevel, lines []foundation.KLine, poles []gochan.Pole) {
	valueOf := make(map[int]gochan.Pole, len(poles))
	for _, pole := range poles {
		valueOf[pole.Index] = pole
	}
	for i := range level.Signals {
		index := level.Signals[i].Index
		if index >= 0 && index < len(lines) {
			level.Signals[i].Time = lines[index].Time
		}
		if pole, ok := valueOf[index]; ok {
			level.Signals[i].Value = pole.Value
			level.Signals[i].Edge = int(pole.Edge)
		}
	}
	for i := range level.Beichi {
		beichi := &level.Beichi[i]
		if beichi.Index >= 0 && beichi.Index < len(lines) {
			beichi.Time = lines[beichi.Index].Time
		}
		if beichi.Ref.Index >= 0 && beichi.Ref.Index < len(lines) {
			beichi.Ref.Time = lines[beichi.Ref.Index].Time
		}
	}
}

// klineChan 返回一段 K 线的缠论结构：笔、线段，以及笔 / 段 / 走势三个级别的中枢、买卖点和趋势背驰。
// 行情参数与 /api/v1/quotes/kline 完全一致，界面上看到的 K 线和分析用的是同一批数据。
// mode 决定背驰按哪个级别算（默认 duan）；三个级别的中枢与买卖点总是全部返回。
func (s *Server) klineChan(w http.ResponseWriter, r *http.Request) {
	symbol := strings.TrimSpace(r.URL.Query().Get("symbol"))
	if symbol == "" {
		writeError(w, http.StatusBadRequest, "symbol is required")
		return
	}
	mode, ok := chanModeFrom(r.URL.Query().Get("mode"))
	if !ok {
		writeError(w, http.StatusBadRequest, "未知的缠论级别，可选 duan / bi / trend")
		return
	}
	period := firstNonEmpty(r.URL.Query().Get("period"), "day")
	limit := 120
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if strings.EqualFold(raw, "all") {
			limit = klineAllLimit(period)
		} else {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed <= 0 {
				writeError(w, http.StatusBadRequest, "limit must be a positive integer")
				return
			}
			limit = parsed
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	lines, err := s.loadKLine(ctx, symbol, period, limit)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	analysis := analyzeChanLines(lines, mode)
	writeJSON(w, http.StatusOK, map[string]any{"data": analysis})
}

// analyzeChanLines 是 klineChan 的纯计算部分，便于用固定 K 线直接测试结构。
// 结构走 Market.Zigzag（只吃 high/low），背驰走 AnalyzeBeichi（多吃一个 close），
// 两者各自完整跑一遍流水线，笔与中枢的输入相同。
func analyzeChanLines(lines []foundation.KLine, mode gochan.PivotMode) chanStructure {
	if len(lines) == 0 {
		return chanStructure{Strokes: []chanSpan{}, Segments: []chanSegment{}, Levels: map[string]chanLevel{
			"bi":    {Pivots: []chanPivot{}, Signals: []chanSignal{}, Beichi: []chanBeichi{}},
			"duan":  {Pivots: []chanPivot{}, Signals: []chanSignal{}, Beichi: []chanBeichi{}},
			"trend": {Pivots: []chanPivot{}, Signals: []chanSignal{}, Beichi: []chanBeichi{}},
		}}
	}
	n := len(lines)
	high := make([]float32, n)
	low := make([]float32, n)
	close := make([]float32, n)
	for i, line := range lines {
		high[i] = float32(line.High)
		low[i] = float32(line.Low)
		close[i] = float32(line.Close)
	}
	// 段极点（Segmented）只能在 DUAN 级别的结果上取：TREND 级别会把走势段的端点
	// 也标成 Segmented（zigzag.go 回填 Trended 之前的那一步），那样就分不清线段和走势了。
	// 所以这里跑两遍：DUAN 给笔、线段、笔中枢和段中枢；TREND 只取走势中枢。
	market := gochan.MarketWithBiMode(n, high, low, gochan.BiMode{})
	zigzag := market.Zigzag(gochan.PivotModeDUAN, true, true)
	trend := market.Zigzag(gochan.PivotModeTREND, true, true)
	beichi := gochan.AnalyzeBeichi(gochan.DefaultMode(mode), high, low, close, gochan.DefaultBeichiOptions())
	structure := buildChanStructure(lines, &zigzag, market.Tracer.Strokes)
	structure.Levels["trend"] = buildChanLevel("trend", trend.TrendZigzag, lines)
	// 背驰只属于所请求的级别；时间、价格和方向三个级别都要回填。
	// map 里存的是结构体值，改完要写回去。
	for _, name := range []string{"bi", "duan", "trend"} {
		level := structure.Levels[name]
		if name == chanModeName(mode) {
			chanAttachBeichi(&level, beichi)
		}
		fillLevelTimes(&level, lines, zigzag.Spins)
		structure.Levels[name] = level
	}
	return structure
}

// buildChanLevel 把一个级别的 Zigzag 整理成中枢与买卖点。zz 为 nil 时各项为空数组。
func buildChanLevel(name string, zz *gochan.Zigzag, lines []foundation.KLine) chanLevel {
	item := chanLevel{Pivots: []chanPivot{}, Signals: []chanSignal{}, Beichi: []chanBeichi{}}
	if zz == nil {
		return item
	}
	at := func(index int) chanAnchor {
		if index < 0 || index >= len(lines) {
			return chanAnchor{Index: index}
		}
		return chanAnchor{Index: index, Time: lines[index].Time}
	}
	item.State = int(zz.State)
	item.Tip = zz.Tip
	for _, pivot := range zz.Pivots {
		if len(pivot.Poles) == 0 {
			continue
		}
		item.Pivots = append(item.Pivots, chanPivot{From: at(pivot.Start()), To: at(pivot.End()), High: pivot.High(), Low: pivot.Low(), Extended: pivot.Extended})
	}
	// Signals 是按 K 线下标散列的 map，排序后输出才稳定。
	indexes := make([]int, 0, len(zz.Signals))
	for index := range zz.Signals {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, index := range indexes {
		signal := zz.Signals[index]
		item.Signals = append(item.Signals, chanSignal{chanPoint: chanPoint{Index: index, Time: at(index).Time}, Kind: int(signal), Label: chanSignalLabel(int(signal))})
	}
	return item
}
