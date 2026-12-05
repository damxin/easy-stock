import { LoaderCircle, Search, ShieldAlert } from 'lucide-react';
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { type BackendConfig, type KLine, requestJSON, type StockDirectoryEntry } from '../../lib/backend';
import { barChangePercent, extremePointOverlays, findChartPeriod, klineRequestKey, klineSourceLabel, prepareChartLines, pricePrecisionOf, toChartBars, CHART_PERIODS, type ChartBar, type ChartPeriod, type ChartPeriodKey } from '../../lib/kline-workspace';
import { resolveStockDirectorySymbol, searchStockDirectory } from '../../lib/stock-analysis';
import { useStockDirectory } from '../../lib/stock-directory';
import { KLineCanvas } from './KLineCanvas';
import { useKLinePalette } from './chart-styles';
import './kline-workspace.css';

type LoadState = 'idle' | 'loading' | 'ready' | 'error';
type Target = { symbol: string; name: string };
type CacheEntry = { lines: KLine[]; expires: number };

const targetStorageKey = 'easy-stock.kline-symbol.v1';
const cacheTTL = 60_000;
const limitScales = [1, 2, 3];
// 行情缓存放在模块级：切到别的工作区再回来不必重新请求。
const klineCache = new Map<string, CacheEntry>();

function readStoredTarget(): Target {
	try {
		const parsed = JSON.parse(window.localStorage.getItem(targetStorageKey) || 'null') as Partial<Target> | null;
		if (parsed && typeof parsed.symbol === 'string' && parsed.symbol) return { symbol: parsed.symbol, name: typeof parsed.name === 'string' ? parsed.name : '' };
	} catch {
		// 存储不可用时回到默认标的。
	}
	return { symbol: '600519.SH', name: '' };
}

function writeStoredTarget(target: Target) {
	try {
		window.localStorage.setItem(targetStorageKey, JSON.stringify(target));
	} catch {
		// 未能持久化时只在本次会话内记住。
	}
}

function formatPrice(value?: number, precision = 2) {
	return value != null && Number.isFinite(value) ? value.toFixed(precision) : '--';
}

function formatSignedPercent(value: number) {
	return Number.isFinite(value) ? `${value > 0 ? '+' : ''}${value.toFixed(2)}%` : '--';
}

function formatAmount(value?: number) {
	if (value == null || !Number.isFinite(value) || value <= 0) return '--';
	if (value >= 100_000_000) return `${(value / 100_000_000).toFixed(2)}亿`;
	if (value >= 10_000) return `${(value / 10_000).toFixed(2)}万`;
	return value.toFixed(0);
}

function formatDateTime(value: string, mode: ChartPeriod['mode']) {
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return value.slice(0, 16);
	if (mode !== 'intraday') return date.toLocaleDateString('zh-CN', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit' });
	return date.toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false });
}

function toneOf(value: number) {
	return Number.isFinite(value) ? value > 0 ? 'up' : value < 0 ? 'down' : '' : '';
}

