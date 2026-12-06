package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"easy-stock/backend/internal/foundation"
)

type recordingKLine struct {
	limit int
	bars  []foundation.KLine
}

func (r *recordingKLine) KLine(_ context.Context, _ string, _ string, limit int) ([]foundation.KLine, error) {
	r.limit = limit
	return r.bars, nil
}

// limit=all 要真的把「尽量取全」的上限传给数据源，而不是退回默认 120 根。
func TestKLineAllLimitReachesTheProvider(t *testing.T) {
	for _, item := range []struct {
		period string
		want   int
	}{{"day", 100000}, {"week", 100000}, {"month", 100000}, {"5", 20000}, {"60", 20000}} {
		t.Run(item.period, func(t *testing.T) {
			provider := &recordingKLine{bars: []foundation.KLine{{Close: 10, Meta: foundation.SourceMeta{Source: "tdx:kline"}}}}
			server := &Server{kLineSources: map[string]KLineProvider{"tdx": provider}}
			recorder := httptest.NewRecorder()
			server.kline(recorder, klineRequest("/api/v1/quotes/kline?symbol=600519.SH&period="+item.period+"&limit=all&source=tdx"))
			if recorder.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			if provider.limit != item.want {
				t.Errorf("period=%s 传给数据源的 limit=%d，期望 %d", item.period, provider.limit, item.want)
			}
		})
	}
}

func klineRequest(target string) *http.Request {
	return httptest.NewRequest(http.MethodGet, target, nil)
}

// 指定来源时只用那个来源：别的源再健康也不能顶替，否则界面上的来源切换没有意义。
func TestKLinePinnedSourceDoesNotFallBack(t *testing.T) {
	tdx := &stubKLine{err: errors.New("tdx 不可用")}
	sina := &stubKLine{bars: okBars(2)}
	server := &Server{kLineSources: map[string]KLineProvider{"tdx": tdx, "sina": sina}}

	recorder := httptest.NewRecorder()
	server.kline(recorder, klineRequest("/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=2&source=tdx"))

	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("指定来源失败时应报错，status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if sina.hits != 0 {
		t.Errorf("指定来源失败时不应调用其它来源，sina 被调用 %d 次", sina.hits)
	}
}

func TestKLinePinnedSourceReturnsThatSource(t *testing.T) {
	tdx := &stubKLine{bars: []foundation.KLine{{Close: 10, Meta: foundation.SourceMeta{Source: "tdx:kline"}}}}
	server := &Server{kLineSources: map[string]KLineProvider{"tdx": tdx}}

	recorder := httptest.NewRecorder()
	server.kline(recorder, klineRequest("/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=1&source=tdx"))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var payload struct {
		Data []foundation.KLine `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data) != 1 || payload.Data[0].Meta.Source != "tdx:kline" {
		t.Fatalf("应返回指定来源的数据，实际 %+v", payload.Data)
	}
}

func TestKLineUnknownSourceIsRejected(t *testing.T) {
	server := &Server{kLineSources: map[string]KLineProvider{"tdx": &stubKLine{bars: okBars(1)}}}

	recorder := httptest.NewRecorder()
	server.kline(recorder, klineRequest("/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=1&source=wind"))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("未知来源应 400，status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

// 目录里有、但本机没配（例如没填 MySQL DSN）的来源要明确说不可用，而不是当成未知来源。
func TestKLineUnavailableSourceReportsServiceUnavailable(t *testing.T) {
	server := &Server{kLineSources: map[string]KLineProvider{"tdx": &stubKLine{bars: okBars(1)}}}

	recorder := httptest.NewRecorder()
	server.kline(recorder, klineRequest("/api/v1/quotes/kline?symbol=600519.SH&period=day&limit=1&source=mysql"))

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("未配置来源应 503，status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestKLinePinnedSourceRejectsHongKong(t *testing.T) {
	server := &Server{kLineSources: map[string]KLineProvider{"tdx": &stubKLine{bars: okBars(1)}}}

	recorder := httptest.NewRecorder()
	server.kline(recorder, klineRequest("/api/v1/quotes/kline?symbol=00700.HK&period=day&limit=1&source=tdx"))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("港股不应接受指定来源，status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestKLineSourcesListsAvailability(t *testing.T) {
	server := &Server{kLineSources: map[string]KLineProvider{"tdx": &stubKLine{bars: okBars(1)}}}

	recorder := httptest.NewRecorder()
	server.klineSources(recorder, klineRequest("/api/v1/quotes/kline/sources"))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var payload struct {
		Data []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Available bool   `json:"available"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data) != 4 {
		t.Fatalf("应列出 4 个来源，实际 %d", len(payload.Data))
	}
	availability := map[string]bool{}
	for _, item := range payload.Data {
		availability[item.ID] = item.Available
	}
	if availability["mysql"] {
		t.Errorf("未配置 MySQL 时 available 应为 false")
	}
	if !availability["tdx"] {
		t.Errorf("已装配的通达信应为 available")
	}
}
