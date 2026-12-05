// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { type KLine, requestJSON } from '../../lib/backend';
import { KLineWorkspace } from './KLineWorkspace';

const { chart } = vi.hoisted(() => {
	const chart = {
		setFormatter: vi.fn(), setThousandsSeparator: vi.fn(), createIndicator: vi.fn(), setPaneOptions: vi.fn(),
		subscribeAction: vi.fn(), unsubscribeAction: vi.fn(), setStyles: vi.fn(), setSymbol: vi.fn(), setPeriod: vi.fn(),
		overrideIndicator: vi.fn(), setDataLoader: vi.fn(), removeOverlay: vi.fn(), createOverlay: vi.fn(),
		convertFromPixel: vi.fn(), getDataList: vi.fn(),
		getSize: vi.fn(() => ({ width: 1295, height: 580, left: 0, right: 1295, top: 0, bottom: 580 })), getOffsetRightDistance: vi.fn(() => 80),
		setBarSpace: vi.fn(), scrollToRealTime: vi.fn(), overrideXAxis: vi.fn(),
	};
	return { chart };
});
vi.mock('klinecharts', () => ({ init: vi.fn(() => chart), dispose: vi.fn(), registerOverlay: vi.fn() }));
vi.mock('../../lib/backend', async (importOriginal) => ({
	...await importOriginal<typeof import('../../lib/backend')>(), requestJSON: vi.fn(),
}));

const meta = { source: 'eastmoney', fetched_at: '', latency_ms: 0, stale: false };
// 行情缓存按后端地址区分，每个测试用独立地址，互不命中缓存。
let backendIndex = 0;
function openWorkspace() {
	return render(<KLineWorkspace config={{ backendUrl: `http://fixture.invalid/${++backendIndex}`, token: '' }} refreshKey={0} />);
}
function bar(time: string, open: number, high: number, low: number, close: number): KLine {
	return { symbol: '600519.SH', time, open, high, low, close, volume: 123_456, amount: 2_345_678, meta };
}
const daily = [
	bar('2026-11-18T15:00:00+08:00', 10, 12, 9, 11),
	bar('2026-11-19T15:00:00+08:00', 11, 20, 10, 19),
	bar('2026-11-20T15:00:00+08:00', 19, 21, 18, 18.5),
];
const minute = [bar('2026-11-19T14:55:00+08:00', 18, 19, 17, 18.5), bar('2026-11-19T15:00:00+08:00', 18.5, 19, 18, 19), bar('2026-11-20T09:31:00+08:00', 19, 19.5, 18.5, 19.2), bar('2026-11-20T09:32:00+08:00', 19.2, 19.6, 19, 19.4)];
const directory = [
	{ symbol: '600519.SH', code: '600519', name: '贵州茅台' },
	{ symbol: '000001.SZ', code: '000001', name: '平安银行' },
];

function linesFor(period: string) {
	if (period === 'day') return daily;
	if (period === '5') return minute.slice(2);
	if (period === '1') return minute;
	return daily;
}

// mockBackend 用固定基址解析查询参数；后缀不影响结果。
function mockBackend(kline: (path: string) => Promise<{ data: KLine[] }> = async (path) => ({ data: linesFor(new URL(path, 'http://fixture.invalid').searchParams.get('period') || 'day') })) {
	vi.mocked(requestJSON).mockImplementation((_config, path) => {
		if (path === '/api/v1/instruments') return Promise.resolve({ data: { stocks: directory, total: directory.length, source: 'test', updated_at: '', expires_at: '', stale: false } }) as never;
		if (path.startsWith('/api/v1/quotes/kline?')) return kline(path) as never;
		return Promise.reject(new Error(`unexpected request ${path}`)) as never;
	});
}

function klineCalls() {
	return vi.mocked(requestJSON).mock.calls.map((call) => call[1]).filter((path) => path.startsWith('/api/v1/quotes/kline?'));
}

function chartBars() {
	const loader = chart.setDataLoader.mock.calls.at(-1)?.[0] as { getBars: (params: { callback: (bars: KLine[]) => void }) => void };
	const callback = vi.fn();
	loader.getBars({ callback });
	return callback.mock.calls[0][0] as KLine[];
}

// waitChartBars 等图表收到指定根数的 K 线再继续断言。
function waitChartBars(count: number) {
	return waitFor(() => expect(chartBars()).toHaveLength(count));
}

	beforeEach(() => {
		window.localStorage.clear();
		vi.clearAllMocks();
		// jsdom 没有 ResizeObserver；图表封装用它监听容器尺寸。
		vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
	chart.convertFromPixel.mockReturnValue([{ dataIndex: 0 }]);
	chart.getDataList.mockReturnValue([]);
	mockBackend();
});

afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
});

