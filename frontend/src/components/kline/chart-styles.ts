import { useEffect, useState } from 'react';
import type { AxisCreateTicksParams, AxisTick, DeepPartial, Styles } from 'klinecharts';
import type { ChartPeriod } from '../../lib/kline-workspace';

// 图表是 canvas 绘制，读不到 CSS 变量，所以先把页面配色取出来再交给 klinecharts。
export type KLinePalette = {
	up: string;
	down: string;
	flat: string;
	text: string;
	muted: string;
	subtle: string;
	grid: string;
	surface: string;
	blue: string;
	amber: string;
	purple: string;
	cyan: string;
	yellow: string;
	font: string;
};

type ColorKey = Exclude<keyof KLinePalette, 'font'>;

const paletteVariables: Array<[ColorKey, string, string]> = [
	['up', '--up', '#e33b46'],
	['down', '--down', '#14865f'],
	['flat', '--muted', '#56657a'],
	['text', '--text', '#172033'],
	['muted', '--muted', '#56657a'],
	['subtle', '--subtle', '#7d899a'],
	['grid', '--line-soft', '#e8edf3'],
	['surface', '--theme-surface', '#ffffff'],
	['blue', '--blue', '#2476d2'],
	['amber', '--amber', '#b9770e'],
	['purple', '--purple', '#7651c9'],
	['cyan', '--theme-cyan', '#159aa0'],
];

export function readKLinePalette(target: Document = document): KLinePalette {
	const root = getComputedStyle(target.documentElement);
	const palette = { font: '' } as KLinePalette;
	for (const [key, name, fallback] of paletteVariables) palette[key] = root.getPropertyValue(name).trim() || fallback;
	// 主题里没有黄色变量：明黄按浅色 / 深色各给一个，浅色下压暗一点才在白底上看得清，深色下提亮。
	palette.yellow = target.documentElement.dataset.theme === 'dark' ? '#ffd43b' : '#f5b800';
	palette.font = getComputedStyle(target.body).fontFamily || '"Inter", "PingFang SC", "Microsoft YaHei", sans-serif';
	return palette;
}

// useKLinePalette 监听 data-theme，浅色 / 深色切换时重新取色。
export function useKLinePalette(): KLinePalette {
	const [palette, setPalette] = useState(() => readKLinePalette());
	useEffect(() => {
		const sync = () => setPalette(readKLinePalette());
		sync();
		const observer = new MutationObserver(sync);
		observer.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
		return () => observer.disconnect();
	}, []);
	return palette;
}

export function withAlpha(color: string, alpha: number): string {
	const hex = color.trim().replace(/^#/, '');
	if (hex.length !== 6 && hex.length !== 3) return color;
	const full = hex.length === 3 ? hex.split('').map((character) => character + character).join('') : hex;
	const channels = [0, 2, 4].map((offset) => Number.parseInt(full.slice(offset, offset + 2), 16));
	return `rgba(${channels[0]}, ${channels[1]}, ${channels[2]}, ${alpha})`;
}

// onColor 给一块纯色背景配可读的文字颜色：深色背景配浅字，浅色背景配深字。
export function onColor(background: string): string {
	const hex = background.trim().replace(/^#/, '');
	if (hex.length !== 6 && hex.length !== 3) return '#ffffff';
	const full = hex.length === 3 ? hex.split('').map((character) => character + character).join('') : hex;
	const luminance = [0, 2, 4]
		.map((offset) => Number.parseInt(full.slice(offset, offset + 2), 16) / 255)
		.map((channel) => (channel <= 0.03928 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4))
		.reduce((sum, channel, index) => sum + channel * [0.2126, 0.7152, 0.0722][index], 0);
	return luminance > 0.3 ? '#151719' : '#ffffff';
}

// trimEdgeTicks 去掉贴边的横轴刻度：刻度文字居中画在刻度上，贴边的那几个会被裁掉一半。
export function trimEdgeTicks({ defaultTicks, bounding }: AxisCreateTicksParams): AxisTick[] {
	return defaultTicks.filter((tick) => tick.coord > 28 && tick.coord < bounding.width - 28);
}

export function buildKLineStyles(palette: KLinePalette, mode: ChartPeriod['mode']): DeepPartial<Styles> {
	const axisText = { show: true, color: palette.muted, size: 11, weight: 400, family: palette.font };
	const crosshairLine = { show: true, style: 'dashed' as const, color: palette.subtle, size: 1, dashedValue: [4, 4] };
	const crosshairText = { show: true, color: onColor(palette.muted), size: 11, family: palette.font, weight: 500, backgroundColor: palette.muted, borderRadius: 4, paddingLeft: 4, paddingRight: 4, paddingTop: 2, paddingBottom: 2 };
	const lastPriceText = { show: true, color: onColor(palette.up), size: 11, family: palette.font, weight: 500, borderRadius: 3, paddingLeft: 4, paddingRight: 4, paddingTop: 2, paddingBottom: 2 };
	const line = (color: string) => ({ style: 'solid' as const, color, size: 1, smooth: false });
	return {
		grid: { horizontal: { show: true, style: 'dashed', color: palette.grid, dashedValue: [4, 4] }, vertical: { show: false } },
		candle: {
			type: mode === 'intraday' ? 'area' : 'candle_solid',
			bar: { upColor: palette.up, downColor: palette.down, noChangeColor: palette.flat, upBorderColor: palette.up, downBorderColor: palette.down, noChangeBorderColor: palette.flat, upWickColor: palette.up, downWickColor: palette.down, noChangeWickColor: palette.flat },
			area: { lineSize: 1.5, lineColor: palette.blue, smooth: false, backgroundColor: [{ offset: 0, color: withAlpha(palette.blue, 0.22) }, { offset: 1, color: withAlpha(palette.blue, 0) }], point: { show: true, color: palette.blue, radius: 3, rippleColor: withAlpha(palette.blue, 0.4), rippleRadius: 8, animation: true, animationDuration: 1600 } },
			priceMark: { high: { show: false }, low: { show: false }, last: { show: true, upColor: palette.up, downColor: palette.down, noChangeColor: palette.flat, text: lastPriceText } },
			tooltip: { showRule: 'none' },
		},
		indicator: {
			bars: [{ style: 'fill', upColor: palette.up, downColor: palette.down, noChangeColor: palette.flat }],
			lines: mode === 'intraday' ? [line(palette.purple)] : [line(palette.amber), line(palette.blue), line(palette.purple), line(palette.cyan)],
			lastValueMark: { show: false },
			tooltip: { showRule: 'always', title: { color: palette.muted }, legend: { color: palette.text } },
		},
		xAxis: { axisLine: { show: true, color: palette.grid }, tickLine: { show: false }, tickText: axisText },
		yAxis: { axisLine: { show: false }, tickLine: { show: false }, tickText: axisText },
		separator: { color: palette.grid },
		crosshair: { horizontal: { show: true, line: crosshairLine, text: crosshairText }, vertical: { show: true, line: crosshairLine, text: crosshairText } },
	};
}
