package mysqldb

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestKLineIntervalMapsPeriods(t *testing.T) {
	cases := []struct {
		period    string
		interval  string
		aggregate string
		wantErr   bool
	}{
		{period: "", interval: "d", aggregate: ""},
		{period: "day", interval: "d", aggregate: ""},
		{period: "daily", interval: "d", aggregate: ""},
		{period: "101", interval: "d", aggregate: ""},
		{period: "week", interval: "d", aggregate: "week"},
		{period: "weekly", interval: "d", aggregate: "week"},
		{period: "102", interval: "d", aggregate: "week"},
		{period: "month", interval: "d", aggregate: "month"},
		{period: "monthly", interval: "d", aggregate: "month"},
		{period: "103", interval: "d", aggregate: "month"},
		{period: "5", interval: "5m", aggregate: ""},
		{period: "5m", interval: "5m", aggregate: ""},
		{period: "1", wantErr: true},
		{period: "15", wantErr: true},
		{period: "30", wantErr: true},
		{period: "60", wantErr: true},
		{period: "120", wantErr: true},
		{period: "year", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.period, func(t *testing.T) {
			interval, aggregate, err := kLineInterval(tc.period)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("period %q: expected error, got interval=%q", tc.period, interval)
				}
				return
			}
			if err != nil {
				t.Fatalf("period %q: unexpected error %v", tc.period, err)
			}
			if interval != tc.interval || aggregate != tc.aggregate {
				t.Fatalf("period %q: got (%q, %q), want (%q, %q)", tc.period, interval, aggregate, tc.interval, tc.aggregate)
			}
		})
	}
}

func TestMarketToExchangeMapsShanghaiAndShenzhen(t *testing.T) {
	cases := []struct {
		market  string
		want    string
		wantErr bool
	}{
		{market: "SH", want: "SHSE"},
		{market: "SZ", want: "SZSE"},
		{market: "BJ", wantErr: true},
		{market: "", wantErr: true},
	}
	for _, tc := range cases {
		got, err := marketToExchange(tc.market)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("market %q: expected error, got %q", tc.market, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("market %q: got (%q, %v), want %q", tc.market, got, err, tc.want)
		}
	}
}

func dailyBar(year, month, day int, close float64) barRow {
	return barRow{
		Time:   time.Date(year, time.Month(month), day, 15, 0, 0, 0, shanghaiTestLocation),
		Open:   close - 1,
		High:   close + 1,
		Low:    close - 2,
		Close:  close,
		Volume: 100,
		Amount: 1000,
	}
}

var shanghaiTestLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func TestAggregateWeeksGroupsByIsoWeek(t *testing.T) {
	// 2026-01-05 周一 ~ 2026-01-09 周五：一个 ISO 周
	bars := []barRow{
		dailyBar(2026, 1, 5, 10),
		dailyBar(2026, 1, 6, 11),
		dailyBar(2026, 1, 7, 9),
		dailyBar(2026, 1, 8, 12),
		dailyBar(2026, 1, 9, 11.5),
		// 下一周
		dailyBar(2026, 1, 12, 13),
	}
	weeks := aggregateWeeks(bars, 10)
	if len(weeks) != 2 {
		t.Fatalf("expected 2 weekly buckets, got %d", len(weeks))
	}
	first := weeks[0]
	if first.Open != 9 || first.Close != 11.5 || first.High != 13 || first.Low != 7 {
		t.Fatalf("unexpected first weekly bar OHLC: %+v", first)
	}
	if first.Volume != 500 || first.Amount != 5000 {
		t.Fatalf("weekly volume/amount not accumulated: %+v", first)
	}
	if first.Time.Format("2006-01-02") != "2026-01-09" {
		t.Fatalf("weekly bucket should end at last daily bar, got %s", first.Time)
	}
	second := weeks[1]
	if second.Close != 13 || second.Volume != 100 {
		t.Fatalf("unexpected second weekly bar: %+v", second)
	}
}

func TestAggregateMonthsGroupsByCalendarMonth(t *testing.T) {
	bars := []barRow{
		dailyBar(2026, 3, 2, 10),
		dailyBar(2026, 3, 31, 12),
		dailyBar(2026, 4, 1, 11),
	}
	months := aggregateMonths(bars, 10)
	if len(months) != 2 {
		t.Fatalf("expected 2 monthly buckets, got %d", len(months))
	}
	if months[0].Open != 9 || months[0].Close != 12 || months[0].Time.Format("2006-01") != "2026-03" {
		t.Fatalf("unexpected March bar: %+v", months[0])
	}
	if months[1].Open != 10 || months[1].Close != 11 {
		t.Fatalf("unexpected April bar: %+v", months[1])
	}
}

