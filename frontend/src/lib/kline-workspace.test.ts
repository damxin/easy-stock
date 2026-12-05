import { describe, expect, it } from 'vitest';
import { type KLine } from './backend';
import { barChangePercent, extremePointOverlays, findChartPeriod, klineRequestKey, klineSourceLabel, prepareChartLines, pricePrecisionOf, toChartBars } from './kline-workspace';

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
	it('separates backends, symbols, periods and limits', () => {
		const day = findChartPeriod('day');
		expect(new Set([
			klineRequestKey('http://a', '600519.SH', day, 800),
			klineRequestKey('http://b', '600519.SH', day, 800),
			klineRequestKey('http://a', '000001.SZ', day, 800),
			klineRequestKey('http://a', '600519.SH', day, 1600),
			klineRequestKey('http://a', '600519.SH', findChartPeriod('5m'), 800),
		]).size).toBe(5);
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
