package httpapi

import (
	"context"
	"fmt"
	"log"
	"time"

	"easy-stock/backend/internal/foundation"
)

// liveTailKLine 在本地 MySQL 主源的日线尾部补上当根盘中 K 线，并在数据陈旧时主动降级。
//
// 本地库由外部链路收盘后更新，可能落后不止一个交易日（同步中断）。因此先查库内
// 交易日历统计最后一根与今天之间缺了几个整日：
//   - 缺口 > 0：报错让上层降级到网络源——实时行情只能组装当根 bar，回填不了历史缺口，
//     继续使用会留下断档；
//   - 缺口 == 0（只缺正在形成的当根）：交易日盘中用实时行情补 bar，补 bar 失败不影响库内数据。
type liveTailKLine struct {
	primary            KLineProvider
	realtime           RealtimeProvider
	tradingDates       func(ctx context.Context, date string) (bool, error)
	missingTradingDays func(ctx context.Context, afterDate, beforeDate string) (int, error)
	logger             *log.Logger
}

func (p liveTailKLine) KLine(ctx context.Context, symbol string, period string, limit int) ([]foundation.KLine, error) {
	lines, err := p.primary.KLine(ctx, symbol, period, limit)
	if err != nil || len(lines) == 0 {
		return lines, err
	}
	today := time.Now().In(shanghaiLocation).Format("2006-01-02")
	lastDate := lines[len(lines)-1].Time.In(shanghaiLocation).Format("2006-01-02")
	if lastDate >= today {
		return lines, nil
	}
	if p.missingTradingDays != nil {
		missing, err := p.missingTradingDays(ctx, lastDate, today)
		if err != nil {
			// 缺口判定不可用时不确定数据是否完整，降级到网络源而不是赌库没断档。
			p.logf("live tail: missing days check for %s..%s: %v", lastDate, today, err)
			return nil, fmt.Errorf("mysql kline stale check failed: %w", err)
		}
		if missing > 0 {
			return nil, fmt.Errorf("mysql kline source is missing %d trading days between %s and %s", missing, lastDate, today)
		}
	}
	if !isDayPeriod(period) {
		return lines, nil
	}
	return p.appendLiveBar(ctx, symbol, today, lines), nil
}

// appendLiveBar 今天是交易日时用实时行情补当根 bar。
func (p liveTailKLine) appendLiveBar(ctx context.Context, symbol, today string, lines []foundation.KLine) []foundation.KLine {
	if p.tradingDates != nil {
		trading, err := p.tradingDates(ctx, today)
		if err != nil {
			p.logf("live tail: trading date check for %s: %v", today, err)
			return lines
		}
		if !trading {
			return lines
		}
	}
	quotes, err := p.realtime.Realtime(ctx, []string{symbol})
	if err != nil {
		p.logf("live tail: realtime quote for %s: %v", symbol, err)
		return lines
	}
	normalized, normErr := foundation.NormalizeSymbol(symbol)
	if normErr != nil {
		return lines
	}
	var quote *foundation.Quote
	for i := range quotes {
		if quotes[i].Symbol == normalized.Canonical {
			quote = &quotes[i]
			break
		}
	}
	if quote == nil || quote.Open <= 0 || quote.Price <= 0 {
		return lines
	}
	tradeTime := quote.TradeTime
	if tradeTime.IsZero() {
		tradeTime = time.Now()
	}
	return append(lines, foundation.KLine{
		Symbol:        normalized.Canonical,
		Time:          tradeTime,
		Open:          quote.Open,
		High:          quote.High,
		Low:           quote.Low,
		Close:         quote.Price,
		PreviousClose: quote.PreviousClose,
		Volume:        quote.Volume,
		Amount:        quote.Amount,
		ChangePercent: quote.ChangePercent,
		Meta: foundation.SourceMeta{
			Source:    "realtime:live-tail",
			FetchedAt: time.Now(),
		},
	})
}

func (p liveTailKLine) logf(format string, args ...any) {
	if p.logger != nil {
		p.logger.Printf(format, args...)
	}
}

// isDayPeriod 判断是否日线周期（含东财 101 别名与空默认值）。
func isDayPeriod(period string) bool {
	switch period {
	case "", "day", "daily", "101":
		return true
	default:
		return false
	}
}
