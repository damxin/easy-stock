import { describe, expect, it } from 'vitest';
import { type KLine } from './backend';
import { barChangePercent, chanOverlays, extremePointOverlays, findChartPeriod, klineRequestKey, klineSourceLabel, prepareChartLines, pricePrecisionOf, toChartBars, type ChanLevel, type ChanPoint, type ChanStructure } from './kline-workspace';

function line(time: string, prices: [open: number, high: number, low: number, close: number], source = 'eastmoney'): KLine {
	return {
		symbol: '600519.SH', time,
		open: prices[0], high: prices[1], low: prices[2], close: prices[3],
		volume: 100, amount: 1000,
		meta: { source, fetched_at: '', latency_ms: 0, stale: false },
	};
}

describe('findChartPeriod', () => {
	it('falls back to the day period for an unknown key', () => {
		expect(findChartPeriod('day').label).toBe('日K');
		expect(findChartPeriod('nope' as 'day').key).toBe('day');
	});
});

describe('klineRequestKey', () => {
	it('separates backends, symbols, periods, limits and sources', () => {
		const day = findChartPeriod('day');
		expect(new Set([
			klineRequestKey('http://a', '600519.SH', day, 800),
			klineRequestKey('http://b', '600519.SH', day, 800),
			klineRequestKey('http://a', '000001.SZ', day, 800),
			klineRequestKey('http://a', '600519.SH', day, 1600),
			klineRequestKey('http://a', '600519.SH', findChartPeriod('5m'), 800),
			klineRequestKey('http://a', '600519.SH', day, 800, 'tdx'),
		]).size).toBe(6);
	});
});

describe('toChartBars', () => {
	it('sorts by time, keeps the last bar of a duplicated time and drops invalid prices', () => {
		const result = toChartBars([
			line('2026-11-20T15:00:00+08:00', [10, 12, 9, 11]),
			line('2026-11-18T15:00:00+08:00', [8, 9, 7, 8.5]),
			line('2026-11-20T15:00:00+08:00', [10, 13, 9, 12]),
			line('2026-11-19T15:00:00+08:00', [0, 0, 0, 0]),
			line('not a date', [1, 2, 1, 1.5]),
		]);

		expect(result.map((item) => item.close)).toEqual([8.5, 12]);
		expect(result.map((item) => item.time)).toEqual(['2026-11-18T15:00:00+08:00', '2026-11-20T15:00:00+08:00']);
	});

	it('stores the bar instant as an epoch timestamp in milliseconds', () => {
		const [bar] = toChartBars([line('2026-11-20T15:00:00+08:00', [10, 12, 9, 11])]);
		expect(bar.timestamp).toBe(Date.UTC(2026, 10, 20, 7, 0, 0));
		expect(bar.symbol).toBe('600519.SH');
	});
});

describe('prepareChartLines', () => {
	const intraday = findChartPeriod('intraday');
	const lines = [
		line('2026-11-19T14:55:00+08:00', [1, 1, 1, 1]),
		line('2026-11-19T15:00:00+08:00', [1, 1, 1, 1]),
		line('2026-11-20T09:31:00+08:00', [1, 1, 1, 1]),
		line('2026-11-20T09:32:00+08:00', [1, 1, 1, 1]),
	];

	it('keeps only the latest trading day for the intraday period', () => {
		expect(prepareChartLines(lines, intraday).map((item) => item.time.slice(0, 10))).toEqual(['2026-11-20', '2026-11-20']);
	});

	it('keeps every bar for candle periods', () => {
		expect(prepareChartLines(lines, findChartPeriod('5m'))).toHaveLength(4);
	});
});

describe('pricePrecisionOf', () => {
	it('uses two decimals for stocks and three for three-decimal quotes', () => {
		const stock = toChartBars([line('2026-11-20T15:00:00+08:00', [10, 12, 9, 11.5])]);
		const etf = toChartBars([line('2026-11-20T15:00:00+08:00', [4.123, 4.2, 4.1, 4.15])]);
		expect(pricePrecisionOf(stock)).toBe(2);
		expect(pricePrecisionOf(etf)).toBe(3);
	});
});

describe('klineSourceLabel', () => {
	it('describes the most common source and its adjustment basis', () => {
		const lines = [
			line('2026-11-18T15:00:00+08:00', [1, 1, 1, 1], 'mysql:raw'),
			line('2026-11-19T15:00:00+08:00', [1, 1, 1, 1], 'mysql:raw'),
			line('2026-11-20T15:00:00+08:00', [1, 1, 1, 1], 'eastmoney'),
		];
		expect(klineSourceLabel(lines)).toBe('本地行情库 · 不复权');
	});

	it('ignores the live bar appended on top of local history', () => {
		const lines = [
			line('2026-11-18T15:00:00+08:00', [1, 1, 1, 1], 'mysql:raw'),
			line('2026-11-19T15:00:00+08:00', [1, 1, 1, 1], 'realtime:live-tail'),
		];
		expect(klineSourceLabel(lines)).toBe('本地行情库 · 不复权');
	});

	it('passes an unknown source through and returns nothing without bars', () => {
		expect(klineSourceLabel([line('2026-11-18T15:00:00+08:00', [1, 1, 1, 1], 'custom:feed')])).toBe('custom:feed');
		expect(klineSourceLabel([])).toBe('');
	});
});

