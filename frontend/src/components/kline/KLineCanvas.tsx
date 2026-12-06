import { dispose, init, type Chart } from 'klinecharts';
import { useEffect, useRef } from 'react';
import { type ChartBar, type ChartOverlay, type ChartPeriod } from '../../lib/kline-workspace';
import { KLINE_OVERLAY_GROUP, registerKLineOverlays, toOverlayCreates } from './chart-overlays';
import { buildKLineStyles, trimEdgeTicks, type KLinePalette } from './chart-styles';

type Props = {
	bars: ChartBar[];
	period: ChartPeriod;
	overlays: ChartOverlay[];
	palette: KLinePalette;
	pricePrecision: number;
	onCrosshair: (bar: ChartBar | null, index: number) => void;
};

const VOLUME_PANE_ID = 'kline-volume-pane';
const MACD_PANE_ID = 'kline-macd-pane';
const MA_INDICATOR_ID = 'kline-ma';
const MACD_INDICATOR_ID = 'kline-macd';

// 指标线样式；和 chart-styles 里的线保持同样的实线、1px。
function lineStyle(color: string) {
	return { style: 'solid' as const, color, size: 1, smooth: false };
}
// A 股习惯看 5 / 10 / 20 / 60 均线（库里默认是 5 / 10 / 30 / 60）；分时只有一条 20 点均线，和弹窗里的分时图一致。
const MA_PARAMS = { candle: [5, 10, 20, 60], intraday: [20] } as const;

// 成交量这类大数按 A 股习惯显示「万 / 亿」，替代库默认的 K / M / B。
export function formatBigNumber(value: string | number): string {
	const number = Number(value);
	if (!Number.isFinite(number)) return String(value);
	const sign = number < 0 ? '-' : '';
	const absolute = Math.abs(number);
	if (absolute >= 100_000_000) return `${sign}${(absolute / 100_000_000).toFixed(2)}亿`;
	if (absolute >= 10_000) return `${sign}${(absolute / 10_000).toFixed(1)}万`;
	return number.toString();
}

// 分时图一屏看完整个交易日：库默认每根 10 像素宽、停在最新一段，只能看到半天；这里把每根压到刚好放得下。
function fitIntradayBars(chart: Chart, count: number) {
	if (count <= 0) return;
	const size = chart.getSize('candle_pane', 'main');
	if (!size || size.width <= 0) return;
	const space = Math.floor(((size.width - chart.getOffsetRightDistance()) / count) * 100) / 100;
	if (space >= 1) chart.setBarSpace(space);
	chart.scrollToRealTime();
}

// KLineCanvas 是 klinecharts 的 React 封装：负责初始化与销毁，并把数据、样式、叠加层同步给图表实例。
export function KLineCanvas({ bars, period, overlays, palette, pricePrecision, onCrosshair }: Props) {
	const containerRef = useRef<HTMLDivElement | null>(null);
	const chartRef = useRef<Chart | null>(null);
	const crosshairRef = useRef(onCrosshair);
	crosshairRef.current = onCrosshair;
	const latest = useRef({ period, bars });
	latest.current = { period, bars };

	useEffect(() => {
		const container = containerRef.current;
		if (!container) return;
		registerKLineOverlays();
		const chart = init(container, { locale: 'zh-CN', timezone: 'Asia/Shanghai' });
		if (!chart) return;
		chartRef.current = chart;
		chart.setFormatter({ formatBigNumber });
		chart.setThousandsSeparator({ sign: '' });
		chart.overrideXAxis({ createTicks: trimEdgeTicks });
		chart.createIndicator({ name: 'MA', id: MA_INDICATOR_ID, paneId: 'candle_pane' }, true);
		chart.createIndicator({ name: 'VOL', id: 'kline-volume', paneId: VOLUME_PANE_ID });
		chart.setPaneOptions({ id: VOLUME_PANE_ID, height: 96 });
		// MACD 用库内置的 12 / 26 / 9，和缠论背驰算面积用的是同一组参数，图上看到的柱子和背驰标记对得上。
		// 它是独立窗格，放在成交量下面。
		chart.createIndicator({ name: 'MACD', id: MACD_INDICATOR_ID, paneId: MACD_PANE_ID });
		chart.setPaneOptions({ id: MACD_PANE_ID, height: 96 });
		// 分时图跟着容器宽度重新铺满。
		const observer = new ResizeObserver(() => {
			if (latest.current.period.mode === 'intraday') fitIntradayBars(chart, latest.current.bars.length);
		});
		observer.observe(container);
		// 库的十字光标回调只给鼠标坐标，对应的 K 线要自己按横坐标换算下标。
		const handleCrosshair = (data?: unknown) => {
			const active = chartRef.current;
			const x = (data as { x?: unknown } | undefined)?.x;
			if (!active || typeof x !== 'number') return;
			const [point] = active.convertFromPixel([{ x }], { paneId: 'candle_pane' }) as Array<{ dataIndex?: number }>;
			const index = point?.dataIndex;
			crosshairRef.current(typeof index === 'number' ? (active.getDataList()[index] as ChartBar | undefined) || null : null, typeof index === 'number' ? index : -1);
		};
		chart.subscribeAction('onCrosshairChange', handleCrosshair);
		return () => {
			observer.disconnect();
			chart.unsubscribeAction('onCrosshairChange', handleCrosshair);
			dispose(chart);
			chartRef.current = null;
		};
	}, []);

	useEffect(() => {
		const chart = chartRef.current;
		if (!chart) return;
		chart.setStyles(buildKLineStyles(palette, period.mode));
		// 指标的线色按「该指标内第几条线」取，全局那份已被均线占满；MACD 单独给两条线的颜色，随主题更新。
		// setStyles 只合并全局样式，不会覆盖指标自己的 styles，所以这里每次重设即可。
		chart.overrideIndicator({ name: 'MACD', id: MACD_INDICATOR_ID, paneId: MACD_PANE_ID, styles: { lines: [lineStyle(palette.blue), lineStyle(palette.purple)] } });
	}, [palette, period.mode]);

	useEffect(() => {
		const chart = chartRef.current;
		if (!chart) return;
		chart.setSymbol({ ticker: bars[0]?.symbol || '', pricePrecision, volumePrecision: 0 });
		chart.setPeriod({ span: period.span, type: period.type });
		chart.overrideIndicator({ name: 'MA', id: MA_INDICATOR_ID, calcParams: [...MA_PARAMS[period.mode]] });
		chart.setDataLoader({ getBars: ({ callback }) => { callback(bars, false); } });
		if (period.mode === 'intraday') fitIntradayBars(chart, bars.length);
	}, [bars, period, pricePrecision]);

	useEffect(() => {
		const chart = chartRef.current;
		if (!chart) return;
		chart.removeOverlay({ groupId: KLINE_OVERLAY_GROUP });
		const creates = toOverlayCreates(overlays, bars);
		if (creates.length) chart.createOverlay(creates as Parameters<Chart['createOverlay']>[0]);
	}, [overlays, bars]);

	return <div className="kline-canvas" ref={containerRef} onMouseLeave={() => onCrosshair(null, -1)} />;
}
