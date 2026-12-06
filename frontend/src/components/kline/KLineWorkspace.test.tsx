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
// 缠论接口的固定返回：一根向上笔、一个段中枢和一个一买（标签 1b），都挂在缺省的段级别上；笔 / 走势级别没有结构。
const chan = {
	bars: 3,
	strokes: [{ from: { index: 0, time: '2026-11-18T15:00:00+08:00', value: 9 }, to: { index: 1, time: '2026-11-19T15:00:00+08:00', value: 20 }, up: true }],
	segments: [],
	levels: {
		bi: { pivots: [], signals: [], beichi: [], state: 60, tip: 0 },
		duan: { pivots: [{ from: { index: 0, time: '2026-11-18T15:00:00+08:00' }, to: { index: 2, time: '2026-11-20T15:00:00+08:00' }, high: 19, low: 12, extended: false }], signals: [{ index: 0, time: '2026-11-18T15:00:00+08:00', value: 9, kind: 1, label: '1b', edge: -1 }], beichi: [], state: 60, tip: 0 },
		trend: { pivots: [], signals: [], beichi: [], state: 555, tip: 0 },
	},
};

function linesFor(period: string) {
	if (period === 'day') return daily;
	if (period === '5') return minute.slice(2);
	if (period === '1') return minute;
	return daily;
}