describe('barChangePercent', () => {
	it('prefers the API value and otherwise compares with the previous close', () => {
		const bars = toChartBars([
			line('2026-11-18T15:00:00+08:00', [10, 12, 9, 11]),
			line('2026-11-19T15:00:00+08:00', [11, 12, 10, 12.1]),
			line('2026-11-20T15:00:00+08:00', [12, 13, 11, 12.5]),
		]);
		expect(barChangePercent(bars, 0)).toBeNaN();
		expect(barChangePercent(bars, 1)).toBeCloseTo(10);
		expect(barChangePercent(bars, 2)).toBeCloseTo((12.5 - 12.1) / 12.1 * 100);
	});

	it('uses the supplied previous close for the first bar', () => {
		const first = { ...line('2026-11-20T09:31:00+08:00', [10.5, 11, 10.4, 10.8]), previous_close: 10 };
		expect(barChangePercent(toChartBars([first]), 0)).toBeCloseTo(8);
	});
});

describe('extremePointOverlays', () => {
	const bars = toChartBars([
		line('2026-11-18T15:00:00+08:00', [10, 12, 9, 11]),
		line('2026-11-19T15:00:00+08:00', [11, 20, 10, 19]),
		line('2026-11-20T15:00:00+08:00', [19, 21, 18, 18.5]),
	]);

	it('anchors the high and low markers to bar timestamps', () => {
		expect(extremePointOverlays(bars, { high: '#ff0000', low: '#00ff00' })).toEqual([
			{ kind: 'marker', id: 'range-high', time: bars[2].timestamp, value: 21, label: '高', color: '#ff0000', side: 'below' },
			{ kind: 'marker', id: 'range-low', time: bars[0].timestamp, value: 9, label: '低', color: '#00ff00', side: 'above' },
		]);
	});

	it('marks the close line extremes for the intraday period, whose axis only covers closes', () => {
		const intraday = toChartBars([
			line('2026-11-23T09:31:00+08:00', [1440, 1445.5, 1439, 1441]),
			line('2026-11-23T09:32:00+08:00', [1441, 1441.5, 1434, 1435.2]),
			line('2026-11-23T09:33:00+08:00', [1435, 1437, 1434.5, 1436]),
		]);
		const markers = extremePointOverlays(intraday, { high: '#ff0000', low: '#00ff00' }, 'close');
		expect(markers.map((item) => item.kind === 'marker' && [item.label, item.value, item.time])).toEqual([
			['高', 1441, intraday[0].timestamp],
			['低', 1435.2, intraday[1].timestamp],
		]);
	});

	it('returns nothing without bars', () => {
		expect(extremePointOverlays([], { high: '#ff0000', low: '#00ff00' })).toEqual([]);
	});
});

