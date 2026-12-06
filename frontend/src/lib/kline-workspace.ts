import { KLine } from './backend';
import { latestTradingDayKLines } from './kline';

export type ChartPeriodKey = 'intraday' | '5m' | '15m' | '30m' | '60m' | 'day' | 'week' | 'month';

export type ChartPeriod = {
	key: ChartPeriodKey;
	label: string;
	// /api/v1/quotes/kline 的 period 参数。
	apiPeriod: string;
	// 基准根数，界面上的「加载根数」按倍数放大。
	baseLimit: number;
	// 下面两项传给 klinecharts，决定横轴刻度和十字光标的日期格式。
	span: number;
	type: 'minute' | 'day' | 'week' | 'month';
	// intraday 画分时线，candle 画蜡烛。
	mode: 'intraday' | 'candle';
};

export const CHART_PERIODS: ChartPeriod[] = [
	{ key: 'intraday', label: '分时', apiPeriod: '1', baseLimit: 240, span: 1, type: 'minute', mode: 'intraday' },
	{ key: '5m', label: '5分', apiPeriod: '5', baseLimit: 960, span: 5, type: 'minute', mode: 'candle' },
	{ key: '15m', label: '15分', apiPeriod: '15', baseLimit: 960, span: 15, type: 'minute', mode: 'candle' },
	{ key: '30m', label: '30分', apiPeriod: '30', baseLimit: 960, span: 30, type: 'minute', mode: 'candle' },
	{ key: '60m', label: '60分', apiPeriod: '60', baseLimit: 960, span: 60, type: 'minute', mode: 'candle' },
	{ key: 'day', label: '日K', apiPeriod: 'day', baseLimit: 800, span: 1, type: 'day', mode: 'candle' },
	{ key: 'week', label: '周K', apiPeriod: 'week', baseLimit: 520, span: 1, type: 'week', mode: 'candle' },
	{ key: 'month', label: '月K', apiPeriod: 'month', baseLimit: 240, span: 1, type: 'month', mode: 'candle' },
];

export function findChartPeriod(key: ChartPeriodKey): ChartPeriod {
	return CHART_PERIODS.find((period) => period.key === key) || CHART_PERIODS[5];
}

// 可指定的 K 线来源：默认固定走本地 MySQL，失败就报错；「自动」才按 MySQL → 通达信 → 东财 → 新浪 降级。
export type KLineSourceKey = 'mysql' | 'tdx' | 'eastmoney' | 'sina' | 'auto';

export type KLineSource = {
	key: KLineSourceKey;
	label: string;
	hint: string;
};

export const KLINE_SOURCES: KLineSource[] = [
	{ key: 'mysql', label: 'MySQL', hint: '本地行情库 · 不复权' },
	{ key: 'tdx', label: '通达信', hint: '本地通达信行情' },
	{ key: 'eastmoney', label: '东方财富', hint: '前复权' },
	{ key: 'sina', label: '新浪', hint: '新浪财经' },
	{ key: 'auto', label: '自动降级', hint: 'MySQL → 通达信 → 东财 → 新浪' },
];

export const DEFAULT_KLINE_SOURCE: KLineSourceKey = 'mysql';

export function findKLineSource(key: string): KLineSource {
	return KLINE_SOURCES.find((source) => source.key === key) || KLINE_SOURCES[0];
}

// 缓存键按后端地址区分：连到另一个后端就是另一份数据；来源不同也不能互相命中。
export function klineRequestKey(backendUrl: string, symbol: string, period: ChartPeriod, limit: number, source: KLineSourceKey = DEFAULT_KLINE_SOURCE) {
	return `${backendUrl}|${symbol}|${period.apiPeriod}|${limit}|${source}`;
}

// ChartBar 在后端 K 线上补一个 timestamp（UTC 毫秒），这是 klinecharts 需要的时间格式。
export type ChartBar = KLine & { timestamp: number };

// prepareChartLines 按周期整理后端返回的 K 线：分时只保留最新交易日。
export function prepareChartLines(lines: KLine[], period: ChartPeriod): KLine[] {
	return period.mode === 'intraday' ? latestTradingDayKLines(lines) : lines;
}

// toChartBars 把 K 线转成图表数据：按时间升序，同一时间保留最后一根，丢弃价格无效的 bar。
export function toChartBars(lines: KLine[]): ChartBar[] {
	const byTime = new Map<number, ChartBar>();
	for (const line of lines) {
		const timestamp = new Date(line.time).getTime();
		const prices = [line.open, line.high, line.low, line.close];
		if (!Number.isFinite(timestamp) || !prices.every((price) => Number.isFinite(price) && price > 0)) continue;
		byTime.set(timestamp, { ...line, timestamp });
	}
	return [...byTime.values()].sort((left, right) => left.timestamp - right.timestamp);
}