// mockBackend 用固定基址解析查询参数；后缀不影响结果。
const allSources = [
	{ id: 'mysql', name: '本地 MySQL 行情库', available: true },
	{ id: 'tdx', name: '通达信', available: true },
	{ id: 'eastmoney', name: '东方财富', available: true },
	{ id: 'sina', name: '新浪财经', available: true },
];
// chanResult 让用例自己决定缠论接口是返回结构还是报错。
function mockBackend(kline: (path: string) => Promise<{ data: KLine[] }> = async (path) => ({ data: linesFor(new URL(path, 'http://fixture.invalid').searchParams.get('period') || 'day') }), sources: Array<{ id: string; name: string; available: boolean }> = allSources, chanResult: { data: unknown } | Error = { data: chan }) {
	vi.mocked(requestJSON).mockImplementation((_config, path) => {
		if (path === '/api/v1/instruments') return Promise.resolve({ data: { stocks: directory, total: directory.length, source: 'test', updated_at: '', expires_at: '', stale: false } }) as never;
		if (path === '/api/v1/quotes/kline/sources') return Promise.resolve({ data: sources }) as never;
		if (path.startsWith('/api/v1/quotes/kline?')) return kline(path) as never;
		if (path.startsWith('/api/v1/quotes/kline/chan?')) return chanResult instanceof Error ? Promise.reject(chanResult) as never : Promise.resolve(chanResult) as never;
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
		expect(klineCalls()).toEqual(['/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=800&source=mysql']);
		expect(document.querySelector('.kline-foot')?.textContent).toContain('数据来源：东方财富 · 前复权（指定：MySQL） · 共 3 根日K');
		expect(chartBars().map((item) => item.close)).toEqual([11, 19, 18.5]);
	});

	it('requests the new period and tells the chart about it', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		await waitChartBars(3);

		fireEvent.change(screen.getByLabelText('K线周期'), { target: { value: '5m' } });

		await waitFor(() => expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=600519.SH&period=5&limit=960&source=mysql'));
		await waitChartBars(2);
		expect(chart.setPeriod.mock.calls.at(-1)?.[0]).toEqual({ span: 5, type: 'minute' });
	});

	it('keeps only the latest trading day for the intraday period', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		await waitChartBars(3);

		fireEvent.change(screen.getByLabelText('K线周期'), { target: { value: 'intraday' } });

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

	it('shows MACD in its own pane below the volume pane', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });

		const indicators = chart.createIndicator.mock.calls.map((call) => call[0] as { name: string; id: string; paneId?: string });
		const names = indicators.map((item) => item.name);
		expect(names).toEqual(expect.arrayContaining(['MA', 'VOL', 'MACD']));
		// 三个指标各在自己的窗格里：MACD 不和成交量挤在一起。
		const volume = indicators.find((item) => item.name === 'VOL')!;
		const macd = indicators.find((item) => item.name === 'MACD')!;
		expect(macd.paneId).not.toBe(volume.paneId);
		expect(names.indexOf('MACD')).toBeGreaterThan(names.indexOf('VOL'));
		expect(chart.setPaneOptions).toHaveBeenCalledWith({ id: macd.paneId, height: expect.any(Number) });
		// DIF / DEA 两条线单独配色，随主题更新；不借用均线的线色。
		const styled = chart.overrideIndicator.mock.calls.map((call) => call[0] as { name: string; id: string; styles?: { lines?: unknown[] } }).filter((item) => item.name === 'MACD');
		expect(styled.length).toBeGreaterThan(0);
		expect(styled.at(-1)!.styles!.lines).toHaveLength(2);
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

		fireEvent.change(screen.getByLabelText('K线周期'), { target: { value: 'intraday' } });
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

		await waitFor(() => expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=1600&source=mysql'));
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
		expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=000001.SZ&period=day&limit=800&source=mysql');
		expect(window.localStorage.getItem('easy-stock.kline-symbol.v1')).toBe('{"symbol":"000001.SZ","name":"平安银行"}');
	});

	it('asks the backend for every bar when 全部 is selected', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });

		fireEvent.change(screen.getByLabelText('加载根数'), { target: { value: 'all' } });

		await waitFor(() => expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=all&source=mysql'));
	});

	it('hints that older bars are off screen once more than the base limit is loaded', async () => {
		mockBackend(async (path) => {
			const limit = Number(new URL(path, 'http://fixture.invalid').searchParams.get('limit'));
			return { data: Array.from({ length: limit }, (_, index) => bar(new Date(Date.UTC(2020, 0, 1) + index * 86_400_000).toISOString(), 10, 12, 9, 11)) };
		});
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		await waitChartBars(800);
		expect(screen.queryByText(/向左拖动或滚轮缩小/)).toBeNull();

		fireEvent.change(screen.getByLabelText('加载根数'), { target: { value: '2' } });

		expect(await screen.findByText('已加载 1600 根 · 向左拖动或滚轮缩小查看更早历史')).toBeTruthy();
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

	it('switches the pinned data source and remembers it', async () => {
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });

		fireEvent.change(screen.getByLabelText('数据来源'), { target: { value: 'tdx' } });

		await waitFor(() => expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=800&source=tdx'));
		expect(window.localStorage.getItem('easy-stock.kline-source.v1')).toBe('tdx');
	});

	it('offers automatic fallback when the pinned source fails', async () => {
		mockBackend(async (path) => {
			if (new URL(path, 'http://fixture.invalid').searchParams.get('source') === 'mysql') throw new Error('该 K 线来源未配置或不可用: mysql');
			return { data: daily };
		});
		openWorkspace();

		expect(await screen.findByText('该 K 线来源未配置或不可用: mysql')).toBeTruthy();
		fireEvent.click(screen.getByRole('button', { name: '改用自动降级' }));

		await waitFor(() => expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=800&source=auto'));
	});

	it('falls back to automatic once when the default source is not configured', async () => {
		mockBackend(undefined, [{ id: 'mysql', name: '本地 MySQL 行情库', available: false }, { id: 'tdx', name: '通达信', available: true }, { id: 'eastmoney', name: '东方财富', available: true }, { id: 'sina', name: '新浪财经', available: true }]);
		openWorkspace();

		await waitFor(() => expect(klineCalls().at(-1)).toBe('/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=800&source=auto'));
		expect(await screen.findByText('MySQL 未配置，已改用自动降级')).toBeTruthy();
	});
});

