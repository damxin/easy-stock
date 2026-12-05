package httpapi

import (
	"context"
	"errors"
	"testing"
	"time"

	"easy-stock/backend/internal/foundation"
)

func datedBars(source string, day string) []foundation.KLine {
	parsed, err := time.ParseInLocation("2006-01-02", day, shanghaiLocation)
	if err != nil {
		panic(err)
	}
	return []foundation.KLine{{Time: parsed, Close: 10, Meta: foundation.SourceMeta{Source: source}}}
}

// 本地库尾部缺整天时，liveTailKLine 会报错降级；紧跟其后的必须是通达信，
// 而不是直接掉到东财/新浪——否则库少一天就把 K 线换成了更差的公网源。
func TestMySQLKLineFallbackPrefersTDXWhenStale(t *testing.T) {
	stale := liveTailKLine{
		primary:            &stubKLine{bars: datedBars("mysql:raw", "2026-12-03")},
		missingTradingDays: func(context.Context, string, string) (int, error) { return 1, nil },
	}
	tdx := &stubKLine{bars: datedBars("tdx:kline", "2026-12-04")}
	eastmoney := &stubKLine{bars: datedBars("eastmoney", "2026-12-04")}
	sina := &stubKLine{bars: datedBars("sina", "2026-12-04")}

	bars, err := newKLineChain(stale, mysqlKLineFallback(tdx, eastmoney, sina)).
		KLine(context.Background(), "600519", "day", 60)
	if err != nil {
		t.Fatalf("期望落到通达信，得到错误：%v", err)
	}
	if len(bars) != 1 || bars[0].Meta.Source != "tdx:kline" {
		t.Fatalf("应取通达信结果，实际 %+v", bars)
	}
	if eastmoney.hits != 0 || sina.hits != 0 {
		t.Errorf("通达信已成功时不应再打东财/新浪：eastmoney=%d sina=%d", eastmoney.hits, sina.hits)
	}
}

// 本地库没有的标的（北交所、缺票）同样先落通达信。
func TestMySQLKLineFallbackPrefersTDXWhenSymbolMissing(t *testing.T) {
	missing := liveTailKLine{primary: &stubKLine{err: errors.New("mysql kline: no bars for 830799")}}
	tdx := &stubKLine{bars: datedBars("tdx:kline", "2026-12-04")}
	eastmoney := &stubKLine{bars: datedBars("eastmoney", "2026-12-04")}
	sina := &stubKLine{bars: datedBars("sina", "2026-12-04")}

	bars, err := newKLineChain(missing, mysqlKLineFallback(tdx, eastmoney, sina)).
		KLine(context.Background(), "600519", "day", 60)
	if err != nil {
		t.Fatalf("期望落到通达信，得到错误：%v", err)
	}
	if len(bars) != 1 || bars[0].Meta.Source != "tdx:kline" {
		t.Fatalf("应取通达信结果，实际 %+v", bars)
	}
	if eastmoney.hits != 0 || sina.hits != 0 {
		t.Errorf("通达信已成功时不应再打东财/新浪：eastmoney=%d sina=%d", eastmoney.hits, sina.hits)
	}
}

// 库内数据新到今天时必须直接用 MySQL，不能白打一次通达信。
func TestMySQLKLineFallbackKeepsMySQLWhenFresh(t *testing.T) {
	today := time.Now().In(shanghaiLocation).Format("2006-01-02")
	fresh := liveTailKLine{primary: &stubKLine{bars: datedBars("mysql:raw", today)}}
	tdx := &stubKLine{bars: datedBars("tdx:kline", today)}
	eastmoney := &stubKLine{bars: datedBars("eastmoney", today)}
	sina := &stubKLine{bars: datedBars("sina", today)}

	bars, err := newKLineChain(fresh, mysqlKLineFallback(tdx, eastmoney, sina)).
		KLine(context.Background(), "600519", "day", 60)
	if err != nil {
		t.Fatalf("期望主源成功，得到错误：%v", err)
	}
	if len(bars) != 1 || bars[0].Meta.Source != "mysql:raw" {
		t.Fatalf("应取 MySQL 结果，实际 %+v", bars)
	}
	if tdx.hits != 0 || eastmoney.hits != 0 || sina.hits != 0 {
		t.Errorf("主源成功时不应调用备源：tdx=%d eastmoney=%d sina=%d", tdx.hits, eastmoney.hits, sina.hits)
	}
}