describe('KLineWorkspace', () => {
	it('loads the day chart for the default symbol and labels the real data source', async () => {
		openWorkspace();

		expect(await screen.findByRole('heading', { name: '贵州茅台' })).toBeTruthy();
		expect(klineCalls()).toEqual(['/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=800']);
		expect(document.querySelector('.kline-foot')?.textContent).toContain('数据来源：东方财富 · 前复权 · 共 3 根日K');
		expect(chartBars().map((item) => item.close)).toEqual([11, 19, 18.5]);
	});

	it('requests the new period and tells the chart about it', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		await waitChartBars(3);

		fireEvent.click(screen.getByRole('tab', { name: '5分' }));

		await waitFor(() => expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=600519.SH&period=5&limit=960'));
		await waitChartBars(2);
		expect(chart.setPeriod.mock.calls.at(-1)?.[0]).toEqual({ span: 5, type: 'minute' });
	});

	it('keeps only the latest trading day for the intraday period', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		await waitChartBars(3);

		fireEvent.click(screen.getByRole('tab', { name: '分时' }));

		await waitFor(() => expect(chart.setPeriod.mock.calls.at(-1)?.[0]).toEqual({ span: 1, type: 'minute' }));
		expect(chartBars().map((item) => item.time.slice(0, 10))).toEqual(['2026-11-20', '2026-11-20']);
		// 日线数据一次、分时数据一次：日线没有被当成分时画出来过。
		expect(chart.setDataLoader).toHaveBeenCalledTimes(2);
		// 分时一屏铺满整个交易日：(图宽 1295 - 右侧留白 80) / 2 根。
		expect(chart.setBarSpace).toHaveBeenCalledWith(607.5);
		expect(chart.scrollToRealTime).toHaveBeenCalled();
	});

	it('leaves candle periods at the library default width', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		await waitChartBars(3);

		expect(chart.setBarSpace).not.toHaveBeenCalled();
	});

	it('ignores a superseded response that arrives after the period changed', async () => {
		// 切到分时的瞬间，日线请求才返回：它的数据不能盖到分时上。
		let releaseDaily!: (payload: { data: KLine[] }) => void;
		mockBackend((path) => {
			const period = new URL(path, 'http://fixture.invalid').searchParams.get('period');
			return period === 'day' ? new Promise((resolve) => { releaseDaily = resolve; }) : Promise.resolve({ data: linesFor(period || 'day') });
		});
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });

		fireEvent.click(screen.getByRole('tab', { name: '分时' }));
		await waitChartBars(2);

		releaseDaily({ data: daily });
		await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });

		expect(chartBars().map((item) => item.time.slice(0, 10))).toEqual(['2026-11-20', '2026-11-20']);
		expect(chart.setDataLoader).toHaveBeenCalledTimes(1);
	});

	it('scales the requested bar count from the selector', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });

		fireEvent.change(screen.getByLabelText('加载根数'), { target: { value: '2' } });

		await waitFor(() => expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=1600'));
	});

	it('shows the failure and retries on request', async () => {
		let fail = true;
		mockBackend(async (path) => {
			if (fail) throw new Error('行情源不可用');
			return { data: linesFor(new URL(path, 'http://fixture.invalid').searchParams.get('period') || 'day') };
		});
		openWorkspace();

		expect(await screen.findByText('行情源不可用')).toBeTruthy();
		fail = false;
		fireEvent.click(screen.getByRole('button', { name: '重试' }));

		expect(await screen.findByRole('heading', { name: '贵州茅台' })).toBeTruthy();
		expect(klineCalls()).toHaveLength(2);
	});

	it('switches the symbol from the search suggestions', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });

		fireEvent.change(screen.getByLabelText('搜索股票或 ETF'), { target: { value: '平安' } });
		fireEvent.click((await screen.findByRole('option', { name: /平安银行/ })).querySelector('button')!);

		expect(await screen.findByRole('heading', { name: '平安银行' })).toBeTruthy();
		expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=000001.SZ&period=day&limit=800');
		expect(window.localStorage.getItem('easy-stock.kline-symbol.v1')).toBe('{"symbol":"000001.SZ","name":"平安银行"}');
	});

	it('marks the range high and low through the overlay layer', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });

		await waitFor(() => expect(chart.createOverlay).toHaveBeenCalled());
		const creates = chart.createOverlay.mock.calls.at(-1)?.[0] as Array<{ name: string; groupId: string; lock: boolean; points: Array<{ dataIndex: number; value: number }>; extendData: { label: string } }>;
		expect(creates.map((item) => [item.extendData.label, item.points[0].dataIndex, item.points[0].value])).toEqual([['高', 2, 21], ['低', 0, 9]]);
		expect(creates.every((item) => item.groupId === 'kline-analysis' && item.lock === true)).toBe(true);
	});

	it('shows the bar under the crosshair in the quote strip', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		const handleCrosshair = chart.subscribeAction.mock.calls.find((call) => call[0] === 'onCrosshairChange')?.[1] as (data: { x: number }) => void;
		const bars = chartBars();
		chart.convertFromPixel.mockReturnValue([{ dataIndex: 1 }]);
		chart.getDataList.mockReturnValue(bars);

		await act(async () => { handleCrosshair({ x: 120 }); });

		const cells = [...document.querySelectorAll('.kline-quote strong')].map((item) => item.textContent);
		expect(cells.slice(1, 6)).toEqual(['11.00', '20.00', '10.00', '19.00', '+72.73%']);
	});
});