describe('KLineWorkspace chan overlays', () => {
	// 级别切换后要看最新一次请求，不是第一次。
	const chanCall = () => vi.mocked(requestJSON).mock.calls.map((call) => call[1]).filter((path) => path.startsWith('/api/v1/quotes/kline/chan?')).at(-1);
	const created = () => (chart.createOverlay.mock.calls.at(-1)?.[0] as Array<{ name: string; points: Array<{ dataIndex: number; value: number }>; extendData: { label?: string; color: string } }>);

	// 打开缠论后，分析请求的行情参数必须与图上 K 线的请求完全一致。
	it('asks for the structure with the same quotation parameters and draws it through the overlay layer', async () => {
		mockBackend();
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		await waitChartBars(3);
		expect(chanCall()).toBeUndefined();

		fireEvent.click(screen.getByRole('checkbox', { name: '缠论' }));

		// 缺省级别是段中枢。
		await waitFor(() => expect(chanCall()).toBe('/api/v1/quotes/kline/chan?symbol=600519.SH&period=day&limit=800&source=mysql&mode=duan'));
		expect(screen.getByLabelText('缠论级别')).toHaveProperty('value', 'duan');
		await waitFor(() => expect(created()?.some((item) => item.name === 'easyStockRect')).toBe(true));
		const overlays = created()!;
		const rect = overlays.find((item) => item.name === 'easyStockRect')!;
		expect(rect.points.map((point) => [point.dataIndex, point.value])).toEqual([[0, 19], [2, 12]]);
		const marker = overlays.find((item) => item.extendData.label === '1b')!;
		expect(marker.points[0]).toMatchObject({ dataIndex: 0, value: 9 });
		expect(overlays.find((item) => item.name === 'easyStockPolyline')!.points.map((point) => point.dataIndex)).toEqual([0, 1]);
		// 极值点标记仍在，缠论叠加在它后面。
		expect(overlays.map((item) => item.extendData.label).filter(Boolean)).toEqual(['高', '低', '1b']);
		expect(document.querySelector('.kline-foot')?.textContent).toContain('缠论：1 笔 · 0 段 · 1 个中枢 · 1 个买卖点');
	});

	it('re-requests with the selected level and clears the layers when switched off', async () => {
		mockBackend();
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		fireEvent.click(screen.getByRole('checkbox', { name: '缠论' }));
		await waitFor(() => expect(created()?.some((item) => item.name === 'easyStockRect')).toBe(true));

		fireEvent.change(screen.getByLabelText('缠论级别'), { target: { value: 'bi' } });
		await waitFor(() => expect(chanCall()).toContain('&mode=bi'));
		// 笔级别没有结构：中枢矩形消失，只剩底稿和极值点。
		await waitFor(() => expect(created()?.some((item) => item.name === 'easyStockRect')).toBe(false));

		fireEvent.click(screen.getByRole('checkbox', { name: '缠论' }));
		await waitFor(() => expect(created()?.some((item) => item.name === 'easyStockPolyline')).toBe(false));
		expect(created()?.map((item) => item.extendData.label)).toEqual(['高', '低']);
	});

	it('keeps the chart when the analysis fails and says so in the footer', async () => {
		mockBackend(undefined, allSources, new Error('缠论引擎异常'));
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		fireEvent.click(screen.getByRole('checkbox', { name: '缠论' }));

		expect(await screen.findByText('缠论结构暂不可用：缠论引擎异常')).toBeTruthy();
		expect(chartBars()).toHaveLength(3);
	});

	it('disables the overlays on the intraday period', async () => {
		mockBackend();
		openWorkspace();
		await screen.findByRole('heading', { name: '贵州茅台' });
		fireEvent.click(screen.getByRole('checkbox', { name: '缠论' }));
		await waitFor(() => expect(created()?.some((item) => item.name === 'easyStockRect')).toBe(true));

		fireEvent.change(screen.getByLabelText('K线周期'), { target: { value: 'intraday' } });

		await waitFor(() => expect(screen.getByRole('checkbox', { name: '缠论' })).toHaveProperty('disabled', true));
		// 分时不画缠论：切过去之后叠加层里不再有中枢矩形。
		await waitFor(() => expect(created()?.some((item) => item.name === 'easyStockRect')).toBe(false));
	});
});
