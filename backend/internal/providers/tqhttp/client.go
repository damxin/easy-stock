// Package tqhttp 调用本地通达信客户端内置的 TQ HTTP 服务（默认 127.0.0.1:17709）
// 作为 K 线历史源。接口契约参考官方 tdx-tq-local Skill（v1.3.6）并以本机实测为准：
//
//   - 请求为 JSON-RPC：{"id":1,"method":"get_market_data","params":{...}}，参数名用
//     stock_list（snake_case 的 stocklist 返回 ErrorId 10）。
//   - 复权 dividend_type：none / front / back / front_ratio / back_ratio（文档里的
//     qfq/hfq 别名实测不被识别，返回 ErrorId 5）。
//   - 周期 period：1m/5m/15m/30m/60m/1d/1w/1mon/1q/1y。日K由客户端实时追平最新
//     交易日（不依赖盘后下载），分钟线取决于客户端本地缓存。
//   - 出参 result.Value["600519.SH"] 内 Date/Open/High/Low/Close/Volume/Amount/
//     ForwardFactor 均为字符串数组；Amount 单位万元（换算 ×10000 存元），Volume 单位股。
//
// Meta.Source 标注 "tq"（配复权口径后缀）。客户端未运行时 Ping 失败，装配处降级东财。
package tqhttp

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"easy-stock/backend/internal/foundation"
)

const (
	// Source 是 Meta.Source 前缀；复权口径拼在冒号后（如 tq:front）。
	Source       = "tq"
	defaultURL   = "http://127.0.0.1:17709/"
	pingTimeout  = 3 * time.Second
	queryTimeout = 25 * time.Second
)

// Client 是本地通达信 TQ HTTP K 线源。
type Client struct {
	baseURL    string
	adjustment string // dividend_type：none / front / back / front_ratio / back_ratio
	logger     *log.Logger
}

// Option 定制 Client。
type Option func(*Client)

// WithBaseURL 设置 TQ HTTP 服务地址（默认 http://127.0.0.1:17709/）。
func WithBaseURL(url string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(strings.TrimSpace(url), "/") + "/" }
}

// WithAdjustment 设置复权口径（dividend_type），默认 none。
func WithAdjustment(adjustment string) Option {
	return func(c *Client) { c.adjustment = strings.TrimSpace(adjustment) }
}

// WithLogger 注入日志器。
func WithLogger(logger *log.Logger) Option {
	return func(c *Client) { c.logger = logger }
}

