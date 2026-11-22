package httpapi

import (
	"context"
	"errors"
	"testing"
	"time"

	"easy-stock/backend/internal/foundation"
)

type stubLiveTailPrimary struct {
	bars []foundation.KLine
	err  error
}

func (s stubLiveTailPrimary) KLine(context.Context, string, string, int) ([]foundation.KLine, error) {
	return s.bars, s.err
}

type stubLiveTailRealtime struct {
	quotes []foundation.Quote
	err    error
	calls  int
}

func (s *stubLiveTailRealtime) Realtime(context.Context, []string) ([]foundation.Quote, error) {
	s.calls++
	return s.quotes, s.err
}

func liveTailFixtureBars() []foundation.KLine {
	// 最后一根日线停留在 2026-11-20（周五收盘）
	return []foundation.KLine{
		{Symbol: "600000.SH", Time: time.Date(2026, 11, 19, 15, 0, 0, 0, shanghaiLocation), Close: 10.70},
		{Symbol: "600000.SH", Time: time.Date(2026, 11, 20, 15, 0, 0, 0, shanghaiLocation), Close: 10.87},
	}
}

func liveTailQuote() foundation.Quote {
	return foundation.Quote{
		Symbol:        "600000.SH",
		Price:         11.05,
		Open:          10.90,
		PreviousClose: 10.87,
		High:          11.20,
		Low:           10.85,
		ChangePercent: 1.65,
		Volume:        1234567,
		Amount:        13638210,
		TradeTime:     time.Date(2026, 11, 23, 14, 55, 0, 0, shanghaiLocation),
	}
}

// wrapLiveTail 用 stub 构造 liveTailKLine：交易日判定、缺口天数均注入，不受真实日期影响。
func wrapLiveTail(t *testing.T, primary KLineProvider, realtime RealtimeProvider, tradingDay bool, missing int, stubErr error) liveTailKLine {
	t.Helper()
	return liveTailKLine{
		primary:  primary,
		realtime: realtime,
		tradingDates: func(ctx context.Context, date string) (bool, error) {
			return tradingDay, nil
		},
		missingTradingDays: func(ctx context.Context, afterDate, beforeDate string) (int, error) {
			return missing, stubErr
		},
		logger: nil,
	}
}