describe('chanOverlays', () => {
	const colors = { strokeUp: '#ff0000', strokeDown: '#00ff00', segment: '#0000ff', pivot: '#2476d2', pivotExtended: '#b9770e', buy: '#ff0000', sell: '#00ff00', strokeFaint: '#ffff00', segmentUp: '#ff0000', segmentDown: '#00ff00' };
	const at = (day: number) => `2026-11-${String(day).padStart(2, '0')}T15:00:00+08:00`;
	const point = (index: number, day: number, value: number): ChanPoint => ({ index, time: at(day), value });
	const emptyLevel = (): ChanLevel => ({ pivots: [], signals: [], beichi: [], state: 555, tip: 0 });
	const structure: ChanStructure = {
		bars: 30,
		strokes: [{ from: point(2, 1, 10), to: point(9, 8, 15), up: true }, { from: point(9, 8, 15), to: point(16, 15, 11), up: false }],
		segments: [{ from: point(2, 1, 10), to: point(16, 15, 11), up: false, tip: false }, { from: point(16, 15, 11), to: point(23, 22, 18), up: true, tip: true }],
		levels: {
			bi: {
				pivots: [
					{ from: { index: 4, time: at(3) }, to: { index: 12, time: at(11) }, high: 13, low: 11, extended: false },
					{ from: { index: 18, time: at(17) }, to: { index: 26, time: at(25) }, high: 16, low: 14, extended: true },
				],
				signals: [{ ...point(9, 8, 15), kind: -1, label: '一卖', edge: 1 }, { ...point(16, 15, 11), kind: 1, label: '一买', edge: -1 }, { ...point(19, 18, 12), kind: 3, label: '三买', edge: -1 }],
				beichi: [{ ...point(23, 22, 18), kind: 'trend', top: true, ratio: 0.6, ref: point(9, 8, 15) }, { ...point(28, 27, 13), kind: 'trend', top: false, ratio: 0.5, ref: point(16, 15, 11) }],
				state: 60,
				tip: 0,
			},
			duan: emptyLevel(),
			trend: emptyLevel(),
		},
	};
	const stamp = (day: number) => Date.parse(at(day));

	it('draws strokes and segments in the direction colour, then the selected level as pivots, signals and divergences', () => {
		const overlays = chanOverlays(structure, 'bi', colors, 'candle');
		expect(overlays.map((overlay) => overlay.id)).toEqual(['chan-stroke-0', 'chan-stroke-1', 'chan-segment-0', 'chan-segment-1', 'chan-pivot-0', 'chan-pivot-1', 'chan-signal-0', 'chan-signal-1', 'chan-signal-2', 'chan-beichi-0', 'chan-beichi-1']);

		const strokes = overlays.filter((overlay) => overlay.id.startsWith('chan-stroke'));
		expect(strokes.map((overlay) => overlay.kind === 'polyline' && [overlay.kind, overlay.color, overlay.dashed === true, overlay.points.map((item) => item.value)])).toEqual([
			['polyline', '#ff0000', false, [10, 15]],
			['polyline', '#00ff00', false, [15, 11]],
		]);
		const lastSegment = overlays.find((overlay) => overlay.id === 'chan-segment-1');
		expect(lastSegment?.kind === 'polyline' && [lastSegment.color, lastSegment.dashed === true, lastSegment.points.map((item) => item.time)]).toEqual(['#0000ff', false, [stamp(15), stamp(22)]]);

		const pivots = overlays.filter((overlay) => overlay.kind === 'rect');
		expect(pivots.map((overlay) => [overlay.from, overlay.to, overlay.top, overlay.bottom, overlay.color])).toEqual([
			[stamp(3), stamp(11), 13, 11, '#2476d2'],
			[stamp(17), stamp(25), 16, 14, '#b9770e'],
		]);

		const signals = overlays.filter((overlay) => overlay.id.startsWith('chan-signal'));
		expect(signals.map((overlay) => overlay.kind === 'marker' && [overlay.label, overlay.side, overlay.color, overlay.value])).toEqual([
			['一卖', 'above', '#00ff00', 15],
			['一买', 'below', '#ff0000', 11],
			['三买', 'below', '#ff0000', 12],
		]);

		const divergences = overlays.filter((overlay) => overlay.id.startsWith('chan-beichi'));
		expect(divergences.map((overlay) => overlay.kind === 'marker' && [overlay.label, overlay.side, overlay.color])).toEqual([
			['顶背驰', 'above', '#00ff00'],
			['底背驰', 'below', '#ff0000'],
		]);
	});

	// 段中枢级别：线段是主角，按方向画红绿实线；笔退成黄色虚线。
	it('makes segments the lead and fades strokes into a yellow dashed line on the segment level', () => {
		const overlays = chanOverlays(structure, 'duan', colors, 'candle');
		// 段级别没有结构，所以只剩底稿：两笔、两段。
		expect(overlays).toHaveLength(4);
		expect(overlays.every((overlay) => overlay.kind === 'polyline')).toBe(true);

		const strokes = overlays.filter((overlay) => overlay.id.startsWith('chan-stroke'));
		expect(strokes.map((overlay) => overlay.kind === 'polyline' && [overlay.color, overlay.dashed])).toEqual([
			['#ffff00', true],
			['#ffff00', true],
		]);
		const segments = overlays.filter((overlay) => overlay.id.startsWith('chan-segment'));
		expect(segments.map((overlay) => overlay.kind === 'polyline' && [overlay.color, overlay.dashed])).toEqual([
			['#00ff00', false],
			['#ff0000', false],
		]);
	});

	it('keeps the plain sketch when the selected level has no structure yet', () => {
		const overlays = chanOverlays(structure, 'trend', colors, 'candle');
		expect(overlays).toHaveLength(4);
		expect(overlays.every((overlay) => overlay.kind === 'polyline')).toBe(true);
		// 走势中枢仍是原来的画法：笔按方向红绿实线，线段单色。
		expect(overlays.find((overlay) => overlay.id === 'chan-segment-0')).toMatchObject({ color: '#0000ff', dashed: false });
		expect(overlays.find((overlay) => overlay.id === 'chan-stroke-0')).toMatchObject({ color: '#ff0000', dashed: false });
	});

	it('draws nothing on the intraday line chart or without a result', () => {
		expect(chanOverlays(structure, 'bi', colors, 'intraday')).toEqual([]);
		expect(chanOverlays(null, 'bi', colors, 'candle')).toEqual([]);
	});

	it('skips a single item whose time cannot be parsed instead of drawing a broken line', () => {
		const broken: ChanStructure = { ...structure, levels: { ...structure.levels, bi: { ...structure.levels.bi, signals: [{ ...point(9, 8, 15), kind: -1, label: '一卖', edge: 1, time: 'not a date' }] } } };
		const overlays = chanOverlays(broken, 'bi', colors, 'candle');
		expect(overlays.some((overlay) => overlay.id.startsWith('chan-signal'))).toBe(false);
		expect(overlays.filter((overlay) => overlay.kind === 'rect')).toHaveLength(2);
	});
});
