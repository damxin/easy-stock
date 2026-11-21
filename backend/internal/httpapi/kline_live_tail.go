package httpapi

import (
	"context"
	"log"
	"time"

	"easy-stock/backend/internal/foundation"
)

// liveTailKLine 在本地 MySQL 主源返回的日线尾部补上当根盘中 K 线。
// 本地库由外部链路收盘后更新，盘中最后一根日线停留在上一交易日；
// 今天是交易日时用实时行情组装当根 bar 追加。补 bar 失败不影响返回库内数据。
type liveTailKLine struct {
	primary      KLineProvider
	realtime     RealtimeProvider
	tradingDates func(ctx context.Context, date string) (bool, error)
	logger       *log.Logger
}

func (p liveTailKLine) KLine(ctx context.Context, symbol string, period string, limit int) ([]foundation.KLine, error) {
	lines, err := p.primary.KLine(ctx, symbol, period, limit)
	if err != nil || !isDayPeriod(period) || len(lines) == 0 {
		return lines, err
	}
	return p.appendLiveBar(ctx, symbol, lines), nil
}

// appendLiveBar 当最后一根日线早于今天且今天为交易日时，用实时行情补当根 bar。
func (p liveTailKLine) appendLiveBar(ctx context.Context, symbol string, lines []foundation.KLine) []foundation.KLine {
	today := time.Now().In(shanghaiLocation).Format("2006-01-02")
	lastDate := lines[len(lines)-1].Time.In(shanghaiLocation).Format("2006-01-02")
	if lastDate >= today {
		return lines
	}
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
