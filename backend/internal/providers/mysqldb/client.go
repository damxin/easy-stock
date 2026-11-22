// Package mysqldb 读取本地 MySQL/MariaDB 行情库（缠论 pro 维护的 changlun 库）作为 K 线历史源。
// 数据口径为不复权（raw），Meta.Source 标注 "mysql:raw"。
package mysqldb

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"easy-stock/backend/internal/foundation"

	_ "github.com/go-sql-driver/mysql"
)

// dbbardata 的 K 线周期值
const (
	intervalDaily  = "d"
	interval5Min   = "5m"
	sourceMysqlRaw = "mysql:raw"
)

// Client 是本地 MySQL K 线源。库由外部同步链路（缠论 pro）在收盘后更新，
// 盘中当根日线由 httpapi 层的 liveTailKLine 包装补齐。
type Client struct {
	db     *sql.DB
	logger *log.Logger
}

// Option 定制 Client。
type Option func(*Client)

// WithDSN 设置 MySQL 连接串（如 changlun:pwd@tcp(127.0.0.1:13306)/changlun）。
func WithDSN(dsn string) Option {
	return func(c *Client) {
		if db, err := sql.Open("mysql", dsn); err == nil {
			c.db = db
		} else {
			c.logger.Printf("mysql kline source: invalid dsn: %v", err)
		}
	}
}

// WithLogger 注入日志器。
func WithLogger(logger *log.Logger) Option {
	return func(c *Client) { c.logger = logger }
}

// NewClient 构造 Client；调用方需随后 Ping 验证连接可用。
func NewClient(opts ...Option) *Client {
	c := &Client{logger: log.Default()}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Ping 验证数据库连接。失败时应放弃启用该源（装配处降级为东财主源）。
func (c *Client) Ping(ctx context.Context) error {
	if c.db == nil {
		return fmt.Errorf("mysql kline source: dsn not configured")
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return c.db.PingContext(pingCtx)
}

// Close 释放连接池。
func (c *Client) Close() error {
	if c.db == nil {
		return nil
	}
	return c.db.Close()
}

type barRow struct {
	Time          time.Time
	Open          float64
	High          float64
	Low           float64
	Close         float64
	Volume        float64
	Amount        float64
	ChangePercent float64
}

// KLine 返回不复权 K 线。period 词表与 eastMoneyPeriod 对齐：
// day/daily/101 → 日线；week/weekly/102、month/monthly/103 → 日线聚合；
// 5 → 5 分钟线；1/15/30/60/120 库中没有，返回 unsupported 触发上层降级。
func (c *Client) KLine(ctx context.Context, symbol string, period string, limit int) ([]foundation.KLine, error) {
	if c.db == nil {
		return nil, fmt.Errorf("mysql kline source: dsn not configured")
	}
	normalized, err := foundation.NormalizeSymbol(symbol)
	if err != nil {
		return nil, err
	}
	exchange, err := marketToExchange(normalized.Market)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 120
	}
	interval, aggregate, err := kLineInterval(period)
	if err != nil {
		return nil, err
	}

	queryLimit := limit
	switch aggregate {
	case "week":
		queryLimit = limit*5 + 10
	case "month":
		queryLimit = limit*31 + 10
	}

	start := time.Now()
	rows, err := c.db.QueryContext(ctx,
		"SELECT datetime, open_price, high_price, low_price, close_price, volume, turnover, perchange "+
			"FROM dbbardata WHERE symbol = ? AND exchange = ? AND `interval` = ? "+
			"ORDER BY datetime DESC LIMIT ?",
		normalized.RawCode, exchange, interval, queryLimit)
	if err != nil {
		return nil, fmt.Errorf("mysql kline query: %w", err)
	}
	defer rows.Close()

	bars := make([]barRow, 0, queryLimit)
	for rows.Next() {
		var row barRow
		var datetime string
		var perchange sql.NullFloat64
		// datetime 以字符串扫描后按上海时区解析：库内存的是北京时间的裸时刻，
		// 依赖 DSN parseTime 会引入 loc 参数的时区换算坑。
		if err := rows.Scan(&datetime, &row.Open, &row.High, &row.Low, &row.Close,
			&row.Volume, &row.Amount, &perchange); err != nil {
			return nil, fmt.Errorf("mysql kline scan: %w", err)
		}
		parsed, err := time.ParseInLocation("2006-01-02 15:04:05", datetime, foundation.AStockLocation)
		if err != nil {
			return nil, fmt.Errorf("mysql kline datetime %q: %w", datetime, err)
		}
		row.Time = parsed
		row.ChangePercent = perchange.Float64
		bars = append(bars, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("mysql kline rows: %w", err)
	}
	if len(bars) == 0 {
		return nil, fmt.Errorf("mysql kline: no bars for %s %s", normalized.RawCode, exchange)
	}
	// SQL 按 datetime DESC 取最近的 N 根，翻转为升序。
	for i, j := 0, len(bars)-1; i < j; i, j = i+1, j-1 {
		bars[i], bars[j] = bars[j], bars[i]
	}

	meta := foundation.SourceMeta{
		Source:    sourceMysqlRaw,
		FetchedAt: time.Now(),
		LatencyMS: time.Since(start).Milliseconds(),
	}
	switch aggregate {
	case "week":
		return toKLines(aggregateWeeks(bars, limit), normalized.Canonical, meta), nil
	case "month":
		return toKLines(aggregateMonths(bars, limit), normalized.Canonical, meta), nil
	default:
		return toKLines(bars, normalized.Canonical, meta), nil
	}
}

// TradingDate 判断 date（YYYY-MM-DD）是否为交易所交易日，供盘中补当根 K 线使用。
func (c *Client) TradingDate(ctx context.Context, date string) (bool, error) {
	if c.db == nil {
		return false, fmt.Errorf("mysql kline source: dsn not configured")
	}
	var count int
	err := c.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM ttradedate WHERE exchange = ? AND trade_date = ?",
		"SHSE", date).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("mysql trading date query: %w", err)
	}
	return count > 0, nil
}

