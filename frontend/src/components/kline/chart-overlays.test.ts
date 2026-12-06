import { describe, expect, it, vi } from 'vitest';
import { registerOverlay } from 'klinecharts';
import { type ChartBar, type ChartOverlay } from '../../lib/kline-workspace';
import { KLINE_OVERLAY_GROUP, markerFigures, OVERLAY_NAMES, polylineFigure, rectFigures, registerKLineOverlays, toOverlayCreates } from './chart-overlays';
import { buildKLineStyles, onColor, trimEdgeTicks, withAlpha } from './chart-styles';

vi.mock('klinecharts', () => ({ registerOverlay: vi.fn() }));

const meta = { source: 'eastmoney', fetched_at: '', latency_ms: 0, stale: false };
function bar(time: string, high: number, low: number): ChartBar {
	return { symbol: '600519.SH', time, timestamp: new Date(time).getTime(), open: low, high, low, close: low, volume: 1, amount: 1, meta };
}
const bars = [
	bar('2026-11-18T15:00:00+08:00', 12, 9),
	bar('2026-11-19T15:00:00+08:00', 20, 10),
	bar('2026-11-20T15:00:00+08:00', 21, 18),
];
const at = (index: number) => ({ dataIndex: index, timestamp: bars[index].timestamp });

describe('toOverlayCreates', () => {
	it('resolves each anchor time to its bar and keeps the overlay read-only', () => {
		const overlays: ChartOverlay[] = [
			{ kind: 'polyline', id: 'bi', points: [{ time: bars[0].timestamp, value: 9 }, { time: bars[2].timestamp, value: 21 }], color: '#112233', dashed: true },
			{ kind: 'rect', id: 'pivot', from: bars[0].timestamp, to: bars[2].timestamp, top: 21, bottom: 9, color: '#445566' },
			{ kind: 'marker', id: 'buy', time: bars[1].timestamp, value: 10, label: '一买', color: '#778899', side: 'below' },
		];

		expect(toOverlayCreates(overlays, bars)).toEqual([
			{ name: OVERLAY_NAMES.polyline, groupId: KLINE_OVERLAY_GROUP, lock: true, points: [{ ...at(0), value: 9 }, { ...at(2), value: 21 }], extendData: { color: '#112233', dashed: true } },
			{ name: OVERLAY_NAMES.rect, groupId: KLINE_OVERLAY_GROUP, lock: true, points: [{ ...at(0), value: 21 }, { ...at(2), value: 9 }], extendData: { color: '#445566' } },
			{ name: OVERLAY_NAMES.marker, groupId: KLINE_OVERLAY_GROUP, lock: true, points: [{ ...at(1), value: 10 }], extendData: { color: '#778899', label: '一买', side: 'below' } },
		]);
	});

	it('skips overlays whose anchor is not part of the loaded bars', () => {
		const missing = bars[0].timestamp - 60_000;
		const overlays: ChartOverlay[] = [
			{ kind: 'polyline', id: 'bi', points: [{ time: missing, value: 9 }, { time: bars[2].timestamp, value: 21 }], color: '#000000' },
			{ kind: 'polyline', id: 'single', points: [{ time: bars[2].timestamp, value: 21 }], color: '#000000' },
			{ kind: 'rect', id: 'pivot', from: missing, to: bars[2].timestamp, top: 21, bottom: 9, color: '#000000' },
			{ kind: 'marker', id: 'buy', time: missing, value: 10, label: '买', color: '#000000', side: 'above' },
		];
		expect(toOverlayCreates(overlays, bars)).toEqual([]);
	});
});

describe('overlay figures', () => {
	it('draws a marker as a dot plus a label below or above the point', () => {
		const below = markerFigures(100, 200, { color: '#e33b46', label: '高', side: 'below' });
		const above = markerFigures(100, 200, { color: '#14865f', label: '低', side: 'above' });
		expect(below.map((figure) => figure.type)).toEqual(['circle', 'text']);
		expect(below[0].attrs).toEqual({ x: 100, y: 200, r: 3.5 });
		expect(below[1].attrs).toMatchObject({ x: 100, y: 209, text: '高', baseline: 'top' });
		expect(above[1].attrs).toMatchObject({ y: 191, text: '低', baseline: 'bottom' });
		expect(below.every((figure) => figure.ignoreEvent === true)).toBe(true);
	});

	it('draws a rect from its two corners', () => {
		const [figure] = rectFigures({ x: 10, y: 30 }, { x: 110, y: 80 }, { color: '#445566' });
		expect(figure.type).toBe('rect');
		expect(figure.attrs).toEqual({ x: 10, y: 30, width: 100, height: 50 });
	});

	it('draws a polyline solid by default and as a thick dashed line when asked to fade into the background', () => {
		const solid = polylineFigure([{ x: 0, y: 10 }, { x: 100, y: 50 }], { color: '#112233' });
		const dashed = polylineFigure([{ x: 0, y: 10 }, { x: 100, y: 50 }], { color: '#f5b800', dashed: true });
		expect(solid.styles).toMatchObject({ style: 'solid', color: '#112233', size: 1.5, dashedValue: [6, 4] });
		expect(dashed.styles).toMatchObject({ style: 'dashed', color: '#f5b800', size: 2.5, dashedValue: [6, 4] });
		expect(dashed.ignoreEvent).toBe(true);
	});
});

describe('registerKLineOverlays', () => {
	it('registers the three templates only once', () => {
		vi.mocked(registerOverlay).mockClear();
		registerKLineOverlays();
		registerKLineOverlays();
		expect(vi.mocked(registerOverlay).mock.calls.map((call) => call[0].name)).toEqual([OVERLAY_NAMES.polyline, OVERLAY_NAMES.rect, OVERLAY_NAMES.marker]);
	});
});

describe('chart styles', () => {
	const palette = { up: '#e33b46', down: '#14865f', flat: '#56657a', text: '#172033', muted: '#56657a', subtle: '#7d899a', grid: '#e8edf3', surface: '#ffffff', blue: '#2476d2', amber: '#b9770e', purple: '#7651c9', cyan: '#159aa0', yellow: '#f5b800', font: 'Inter' };

	it('switches the main series between candles and the intraday area line', () => {
		const candle = buildKLineStyles(palette, 'candle').candle!;
		const intraday = buildKLineStyles(palette, 'intraday').candle!;
		expect(candle.type).toBe('candle_solid');
		expect(intraday.type).toBe('area');
		expect(candle.bar).toMatchObject({ upColor: '#e33b46', downColor: '#14865f' });
		expect(buildKLineStyles(palette, 'candle').indicator!.lines).toHaveLength(4);
		expect(buildKLineStyles(palette, 'intraday').indicator!.lines).toHaveLength(1);
	});

	it('drops x-axis ticks whose centred label would be clipped at either edge', () => {
		const ticks = [0, 20, 400, 1260, 1295].map((coord) => ({ coord, value: coord, text: String(coord) }));
		const kept = trimEdgeTicks({ defaultTicks: ticks, bounding: { width: 1295, height: 22, left: 0, right: 1295, top: 0, bottom: 22 }, range: {} as never });
		expect(kept.map((item) => item.coord)).toEqual([400, 1260]);
	});

	it('turns hex colours into translucent fills and picks a readable text colour', () => {
		expect(withAlpha('#2476d2', 0.5)).toBe('rgba(36, 118, 210, 0.5)');
		expect(withAlpha('rgb(1, 2, 3)', 0.5)).toBe('rgb(1, 2, 3)');
		expect(onColor('#e33b46')).toBe('#ffffff');
		expect(onColor('#ff7c86')).toBe('#151719');
	});
});