// KLineWorkspace 是独立的 K 线工作台：搜索任意股票或 ETF，切换周期，缩放平移查看行情。
export function KLineWorkspace({ config, refreshKey }: { config: BackendConfig | null; refreshKey: number }) {
	const directory = useStockDirectory(config);
	const palette = useKLinePalette();
	const [target, setTarget] = useState<Target>(readStoredTarget);
	const [periodKey, setPeriodKey] = useState<ChartPeriodKey>('day');
	const [scale, setScale] = useState(1);
	const [retry, setRetry] = useState(0);
	const [state, setState] = useState<LoadState>('idle');
	const [error, setError] = useState('');
	// 已加载的行情连同它对应的请求键一起保存：换了标的或周期，旧数据立刻对不上号，不会被当成新周期的数据画出来。
	const [loaded, setLoaded] = useState<{ key: string; lines: KLine[] } | null>(null);
	const [hovered, setHovered] = useState<{ bar: ChartBar; index: number } | null>(null);
	const seenRefreshKey = useRef(refreshKey);
	const period = findChartPeriod(periodKey);
	const limit = period.baseLimit * scale;
	const requestKey = klineRequestKey(config?.backendUrl || '', target.symbol, period, limit);
	const lines = loaded?.key === requestKey ? loaded.lines : [];

	useEffect(() => { writeStoredTarget(target); }, [target]);

	useEffect(() => {
		if (!config) { setState('idle'); return; }
		// 顶部栏的刷新只对本次生效：跳过缓存重新请求。
		const force = seenRefreshKey.current !== refreshKey;
		seenRefreshKey.current = refreshKey;
		const key = requestKey;
		const cached = force ? undefined : klineCache.get(key);
		if (cached && cached.expires > Date.now()) {
			setLoaded({ key, lines: cached.lines });
			setState('ready');
			setError('');
			return;
		}
		// 缓存已过期时先显示旧数据，同时后台刷新。
		if (cached) {
			setLoaded({ key, lines: cached.lines });
			setState('ready');
		} else {
			setState('loading');
		}
		setError('');
		const controller = new AbortController();
		const timeout = window.setTimeout(() => controller.abort('timeout'), 25_000);
		const params = new URLSearchParams({ symbol: target.symbol, period: period.apiPeriod, limit: String(limit) });
		void requestJSON<{ data: KLine[] }>(config, `/api/v1/quotes/kline?${params}`, { signal: controller.signal })
			.then(({ data }) => {
				// 切换标的或周期后，被取代的请求即使返回也不能盖到新周期上。
				if (controller.signal.aborted) return;
				const next = prepareChartLines(data || [], period);
				if (!next.length) throw new Error(`${period.label}数据暂不可用`);
				if (klineCache.size >= 64) klineCache.delete(klineCache.keys().next().value!);
				klineCache.set(key, { lines: next, expires: Date.now() + cacheTTL });
				setLoaded({ key, lines: next });
				setState('ready');
			})
			.catch((cause: unknown) => {
				if (controller.signal.aborted && controller.signal.reason !== 'timeout') return;
				// 刷新失败但手上有旧数据时继续显示旧数据。
				if (cached) { setState('ready'); return; }
				setState('error');
				setError(cause instanceof Error ? cause.message : `${period.label}数据加载失败`);
			})
			.finally(() => window.clearTimeout(timeout));
		return () => {
			window.clearTimeout(timeout);
			controller.abort();
		};
	}, [config, requestKey, period, refreshKey, retry]);

	const bars = useMemo(() => toChartBars(lines), [lines]);
	const pricePrecision = useMemo(() => pricePrecisionOf(bars), [bars]);
	const overlays = useMemo(() => extremePointOverlays(bars, { high: palette.up, low: palette.down }, period.mode === 'intraday' ? 'close' : 'high'), [bars, palette.up, palette.down, period.mode]);
	const name = target.name || directory.find((stock) => stock.symbol === target.symbol)?.name || '';
	const source = useMemo(() => klineSourceLabel(lines), [lines]);
	const latestChange = barChangePercent(bars, bars.length - 1);
	const focus = hovered?.bar || bars.at(-1) || null;
	const change = hovered ? barChangePercent(bars, hovered.index) : latestChange;

	const selectTarget = (symbol: string, symbolName = '') => {
		setHovered(null);
		setTarget({ symbol, name: symbolName });
	};

	const handleCrosshair = (bar: ChartBar | null, index: number) => {
		setHovered((current) => {
			if (current?.index === index) return current;
			return bar ? { bar, index } : null;
		});
	};

	const cell = (label: string, value: string, tone = '') => <div><span>{label}</span><strong className={tone}>{value}</strong></div>;

	return (
		<section className="kline-workspace" aria-label="K线">
			<header className="kline-toolbar">
				<KLineSymbolSearch directory={directory} disabled={!config} onSelect={selectTarget} />
				<div className="kline-identity">
					<h2>{name || target.symbol}</h2>
					{name ? <small>{target.symbol}</small> : null}
					<strong>{formatPrice(bars.at(-1)?.close, pricePrecision)}</strong>
					<em className={toneOf(latestChange)}>{formatSignedPercent(latestChange)}</em>
				</div>
				<nav className="kline-periods" role="tablist" aria-label="K线周期">
					{CHART_PERIODS.map((item) => <button key={item.key} type="button" role="tab" aria-selected={item.key === periodKey} className={item.key === periodKey ? 'active' : ''} onClick={() => setPeriodKey(item.key)}>{item.label}</button>)}
				</nav>
				<label className="kline-limit">加载根数
					<select value={scale} disabled={period.mode === 'intraday'} onChange={(event) => setScale(Number(event.target.value))}>
						{limitScales.map((value) => <option key={value} value={value}>{period.baseLimit * value} 根</option>)}
					</select>
				</label>
			</header>
			<div className="kline-quote">
				{cell('时间', focus ? formatDateTime(focus.time, period.mode) : '--')}
				{cell('开盘', formatPrice(focus?.open, pricePrecision))}
				{cell('最高', formatPrice(focus?.high, pricePrecision), 'up')}
				{cell('最低', formatPrice(focus?.low, pricePrecision), 'down')}
				{cell('收盘', formatPrice(focus?.close, pricePrecision), toneOf(change))}
				{cell('涨跌幅', formatSignedPercent(change), toneOf(change))}
				{cell('成交量', formatAmount(focus?.volume))}
				{cell('成交额', formatAmount(focus?.amount))}
				{cell('换手率', focus?.turnover_rate != null && Number.isFinite(focus.turnover_rate) ? `${focus.turnover_rate.toFixed(2)}%` : '--')}
			</div>
			<div className="kline-chart-shell">
				{bars.length > 0 && <KLineCanvas bars={bars} period={period} overlays={overlays} palette={palette} pricePrecision={pricePrecision} onCrosshair={handleCrosshair} />}
				{bars.length === 0 && state !== 'idle' && state !== 'error' && <div className="kline-chart-state" role="status"><LoaderCircle className="spin" size={24} />正在加载{period.label}数据…</div>}
				{state === 'idle' && <div className="kline-chart-state" role="status">等待连接本地数据服务</div>}
				{state === 'error' && <div className="kline-chart-state error" role="alert"><ShieldAlert size={24} /><strong>{period.label}数据加载失败</strong><span>{error}</span><button type="button" onClick={() => setRetry((value) => value + 1)}>重试</button></div>}
			</div>
			<footer className="kline-foot">
				<span>数据来源：{source || '等待行情返回'} · 共 {bars.length} 根{period.label}</span>
				<span>滚轮缩放 · 按住拖动平移 · 悬停查看明细</span>
			</footer>
		</section>
	);
}

