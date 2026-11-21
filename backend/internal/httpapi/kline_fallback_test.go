package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"easy-stock/backend/internal/foundation"
	"easy-stock/backend/internal/providers/sina"
)

type unavailableKLineProvider struct{}

func (unavailableKLineProvider) KLine(context.Context, string, string, int) ([]foundation.KLine, error) {
	return nil, errors.New("primary kline source unavailable")
}

type emptyKLineProvider struct{}

// EmptyKLineProvider 模拟本地 MySQL 没有该标的（如北交所股票）：不报错但结果为空。
func (emptyKLineProvider) KLine(context.Context, string, string, int) ([]foundation.KLine, error) {
	return nil, nil
}

// 主源空结果（未报错）同样要降级到 fallback，否则缺票时前端直接拿到空数据。
func TestKLineEmptyPrimaryFallsBackToSina(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("scale") != "240" || query.Get("datalen") != "3" {
			t.Errorf("unexpected Sina daily request: %s", r.URL)
			http.Error(w, "invalid daily request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`callback([{"day":"2026-11-18","open":"10.50","high":"10.90","low":"10.40","close":"10.72","volume":"700000"},{"day":"2026-11-19","open":"10.72","high":"10.95","low":"10.60","close":"10.82","volume":"650000"},{"day":"2026-11-20","open":"10.80","high":"10.98","low":"10.70","close":"10.87","volume":"760000"}]);`))
	}))
	defer upstream.Close()
	server := NewServer(Config{
		KLinePrimary:  emptyKLineProvider{},
		KLineFallback: sina.NewClient(sina.WithKLineBaseURL(upstream.URL)),
	})
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/quotes/kline?symbol=830799.BJ&period=day&limit=3", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("empty-primary fallback status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var payload struct {
		Data []foundation.KLine `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data) != 3 || payload.Data[len(payload.Data)-1].Close != 10.87 || payload.Data[0].Meta.Source != "sina" {
		t.Fatalf("unexpected fallback bars: %+v", payload.Data)
	}
}

func TestMonthlyKLineFallsBackToSina(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("scale") != "7200" || query.Get("datalen") != "1" || (query.Get("symbol") != "sh603278" && query.Get("symbol") != "sz003029") {
			t.Errorf("unexpected Sina monthly request: %s", r.URL)
			http.Error(w, "invalid monthly request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`callback([{"day":"2026-09-30","open":"10.00","high":"12.00","low":"9.00","close":"11.00","volume":"10000"}]);`))
	}))
	defer upstream.Close()
	server := NewServer(Config{
		KLinePrimary:  unavailableKLineProvider{},
		KLineFallback: sina.NewClient(sina.WithKLineBaseURL(upstream.URL)),
	})
	for _, symbol := range []string{"603278.SH", "003029.SZ"} {
		t.Run(symbol, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			server.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/quotes/kline?symbol="+symbol+"&period=month&limit=1", nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("monthly fallback status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			var payload struct {
				Data []foundation.KLine `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if len(payload.Data) != 1 || payload.Data[0].Symbol != symbol || payload.Data[0].Close != 11 || payload.Data[0].Time.Format("2006-01-02") != "2026-09-30" || payload.Data[0].Meta.Source != "sina" {
				t.Fatalf("unexpected monthly fallback bars: %+v", payload.Data)
			}
		})
	}
}