// NewClient 构造 Client；调用方需随后 Ping 验证服务可用。
func NewClient(opts ...Option) *Client {
	c := &Client{baseURL: defaultURL, adjustment: "none", logger: log.Default()}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Ping 验证 TQ HTTP 服务在线：用 get_match_stkinfo 发一次轻量探测。
// 客户端未运行时连接被拒，装配处应放弃启用该源。
func (c *Client) Ping(ctx context.Context) error {
	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	var payload struct {
		Result struct {
			ErrorID string `json:"ErrorId"`
			Value   []struct {
				Code string `json:"Code"`
			} `json:"Value"`
		} `json:"result"`
	}
	if err := c.rpc(pingCtx, "get_match_stkinfo", map[string]any{"key_word": "平安银行"}, &payload); err != nil {
		return fmt.Errorf("tq kline source: %w", err)
	}
	if payload.Result.ErrorID != "0" {
		return fmt.Errorf("tq kline source: ping ErrorId=%s", payload.Result.ErrorID)
	}
	return nil
}

// KLine 返回 K 线。period 词表与 eastMoneyPeriod 对齐：
// day/daily/101 → 1d；week/weekly/102 → 1w；month/monthly/103 → 1mon；
// 1/5/15/30 分钟直传；60 分钟 TQ 不支持（实测 "period error"），报 unsupported
// 让上层降级到东财。
func (c *Client) KLine(ctx context.Context, symbol string, period string, limit int) ([]foundation.KLine, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	normalized, err := foundation.NormalizeSymbol(symbol)
	if err != nil {
		return nil, err
	}
	if err := supportedMarket(normalized.Market); err != nil {
		return nil, err
	}
	tqPeriod, err := tqPeriod(period)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 120
	}

	start := time.Now()
	var payload struct {
		Result struct {
			ErrorID string `json:"ErrorId"`
			HasMore bool   `json:"has_more"`
			Value   map[string]struct {
				ErrorID string `json:"ErrorId"`
				Date    []string `json:"Date"`
				Time    []string `json:"Time"`
				Open    []string `json:"Open"`
				High    []string `json:"High"`
				Low     []string `json:"Low"`
				Close   []string `json:"Close"`
				Volume  []string `json:"Volume"`
				Amount  []string `json:"Amount"`
			} `json:"Value"`
		} `json:"result"`
	}
	params := map[string]any{
		"stock_list":     []string{normalized.Canonical},
		"period":         tqPeriod,
		"count":          limit,
		"dividend_type":  c.adjustment,
	}
	if err := c.rpc(ctx, "get_market_data", params, &payload); err != nil {
		return nil, fmt.Errorf("tq kline: %w", err)
	}
	if payload.Result.ErrorID != "0" {
		return nil, fmt.Errorf("tq kline: ErrorId=%s for %s %s", payload.Result.ErrorID, normalized.Canonical, tqPeriod)
	}
	// has_more 只在多标的批量时出现（KlinePaged），单标的单页返回即完整。
	bar, ok := payload.Result.Value[normalized.Canonical]
	if !ok {
		return nil, fmt.Errorf("tq kline: no data for %s", normalized.Canonical)
	}
	if bar.ErrorID != "" && bar.ErrorID != "0" {
		return nil, fmt.Errorf("tq kline: %s ErrorId=%s", normalized.Canonical, bar.ErrorID)
	}
	lines, err := toKLines(normalized.Canonical, tqPeriod, bar, c.sourceMeta(start))
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("tq kline: empty series for %s %s", normalized.Canonical, tqPeriod)
	}
	return lines, nil
}

// rpc 发一次 JSON-RPC 请求并把 result 之外的整体响应解到 out。
func (c *Client) rpc(ctx context.Context, method string, params map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{"id": 1, "method": method, "params": params})
	if err != nil {
		return err
	}
	request, err := httpNewRequest(ctx, c.baseURL, body)
	if err != nil {
		return err
	}
	response, err := c.httpClient().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return fmt.Errorf("http status %d", response.StatusCode)
	}
	if err := json.NewDecoder(response.Body).Decode(out); err != nil {
		return err
	}
	return nil
}

func (c *Client) sourceMeta(start time.Time) foundation.SourceMeta {
	source := Source
	if c.adjustment != "" && c.adjustment != "none" {
		source = Source + ":" + c.adjustment
	} else {
		source = Source + ":none"
	}
	return foundation.SourceMeta{
		Source:    source,
		SourceURL: c.baseURL,
		FetchedAt: time.Now(),
		LatencyMS: time.Since(start).Milliseconds(),
	}
}

// tqPeriod 把对外周期词表映射为 TQ 的 period 值。
func tqPeriod(period string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(period)) {
	case "", "day", "daily", "101":
		return "1d", nil
	case "week", "weekly", "102":
		return "1w", nil
	case "month", "monthly", "103":
		return "1mon", nil
	case "1":
		return "1m", nil
	case "5", "5m":
		return "5m", nil
	case "15":
		return "15m", nil
	case "30":
		return "30m", nil
	case "60":
		// TQ 无 60m 周期（实测返回 "period error"），报 unsupported 让上层降级到东财。
		return "", fmt.Errorf("tq kline: unsupported period %q", period)
	default:
		return "", fmt.Errorf("tq kline: unsupported period %q", period)
	}
}

// supportedMarket TQ 支持沪深京及扩展市场，这里只放行沪深——北交所在前端目录里
// 存在，但本源第一版只承诺沪深A股口径，其余交给上层降级。
func supportedMarket(market string) error {
	if market != "SH" && market != "SZ" {
		return fmt.Errorf("tq kline: market %s not available locally", market)
	}
	return nil
}
