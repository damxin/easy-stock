import { useEffect, useState } from 'react';
import { BackendConfig, requestJSON, StockDirectoryData, StockDirectoryEntry } from './backend';

const directoryStorageKey = 'easy-stock.instrument-directory.v1';
const directoryStorageTTL = 24 * 60 * 60 * 1000;

export function loadCachedStockDirectory(): StockDirectoryEntry[] {
	try {
		const raw = window.localStorage.getItem(directoryStorageKey);
		if (!raw) return [];
		const cached = JSON.parse(raw) as { cachedAt?: number; stocks?: StockDirectoryEntry[] };
		if (!cached.cachedAt || Date.now() - cached.cachedAt > directoryStorageTTL || !Array.isArray(cached.stocks)) return [];
		return cached.stocks.filter((stock) => stock && typeof stock.symbol === 'string' && typeof stock.code === 'string' && typeof stock.name === 'string');
	} catch {
		return [];
	}
}

export function saveCachedStockDirectory(stocks: StockDirectoryEntry[]) {
	try {
		window.localStorage.setItem(directoryStorageKey, JSON.stringify({ cachedAt: Date.now(), stocks }));
	} catch {
		// Search remains available from the in-memory directory when storage quota is unavailable.
	}
}

// useStockDirectory 提供股票 / ETF 目录给搜索框：先返回本地缓存，再向后端刷新。
export function useStockDirectory(config: BackendConfig | null) {
	const [stocks, setStocks] = useState(loadCachedStockDirectory);
	useEffect(() => {
		if (!config) return;
		let cancelled = false;
		void requestJSON<{ data: StockDirectoryData }>(config, '/api/v1/instruments')
			.then(({ data }) => {
				if (cancelled) return;
				const next = data.stocks || [];
				if (!data.stale) saveCachedStockDirectory(next);
				if (next.length) setStocks(next);
			})
			.catch(() => {
				// 目录刷新失败时继续用本地缓存；缓存也没有时仍可直接输入代码。
			});
		return () => { cancelled = true; };
	}, [config]);
	return stocks;
}
