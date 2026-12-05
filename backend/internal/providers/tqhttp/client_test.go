package tqhttp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// newTestServer 起一个模拟 TQ HTTP 服务的测试服务器。
func newTestServer(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewClient(WithBaseURL(server.URL))
}

func TestKLineDay(t *testing.T) {
	client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["method"] != "get_market_data" {
			t.Fatalf("method = %v", payload["method"])
		}
		params := payload["params"].(map[string]any)
		if params["stock_list"].([]any)[0] != "600519.SH" {
			t.Fatalf("stock_list = %v", params["stock_list"])
		}
		if params["dividend_type"] != "none" {
			t.Fatalf("dividend_type = %v", params["dividend_type"])
		}
		// 出参结构与真机一致：全部字符串、Amount 单位万元。
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 1,
			"result": map[string]any{
				"ErrorId": "0",
				"Value": map[string]any{
					"600519.SH": map[string]any{
						"Date":    []string{"20261203", "20261204"},
						"Open":    []string{"1477.02", "1489.88"},
						"High":    []string{"1485.00", "1518.51"},
						"Low":     []string{"1466.00", "1472.80"},
						"Close":   []string{"1485.00", "1513.00"},
						"Volume":  []string{"2983443", "57515"},
						"Amount":  []string{"44033.23", "8658.15"},
						"ForwardFactor": []string{"1.0", "1.0"},
					},
				},
			},
		})
	})
	lines, err := client.KLine(nil, "600519.SH", "day", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 {
		t.Fatalf("len = %d", len(lines))
	}
	last := lines[1]
	if last.Close != 1513 || last.Open != 1489.88 {
		t.Fatalf("prices = %v/%v", last.Open, last.Close)
	}
	// Amount 万元 → 元。
	if last.Amount != 86581500 {
		t.Fatalf("amount = %v, want 86581500", last.Amount)
	}
	if last.Time.Format("2006-01-02") != "2026-12-04" {
		t.Fatalf("time = %v", last.Time)
	}
	if last.Meta.Source != "tq:none" {
		t.Fatalf("source = %q", last.Meta.Source)
	}
}

func TestKLineMinute(t *testing.T) {
	client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		params := mustParams(t, r)
		if params["period"] != "5m" {
			t.Fatalf("period = %v", params["period"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 1,
			"result": map[string]any{
				"ErrorId": "0",
				"Value": map[string]any{
					"600519.SH": map[string]any{
						"Date":   []string{"20261204", "20261204"},
						"Time":   []string{"145500", "150000"},
						"Open":   []string{"1512.96", "1512.00"},
						"High":   []string{"1518.00", "1518.20"},
						"Low":    []string{"1512.39", "1511.00"},
						"Close":  []string{"1518.00", "1513.00"},
						"Volume": []string{"564967", "100000"},
						"Amount": []string{"8570.00", "1513.00"},
					},
				},
			},
		})
	})
	lines, err := client.KLine(nil, "600519.SH", "5", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 {
		t.Fatalf("len = %d", len(lines))
	}
	if lines[0].Time.Format("2006-01-02 15:04") != "2026-12-04 14:55" {
		t.Fatalf("time = %v", lines[0].Time)
	}
	if lines[1].Time.Format("15:04") != "15:00" {
		t.Fatalf("time2 = %v", lines[1].Time)
	}
}

func TestPeriodMapping(t *testing.T) {
	cases := map[string]string{
		"": "1d", "day": "1d", "101": "1d",
		"week": "1w", "month": "1mon",
		"1": "1m", "5": "5m", "15": "15m", "30": "30m",
	}
	for input, want := range cases {
		got, err := tqPeriod(input)
		if err != nil || got != want {
			t.Fatalf("tqPeriod(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	// TQ 无 60m 周期（实测 "period error"）。
	if _, err := tqPeriod("60"); err == nil {
		t.Fatal("period 60 should be unsupported")
	}
	if _, err := tqPeriod("120"); err == nil {
		t.Fatal("period 120 should be unsupported")
	}
}

func TestErrorPropagation(t *testing.T) {
	// 顶层 ErrorId 非 0 → 报错。
	client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": map[string]any{"ErrorId": "5"}})
	})
	if _, err := client.KLine(nil, "600519.SH", "day", 2); err == nil {
		t.Fatal("top ErrorId=5 should error")
	}
	// 单标的 ErrorId 非 0 → 报错。
	client2 := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 1,
			"result": map[string]any{
				"ErrorId": "0",
				"Value":   map[string]any{"600519.SH": map[string]any{"ErrorId": "6", "Date": []string{}}},
			},
		})
	})
	if _, err := client2.KLine(nil, "600519.SH", "day", 2); err == nil {
		t.Fatal("per-stock ErrorId=6 should error")
	}
}

func TestPing(t *testing.T) {
	client := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 1,
			"result": map[string]any{
				"ErrorId": "0",
				"Value":   []map[string]any{{"Code": "000001.SZ", "Name": "平安银行"}},
			},
		})
	})
	if err := client.Ping(t.Context()); err != nil {
		t.Fatalf("ping = %v", err)
	}
	// 服务不可达 → 报错。
	down := NewClient(WithBaseURL("http://127.0.0.1:1/"))
	if err := down.Ping(t.Context()); err == nil {
		t.Fatal("down service should fail ping")
	}
}

func mustParams(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	return payload["params"].(map[string]any)
}