func TestLiveTailAppendsIntradayBarOnTradingDay(t *testing.T) {
	primary := stubLiveTailPrimary{bars: liveTailFixtureBars()}
	realtime := &stubLiveTailRealtime{quotes: []foundation.Quote{liveTailQuote()}}
	wrapper := wrapLiveTail(t, primary, realtime, true, 0, nil)

	lines, err := wrapper.KLine(context.Background(), "600000.SH", "day", 5)
	if err != nil {
		t.Fatalf("live tail kline failed: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("expected 2 stored bars + 1 live bar, got %d", len(lines))
	}
	last := lines[len(lines)-1]
	if last.Meta.Source != "realtime:live-tail" {
		t.Fatalf("live bar meta source = %q, want realtime:live-tail", last.Meta.Source)
	}
	if last.Close != 11.05 || last.Open != 10.90 || last.High != 11.20 || last.Low != 10.85 {
		t.Fatalf("live bar OHLC mismatch: %+v", last)
	}
	if last.PreviousClose != 10.87 || last.Volume != 1234567 || last.Amount != 13638210 {
		t.Fatalf("live bar volume fields mismatch: %+v", last)
	}
}

// 本地库落后不止一个交易日（同步中断）时必须整体降级：
// 实时行情只能补当根，补完会留下中间缺口。
func TestLiveTailFallsBackWhenMultipleTradingDaysMissing(t *testing.T) {
	realtime := &stubLiveTailRealtime{quotes: []foundation.Quote{liveTailQuote()}}
	wrapper := wrapLiveTail(t, stubLiveTailPrimary{bars: liveTailFixtureBars()}, realtime, true, 2, nil)

	lines, err := wrapper.KLine(context.Background(), "600000.SH", "day", 5)
	if err == nil {
		t.Fatalf("missing 2 trading days should fall back, got %d bars", len(lines))
	}
	if realtime.calls != 0 {
		t.Fatalf("stale primary should not fetch realtime: calls=%d", realtime.calls)
	}
}

// 缺口判定查询失败时不确定库是否完整，同样降级而不是赌数据没断档。
func TestLiveTailFallsBackWhenStaleCheckFails(t *testing.T) {
	realtime := &stubLiveTailRealtime{quotes: []foundation.Quote{liveTailQuote()}}
	wrapper := wrapLiveTail(t, stubLiveTailPrimary{bars: liveTailFixtureBars()}, realtime, true, 0, errors.New("calendar query failed"))

	if _, err := wrapper.KLine(context.Background(), "600000.SH", "day", 5); err == nil {
		t.Fatal("stale check failure should degrade to network sources")
	}
	if realtime.calls != 0 {
		t.Fatalf("stale check failure should not fetch realtime: calls=%d", realtime.calls)
	}
}

// 缺口检测对所有周期生效：周线库落后两天也要降级到东财拿完整周线。
func TestLiveTailFallsBackForStaleNonDayPeriod(t *testing.T) {
	realtime := &stubLiveTailRealtime{quotes: []foundation.Quote{liveTailQuote()}}
	wrapper := wrapLiveTail(t, stubLiveTailPrimary{bars: liveTailFixtureBars()}, realtime, true, 2, nil)

	for _, period := range []string{"week", "month", "5"} {
		if _, err := wrapper.KLine(context.Background(), "600000.SH", period, 5); err == nil {
			t.Fatalf("period %s with 2 missing trading days should fall back", period)
		}
	}
	if realtime.calls != 0 {
		t.Fatalf("stale primary should not fetch realtime: calls=%d", realtime.calls)
	}
}

func TestLiveTailSkipsNonTradingDay(t *testing.T) {
	realtime := &stubLiveTailRealtime{quotes: []foundation.Quote{liveTailQuote()}}
	wrapper := wrapLiveTail(t, stubLiveTailPrimary{bars: liveTailFixtureBars()}, realtime, false, 0, nil)

	lines, err := wrapper.KLine(context.Background(), "600000.SH", "day", 5)
	if err != nil {
		t.Fatalf("kline failed: %v", err)
	}
	if len(lines) != 2 || realtime.calls != 0 {
		t.Fatalf("non-trading day should not touch realtime: bars=%d calls=%d", len(lines), realtime.calls)
	}
}

func TestLiveTailKeepsBarsWhenRealtimeFails(t *testing.T) {
	realtime := &stubLiveTailRealtime{err: errors.New("realtime unavailable")}
	wrapper := wrapLiveTail(t, stubLiveTailPrimary{bars: liveTailFixtureBars()}, realtime, true, 0, nil)

	lines, err := wrapper.KLine(context.Background(), "600000.SH", "day", 5)
	if err != nil {
		t.Fatalf("kline should not fail when realtime is down: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("expected stored bars only, got %d", len(lines))
	}
}

func TestLiveTailIgnoresNonDayPeriod(t *testing.T) {
	realtime := &stubLiveTailRealtime{quotes: []foundation.Quote{liveTailQuote()}}
	wrapper := wrapLiveTail(t, stubLiveTailPrimary{bars: liveTailFixtureBars()}, realtime, true, 0, nil)

	for _, period := range []string{"week", "month", "5", "60"} {
		lines, err := wrapper.KLine(context.Background(), "600000.SH", period, 5)
		if err != nil {
			t.Fatalf("period %s kline failed: %v", period, err)
		}
		if len(lines) != 2 || realtime.calls != 0 {
			t.Fatalf("period %s should bypass live tail: bars=%d calls=%d", period, len(lines), realtime.calls)
		}
	}
}

func TestLiveTailSkipsWhenLastBarIsToday(t *testing.T) {
	// 库内最后一根已经是今天：不再补 bar，也不做缺口查询
	today := time.Now().In(shanghaiLocation)
	bars := []foundation.KLine{
		{Symbol: "600000.SH", Time: today.Add(-24 * time.Hour), Close: 10.70},
		{Symbol: "600000.SH", Time: today, Close: 10.87},
	}
	realtime := &stubLiveTailRealtime{quotes: []foundation.Quote{liveTailQuote()}}
	wrapper := wrapLiveTail(t, stubLiveTailPrimary{bars: bars}, realtime, true, 0, nil)

	lines, err := wrapper.KLine(context.Background(), "600000.SH", "day", 5)
	if err != nil {
		t.Fatalf("kline failed: %v", err)
	}
	if len(lines) != 2 || realtime.calls != 0 {
		t.Fatalf("today's bar already stored, should not fetch realtime: bars=%d calls=%d", len(lines), realtime.calls)
	}
}

func TestLiveTailPropagatesPrimaryError(t *testing.T) {
	primaryErr := errors.New("mysql down")
	realtime := &stubLiveTailRealtime{quotes: []foundation.Quote{liveTailQuote()}}
	wrapper := wrapLiveTail(t, stubLiveTailPrimary{err: primaryErr}, realtime, true, 0, nil)

	if _, err := wrapper.KLine(context.Background(), "600000.SH", "day", 5); !errors.Is(err, primaryErr) {
		t.Fatalf("expected primary error to propagate, got %v", err)
	}
}