// MissingTradingDays 统计 (afterDate, beforeDate) 开区间内（不含两端）的交易日数量，
// 用于检测本地库落后了几个整日：同步链路可能中断多天，不能默认只缺一天。
// trade_date 为 YYYY-MM-DD 字符串，字典序即日期序。
func (c *Client) MissingTradingDays(ctx context.Context, afterDate, beforeDate string) (int, error) {
	if c.db == nil {
		return 0, fmt.Errorf("mysql kline source: dsn not configured")
	}
	var count int
	err := c.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM ttradedate WHERE exchange = ? AND trade_date > ? AND trade_date < ?",
		"SHSE", afterDate, beforeDate).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("mysql missing trading days query: %w", err)
	}
	return count, nil
}

// marketToExchange 把 foundation.Market 映射到 dbbardata.exchange。
// 北交所在本地库无数据，返回错误让上层降级到网络源。
func marketToExchange(market string) (string, error) {
	switch market {
	case "SH":
		return "SHSE", nil
	case "SZ":
		return "SZSE", nil
	default:
		return "", fmt.Errorf("mysql kline: market %s not available locally", market)
	}
}

// kLineInterval 把对外周期词表映射为 dbbardata.interval 与聚合方式。
func kLineInterval(period string) (string, string, error) {
	switch strings.ToLower(strings.TrimSpace(period)) {
	case "", "day", "daily", "101":
		return intervalDaily, "", nil
	case "week", "weekly", "102":
		return intervalDaily, "week", nil
	case "month", "monthly", "103":
		return intervalDaily, "month", nil
	case "5", "5m":
		return interval5Min, "", nil
	default:
		return "", "", fmt.Errorf("mysql kline: unsupported period %q", period)
	}
}

// aggregateWeeks 把日线聚合为周 K，返回最后 limit 根。周起点为周一（ISO week）。
func aggregateWeeks(bars []barRow, limit int) []barRow {
	return aggregateBars(bars, limit, func(t time.Time) string {
		isoYear, isoWeek := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", isoYear, isoWeek)
	})
}

// aggregateMonths 把日线聚合为月 K，返回最后 limit 根。
func aggregateMonths(bars []barRow, limit int) []barRow {
	return aggregateBars(bars, limit, func(t time.Time) string {
		return fmt.Sprintf("%04d-M%02d", t.Year(), int(t.Month()))
	})
}

// aggregateBars 按 bucketKey 分组聚合日线：首开/最高/最低/末收，量额累加，涨跌幅取末根。
func aggregateBars(bars []barRow, limit int, bucketKey func(time.Time) string) []barRow {
	aggregated := make([]barRow, 0, limit)
	var current *barRow
	var currentKey string
	for _, bar := range bars {
		key := bucketKey(bar.Time)
		if current == nil || key != currentKey {
			if current != nil {
				aggregated = append(aggregated, *current)
			}
			row := bar
			current = &row
			currentKey = key
			continue
		}
		if bar.High > current.High {
			current.High = bar.High
		}
		if bar.Low < current.Low {
			current.Low = bar.Low
		}
		current.Close = bar.Close
		current.Volume += bar.Volume
		current.Amount += bar.Amount
		current.ChangePercent = bar.ChangePercent
		current.Time = bar.Time
	}
	if current != nil {
		aggregated = append(aggregated, *current)
	}
	if len(aggregated) > limit {
		aggregated = aggregated[len(aggregated)-limit:]
	}
	return aggregated
}

func toKLines(bars []barRow, canonical string, meta foundation.SourceMeta) []foundation.KLine {
	lines := make([]foundation.KLine, 0, len(bars))
	for _, bar := range bars {
		metaCopy := meta
		lines = append(lines, foundation.KLine{
			Symbol:        canonical,
			Time:          bar.Time,
			Open:          bar.Open,
			High:          bar.High,
			Low:           bar.Low,
			Close:         bar.Close,
			Volume:        bar.Volume,
			Amount:        bar.Amount,
			ChangePercent: bar.ChangePercent,
			Meta:          metaCopy,
		})
	}
	return lines
}
