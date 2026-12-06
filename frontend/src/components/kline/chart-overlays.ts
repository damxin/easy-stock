import { registerOverlay, type Coordinate, type OverlayCreate, type OverlayFigure } from 'klinecharts';
import type { ChartBar, ChartOverlay } from '../../lib/kline-workspace';
import { onColor, withAlpha } from './chart-styles';

// 同一组的叠加层整体替换：数据或分析结果变化时先按 groupId 清掉，再整批重建。
export const KLINE_OVERLAY_GROUP = 'kline-analysis';

export const OVERLAY_NAMES = { polyline: 'easyStockPolyline', rect: 'easyStockRect', marker: 'easyStockMarker' } as const;

type PolylineExtend = { color: string; dashed?: boolean };
type RectExtend = { color: string };
type MarkerExtend = { color: string; label: string; side: 'above' | 'below' };

const labelFont = '"Inter", "PingFang SC", "Microsoft YaHei", sans-serif';

// 折线默认实线；dashed 为 true 时画粗虚线，用来把退到背景里的底稿（比如段中枢级别下的笔）
// 画成一条醒目的辅助线：比主线段更粗，靠虚线和颜色与主走势区分。
export function polylineFigure(coordinates: Coordinate[], extend: PolylineExtend): OverlayFigure {
	return { type: 'line', attrs: { coordinates }, styles: { style: extend.dashed ? 'dashed' : 'solid', color: extend.color, size: extend.dashed ? 2.5 : 1.5, dashedValue: [6, 4] }, ignoreEvent: true };
}

export function rectFigures(start: Coordinate, end: Coordinate, extend: RectExtend): OverlayFigure[] {
	return [{ type: 'rect', attrs: { x: start.x, y: start.y, width: end.x - start.x, height: end.y - start.y }, styles: { style: 'stroke_fill', color: withAlpha(extend.color, 0.12), borderColor: extend.color, borderSize: 1, borderStyle: 'dashed', borderDashedValue: [4, 4], borderRadius: 0 }, ignoreEvent: true }];
}

// marker 在 K 线上画一个圆点加一个标签；side 决定标签放在点的上方还是下方，避开蜡烛。
export function markerFigures(x: number, y: number, extend: MarkerExtend): OverlayFigure[] {
	const above = extend.side === 'above';
	return [
		{ type: 'circle', attrs: { x, y, r: 3.5 }, styles: { style: 'fill', color: extend.color, borderColor: extend.color, borderSize: 1 }, ignoreEvent: true },
		{ type: 'text', attrs: { x, y: above ? y - 9 : y + 9, text: extend.label, align: 'center', baseline: above ? 'bottom' : 'top' }, styles: { style: 'fill', color: onColor(extend.color), size: 11, family: labelFont, weight: 600, borderSize: 0, borderColor: 'transparent', borderRadius: 3, backgroundColor: extend.color, paddingLeft: 4, paddingRight: 4, paddingTop: 1, paddingBottom: 1 }, ignoreEvent: true },
	];
}

let registered = false;

// registerKLineOverlays 注册三种叠加层模板，幂等；lock 加 ignoreEvent 让它们只读，右键也不会被删掉。
export function registerKLineOverlays() {
	if (registered) return;
	const keepReadOnly = { needDefaultPointFigure: false, needDefaultXAxisFigure: false, needDefaultYAxisFigure: false, onRightClick: (event: { preventDefault?: () => void }) => event.preventDefault?.() };
	registerOverlay<PolylineExtend>({ ...keepReadOnly, name: OVERLAY_NAMES.polyline, totalStep: 3, createPointFigures: ({ coordinates, overlay }) => coordinates.length < 2 ? [] : polylineFigure(coordinates, overlay.extendData) });
	registerOverlay<RectExtend>({ ...keepReadOnly, name: OVERLAY_NAMES.rect, totalStep: 3, createPointFigures: ({ coordinates, overlay }) => coordinates.length < 2 ? [] : rectFigures(coordinates[0], coordinates[1], overlay.extendData) });
	registerOverlay<MarkerExtend>({ ...keepReadOnly, name: OVERLAY_NAMES.marker, totalStep: 2, createPointFigures: ({ coordinates, overlay }) => coordinates.length < 1 ? [] : markerFigures(coordinates[0].x, coordinates[0].y, overlay.extendData) });
	registered = true;
}

type OverlayCreateRequest = OverlayCreate<PolylineExtend> | OverlayCreate<RectExtend> | OverlayCreate<MarkerExtend>;

// toOverlayCreates 把按时间锚定的叠加层换成 klinecharts 的实例；锚点不在当前 K 线里的叠加层直接跳过。
export function toOverlayCreates(overlays: ChartOverlay[], bars: ChartBar[]): OverlayCreateRequest[] {
	const indexByTime = new Map(bars.map((bar, index) => [bar.timestamp, index]));
	const point = (time: number, value: number) => {
		const dataIndex = indexByTime.get(time);
		return dataIndex == null ? null : { dataIndex, timestamp: time, value };
	};
	const creates: OverlayCreateRequest[] = [];
	for (const overlay of overlays) {
		if (overlay.kind === 'polyline') {
			const anchors = overlay.points.map((item) => point(item.time, item.value));
			const points = anchors.filter((item): item is NonNullable<typeof item> => item != null);
			if (points.length !== anchors.length || points.length < 2) continue;
			creates.push({ name: OVERLAY_NAMES.polyline, groupId: KLINE_OVERLAY_GROUP, lock: true, points, extendData: { color: overlay.color, dashed: overlay.dashed === true } });
		} else if (overlay.kind === 'rect') {
			const from = point(overlay.from, overlay.top);
			const to = point(overlay.to, overlay.bottom);
			if (!from || !to) continue;
			creates.push({ name: OVERLAY_NAMES.rect, groupId: KLINE_OVERLAY_GROUP, lock: true, points: [from, to], extendData: { color: overlay.color } });
		} else {
			const target = point(overlay.time, overlay.value);
			if (!target) continue;
			creates.push({ name: OVERLAY_NAMES.marker, groupId: KLINE_OVERLAY_GROUP, lock: true, points: [target], extendData: { color: overlay.color, label: overlay.label, side: overlay.side } });
		}
	}
	return creates;
}