func TestAggregateWeeksTruncatesToLimit(t *testing.T) {
	bars := make([]barRow, 0, 30)
	// 2026-02-02 是周一；铺 3 个整周
	for day := 2; day <= 20; day++ {
		bars = append(bars, dailyBar(2026, 2, day, float64(day)))
	}
	weeks := aggregateWeeks(bars, 2)
	if len(weeks) != 2 {
		t.Fatalf("expected last 2 weekly buckets, got %d", len(weeks))
	}
	if weeks[0].Time.Format("2006-01-02") != "2026-02-15" {
		t.Fatalf("expected first kept week to end 2026-02-15, got %s", weeks[0].Time)
	}
	if weeks[1].Time.Format("2006-01-02") != "2026-02-20" {
		t.Fatalf("expected last week to end 2026-02-20, got %s", weeks[1].Time)
	}
}

func TestClientRequiresDSN(t *testing.T) {
	client := NewClient()
	defer client.Close()
	if err := client.Ping(context.Background()); err == nil {
		t.Fatal("expected Ping to fail without DSN")
	}
	if _, err := client.KLine(context.Background(), "600000.SH", "day", 5); err == nil {
		t.Fatal("expected KLine to fail without DSN")
	}
	if _, err := client.TradingDate(context.Background(), "2026-11-20"); err == nil {
		t.Fatal("expected TradingDate to fail without DSN")
	}
}

// requireLiveDB 真连本地库：A_STOCK_LIVE_TEST=1 且 A_STOCK_KLINE_MYSQL_DSN 已配置时运行。
func requireLiveDB(t *testing.T) *Client {
	t.Helper()
	if os.Getenv("A_STOCK_LIVE_TEST") != "1" {
		t.Skip("set A_STOCK_LIVE_TEST=1 to run live data-source tests")
	}
	dsn := os.Getenv("A_STOCK_KLINE_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set A_STOCK_KLINE_MYSQL_DSN to run live MySQL tests")
	}
	client := NewClient(WithDSN(dsn))
	t.Cleanup(func() { _ = client.Close() })
	if err := client.Ping(context.Background()); err != nil {
		t.Fatalf("mysql ping failed: %v", err)
	}
	return client
}

func TestLiveMySQLKLineReturnsKnownBars(t *testing.T) {
	client := requireLiveDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	lines, err := client.KLine(ctx, "600000.SH", "day", 5)
	if err != nil {
		t.Fatalf("mysql kline failed: %v", err)
	}
	if len(lines) != 5 {
		t.Fatalf("expected 5 daily bars, got %d", len(lines))
	}
	last := lines[len(lines)-1]
	if last.Symbol != "600000.SH" || last.Close <= 0 {
		t.Fatalf("unexpected last bar: %+v", last)
	}
	if last.Meta.Source != "mysql:raw" {
		t.Fatalf("unexpected meta source: %q", last.Meta.Source)
	}
	// 不复权口径：600000 在 2026-11-20 收盘应为 10.87（与腾讯 bfq 一致）
	if last.Time.Format("2006-01-02") == "2026-11-20" && last.Close != 10.87 {
		t.Fatalf("raw close on 2026-11-20 should be 10.87, got %.2f", last.Close)
	}
}

func TestLiveMySQLTradingDate(t *testing.T) {
	client := requireLiveDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 2026-11-20 是周五交易日；2026-11-21 是周六
	trading, err := client.TradingDate(ctx, "2026-11-20")
	if err != nil || !trading {
		t.Fatalf("2026-11-20 should be a trading day: trading=%v err=%v", trading, err)
	}
	trading, err = client.TradingDate(ctx, "2026-11-21")
	if err != nil || trading {
		t.Fatalf("2026-11-21 should not be a trading day: trading=%v err=%v", trading, err)
	}
}

func TestLiveMySQLMissingTradingDays(t *testing.T) {
	client := requireLiveDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// (周五, 周六) 开区间为空：只缺当根，可补实时 bar
	missing, err := client.MissingTradingDays(ctx, "2026-11-20", "2026-11-21")
	if err != nil || missing != 0 {
		t.Fatalf("between Fri and Sat there should be 0 missing trading days: missing=%d err=%v", missing, err)
	}
	// (周二, 下周一) 开区间含周三、周四、周五三个整日：同步中断三天，需整体降级
	missing, err = client.MissingTradingDays(ctx, "2026-11-17", "2026-11-23")
	if err != nil || missing != 3 {
		t.Fatalf("between Tue and next Mon there should be 3 missing trading days: missing=%d err=%v", missing, err)
	}
}
