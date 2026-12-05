package tqhttp

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"easy-stock/backend/internal/foundation"
)

// httpClient 每次调用新建（无连接池需求：本机 HTTP，QPS 极低）。
func (c *Client) httpClient() *http.Client {
	return &http.Client{Timeout: queryTimeout}
}

// httpNewRequest 构造 POST 请求。
func httpNewRequest(ctx context.Context, url string, body []byte) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	return request, nil
}

// toKLines 把 get_market_data 的字符串数组列转成 foundation.KLine。
// Date 为 YYYYMMDD（分钟线另有 Time 为 HHMMSS 或 YYYYMMDDHHMMSS，按实测兼容两种）。
// Amount 单位万元 → 元；Volume 单位股。
func toKLines(canonical string, tqPeriod string, bar struct {
	ErrorID string   `json:"ErrorId"`
	Date    []string `json:"Date"`
	Time    []string `json:"Time"`
	Open    []string `json:"Open"`
	High    []string `json:"High"`
	Low     []string `json:"Low"`
	Close   []string `json:"Close"`
	Volume  []string `json:"Volume"`
	Amount  []string `json:"Amount"`
}, meta foundation.SourceMeta) ([]foundation.KLine, error) {
	n := len(bar.Date)
	if n == 0 {
		return nil, nil
	}
	intraday := strings.HasSuffix(tqPeriod, "m")
	lines := make([]foundation.KLine, 0, n)
	for i := 0; i < n; i++ {
		timestamp, err := parseBarTime(bar.Date[i], timeAt(bar.Time, i), intraday)
		if err != nil {
			return nil, err
		}
		open, err := strconv.ParseFloat(strings.TrimSpace(bar.Open[i]), 64)
		if err != nil {
			return nil, fmt.Errorf("tq kline: open %q: %w", bar.Open[i], err)
		}
		high, _ := strconv.ParseFloat(strings.TrimSpace(bar.High[i]), 64)
		low, _ := strconv.ParseFloat(strings.TrimSpace(bar.Low[i]), 64)
		close, err := strconv.ParseFloat(strings.TrimSpace(bar.Close[i]), 64)
		if err != nil {
			return nil, fmt.Errorf("tq kline: close %q: %w", bar.Close[i], err)
		}
		volume, _ := strconv.ParseFloat(strings.TrimSpace(bar.Volume[i]), 64)
		amountWan, _ := strconv.ParseFloat(strings.TrimSpace(bar.Amount[i]), 64)
		lines = append(lines, foundation.KLine{
			Symbol: canonical,
			Time:   timestamp,
			Open:   open,
			High:   high,
			Low:    low,
			Close:  close,
			Volume: volume,
			Amount: amountWan * 10000,
			Meta:   meta,
		})
	}
	return lines, nil
}

// timeAt 取 Time 数组第 i 项，越界返回空串。
func timeAt(times []string, i int) string {
	if i < len(times) {
		return times[i]
	}
	return ""
}

// parseBarTime 解析日期与可选时间。日K：YYYYMMDD；分钟线：日期 + Time（HHMMSS 或
// YYYYMMDDHHMMSS）。
func parseBarTime(date string, clock string, intraday bool) (time.Time, error) {
	date = strings.TrimSpace(date)
	clock = strings.TrimSpace(clock)
	if intraday && len(clock) >= 6 {
		// Time 可能是 HHMMSS 或完整 YYYYMMDDHHMMSS。
		if len(clock) == 14 && strings.HasPrefix(clock, date) {
			clock = clock[8:]
		}
		if len(clock) == 6 {
			hh, errH := strconv.Atoi(clock[:2])
			mm, errM := strconv.Atoi(clock[2:4])
			ss, errS := strconv.Atoi(clock[4:6])
			day, errD := time.ParseInLocation("20060102", date, foundation.AStockLocation)
			if errH == nil && errM == nil && errS == nil && errD == nil {
				return time.Date(day.Year(), day.Month(), day.Day(), hh, mm, ss, 0, foundation.AStockLocation), nil
			}
		}
	}
	parsed, err := time.ParseInLocation("20060102", date, foundation.AStockLocation)
	if err != nil {
		return time.Time{}, fmt.Errorf("tq kline: date %q: %w", date, err)
	}
	return parsed, nil
}