// ETF 报价到三位小数，股票到两位；按实际出现的小数位判断。
export function pricePrecisionOf(bars: ChartBar[]): number {
	const threeDecimals = (price: number) => Math.abs(price * 100 - Math.round(price * 100)) > 1e-6;
	return bars.some((bar) => threeDecimals(bar.close) || threeDecimals(bar.open)) ? 3 : 2;
}

const sourceLabels: Array<[prefix: string, label: string]> = [
	['mysql:raw', '本地行情库 · 不复权'],
	['tq', '通达信TQ · 本地客户端'],
	['tdx', '通达信'],
	['eastmoney', '东方财富 · 前复权'],
	['tencent:qfq-kline', '腾讯 · 前复权'],
	['sina', '新浪'],
];

// klineSourceLabel 说明当前 K 线来自哪里、什么复权口径：取出现最多的来源，忽略实时补出来的最后一根。
// 后端配了本地行情库时，日 / 周 / 月线和 5 分钟是不复权，其余分钟周期回落到东方财富的前复权，口径并不统一。
export function klineSourceLabel(lines: KLine[]): string {
	const counts = new Map<string, number>();
	for (const line of lines) {
		const source = line.meta?.source || '';
		if (!source || source.startsWith('realtime:')) continue;
		counts.set(source, (counts.get(source) || 0) + 1);
	}
	const source = [...counts.entries()].sort((left, right) => right[1] - left[1])[0]?.[0];
	if (!source) return '';
	const known = sourceLabels.find(([prefix]) => source === prefix || source.startsWith(`${prefix}:`));
	return known ? known[1] : source;
}

// barChangePercent 取这根 K 线的涨跌幅：优先用接口给的值，否则相对前一根收盘（或昨收）计算。
export function barChangePercent(bars: ChartBar[], index: number): number {
	const bar = bars[index];
	if (!bar) return NaN;
	if (bar.change_percent != null && Number.isFinite(bar.change_percent)) return bar.change_percent;
	const base = bar.previous_close && bar.previous_close > 0 ? bar.previous_close : index > 0 ? bars[index - 1].close : NaN;
	return base > 0 ? ((bar.close - base) / base) * 100 : NaN;
}

// 叠加层统一按「时间」锚定 K 线，而不是下标：之后往前补历史时下标会变，时间不会。
// 缠论接入时的对应关系：笔 / 线段 → polyline，中枢 → rect，分型 / 买卖点 → marker。
export type ChartOverlay =
	| { kind: 'polyline'; id: string; points: Array<{ time: number; value: number }>; color: string; dashed?: boolean }
	| { kind: 'rect'; id: string; from: number; to: number; top: number; bottom: number; color: string }
	| { kind: 'marker'; id: string; time: number; value: number; label: string; color: string; side: 'above' | 'below' };

// extremePointOverlays 标出已加载区间内的最高点和最低点，是叠加层的第一个使用方。
// 分时图只画收盘价，纵轴也只按收盘价取范围，所以分时要按收盘价找高低点，否则标记会落在图外。
export function extremePointOverlays(bars: ChartBar[], colors: { high: string; low: string }, field: 'high' | 'close' = 'high'): ChartOverlay[] {
	const topOf = (bar: ChartBar) => field === 'close' ? bar.close : bar.high;
	const bottomOf = (bar: ChartBar) => field === 'close' ? bar.close : bar.low;
	let highIndex = -1;
	let lowIndex = -1;
	bars.forEach((bar, index) => {
		if (highIndex < 0 || topOf(bar) > topOf(bars[highIndex])) highIndex = index;
		if (lowIndex < 0 || bottomOf(bar) < bottomOf(bars[lowIndex])) lowIndex = index;
	});
	if (highIndex < 0 || lowIndex < 0) return [];
	return [
		{ kind: 'marker', id: 'range-high', time: bars[highIndex].timestamp, value: topOf(bars[highIndex]), label: '高', color: colors.high, side: 'below' },
		{ kind: 'marker', id: 'range-low', time: bars[lowIndex].timestamp, value: bottomOf(bars[lowIndex]), label: '低', color: colors.low, side: 'above' },
	];
}