// KLineSymbolSearch 用本地目录搜索股票 / ETF：支持代码、名称，回车或点选后切换标的。
function KLineSymbolSearch({ directory, disabled, onSelect }: { directory: StockDirectoryEntry[]; disabled: boolean; onSelect: (symbol: string, name: string) => void }) {
	const [query, setQuery] = useState('');
	const [expanded, setExpanded] = useState(false);
	const [activeIndex, setActiveIndex] = useState(0);
	const suggestions = useMemo(() => searchStockDirectory(directory, query), [directory, query]);
	const choose = (value: string) => {
		const resolved = resolveStockDirectorySymbol(value, directory);
		if (!resolved) return;
		const code = resolved.split('.')[0];
		const entry = directory.find((stock) => stock.symbol === resolved) || directory.find((stock) => stock.code === code);
		onSelect(entry ? entry.symbol : resolved, entry?.name || '');
		setQuery('');
		setExpanded(false);
		setActiveIndex(0);
	};
	const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
		if (event.key === 'Escape') {
			setExpanded(false);
		} else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
			event.preventDefault();
			if (suggestions.length) setActiveIndex((current) => event.key === 'ArrowDown' ? (current + 1) % suggestions.length : (current - 1 + suggestions.length) % suggestions.length);
		} else if (event.key === 'Enter') {
			event.preventDefault();
			if (expanded && suggestions[activeIndex]) choose(suggestions[activeIndex].symbol);
			else choose(query);
		}
	};
	return (
		<div className="kline-search" onBlur={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setExpanded(false); }}>
			<label>
				<Search size={16} aria-hidden="true" />
				<input value={query} disabled={disabled} onChange={(event) => { setQuery(event.target.value); setExpanded(true); setActiveIndex(0); }} onFocus={() => setExpanded(true)} onKeyDown={handleKeyDown} placeholder="股票 / ETF 代码或名称" aria-label="搜索股票或 ETF" aria-autocomplete="list" aria-expanded={expanded && suggestions.length > 0} aria-controls="kline-search-suggestions" />
			</label>
			{expanded && suggestions.length > 0 && (
				<ul id="kline-search-suggestions" className="kline-search-suggestions" role="listbox">
					{suggestions.map((stock, index) => (
						<li key={stock.symbol} role="option" aria-selected={index === activeIndex}>
							<button type="button" className={index === activeIndex ? 'active' : ''} onMouseDown={(event) => event.preventDefault()} onClick={() => choose(stock.symbol)} onMouseEnter={() => setActiveIndex(index)}>
								<span><strong>{stock.name}</strong><small>{stock.code} · {stock.instrument_type === 'etf' ? 'ETF' : '股票'}</small></span>
							</button>
						</li>
					))}
				</ul>
			)}
		</div>
	);
}