// 缠论结构：与后端 /api/v1/quotes/kline/chan 的返回一一对应。每个点都带 K 线下标和时间，
// 叠加层按时间锚定；价格用引擎给的值，因为包含合并后的 K 线高低不等于原始 K 线。
// 买卖点标签由后端生成，形如 1b / 1s / 2lb / 2/3b：数字是类别，b 买、s 卖、2l 类二、2/3 二三类重合。
// 背驰标签由前端生成：Td 顶背驰、Bd 底背驰（top / bottom divergence）。
export type ChanAnchor = { index: number; time: string };
export type ChanPoint = ChanAnchor & { value: number };
export type ChanSpan = { from: ChanPoint; to: ChanPoint; up: boolean };
export type ChanSegment = ChanSpan & { tip: boolean };
export type ChanPivot = { from: ChanAnchor; to: ChanAnchor; high: number; low: number; extended: boolean };
export type ChanSignal = ChanPoint & { kind: number; label: string; edge: 1 | -1 };
export type ChanBeichi = ChanPoint & { kind: 'trend'; top: boolean; ratio: number; ref: ChanPoint };
export type ChanLevel = { pivots: ChanPivot[]; signals: ChanSignal[]; beichi: ChanBeichi[]; state: number; tip: number };
export type ChanLevelKey = 'bi' | 'duan' | 'trend';
export type ChanStructure = {
	bars: number;
	strokes: ChanSpan[];
	segments: ChanSegment[];
	levels: Record<ChanLevelKey, ChanLevel>;
};

// 段中枢排在第一位：它是缺省级别，也是看趋势转折的常用级别。
export const CHAN_LEVELS: Array<{ key: ChanLevelKey; label: string }> = [
	{ key: 'duan', label: '段中枢' },
	{ key: 'bi', label: '笔中枢' },
	{ key: 'trend', label: '走势中枢' },
];

export type ChanOverlayColors = {
	strokeUp: string;
	strokeDown: string;
	segment: string;
	pivot: string;
	pivotExtended: string;
	buy: string;
	sell: string;
	// 段中枢级别的底稿配色：笔退成黄色虚线，线段按方向用红绿，突出这一级的单位。
	strokeFaint: string;
	segmentUp: string;
	segmentDown: string;
};

// chanOverlays 把缠论结构换成图表叠加层。笔和线段是底稿，始终画；中枢、买卖点和背驰取所选级别。
// 底稿的画法跟着级别走：段中枢时线段才是主角，按方向画红绿，笔退成黄色虚线；
// 笔中枢和走势中枢时笔按方向画红绿，线段用单色。
// 分时图只画收盘价、纵轴也只按收盘价取范围，缠论结构画上去会落到图外，所以分时不画。
export function chanOverlays(result: ChanStructure | null, level: ChanLevelKey, colors: ChanOverlayColors, mode: ChartPeriod['mode']): ChartOverlay[] {
	if (!result || mode === 'intraday') return [];
	const overlays: ChartOverlay[] = [];
	const anchor = (point: ChanPoint) => ({ time: Date.parse(point.time), value: point.value });
	const line = (id: string, points: ChanPoint[], color: string, dashed = false) => {
		const anchors = points.map(anchor);
		if (anchors.some((item) => !Number.isFinite(item.time))) return;
		overlays.push({ kind: 'polyline', id, points: anchors, color, dashed });
	};
	const segmentLevel = level === 'duan';
	result.strokes.forEach((stroke, index) => {
		line(`chan-stroke-${index}`, [stroke.from, stroke.to], segmentLevel ? colors.strokeFaint : stroke.up ? colors.strokeUp : colors.strokeDown, segmentLevel);
	});
	result.segments.forEach((segment, index) => {
		line(`chan-segment-${index}`, [segment.from, segment.to], segmentLevel ? (segment.up ? colors.segmentUp : colors.segmentDown) : colors.segment);
	});
	const current = result.levels[level];
	if (!current) return overlays;
	current.pivots.forEach((pivot, index) => {
		const from = Date.parse(pivot.from.time);
		const to = Date.parse(pivot.to.time);
		if (!Number.isFinite(from) || !Number.isFinite(to)) return;
		overlays.push({ kind: 'rect', id: `chan-pivot-${index}`, from, to, top: pivot.high, bottom: pivot.low, color: pivot.extended ? colors.pivotExtended : colors.pivot });
	});
	current.signals.forEach((signal, index) => {
		const time = Date.parse(signal.time);
		if (!Number.isFinite(time)) return;
		const buy = signal.kind > 0;
		overlays.push({ kind: 'marker', id: `chan-signal-${index}`, time, value: signal.value, label: signal.label, color: buy ? colors.buy : colors.sell, side: buy ? 'below' : 'above' });
	});
	current.beichi.forEach((beichi, index) => {
		const time = Date.parse(beichi.time);
		if (!Number.isFinite(time)) return;
		overlays.push({ kind: 'marker', id: `chan-beichi-${index}`, time, value: beichi.value, label: beichi.top ? 'Td' : 'Bd', color: beichi.top ? colors.sell : colors.buy, side: beichi.top ? 'above' : 'below' });
	});
	return overlays;
}
