package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"easy-stock/backend/internal/providers/mysqldb"
)

// klineMySQLTestRequest 允许在保存前用尚未落盘的 DSN 试连；留空则依次用已保存值、env。
type klineMySQLTestRequest struct {
	DSN string `json:"dsn"`
}

// klineMySQLProbeSymbol 用一个沪深大盘股探库内日线尾部，走 (symbol, exchange, interval, datetime) 唯一索引。
const klineMySQLProbeSymbol = "600000"

// klineMySQLTest 验证本地 MySQL K 线源：能否连上、库内日线是否新到可以安全启用。
// 响应不回显 DSN 的任何片段，错误信息里的连接串与密码也会被抹掉。
func (s *Server) klineMySQLTest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var request klineMySQLTestRequest
	if r.ContentLength != 0 {
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeError(w, http.StatusBadRequest, "设置请求格式无效")
			return
		}
		if err := ensureJSONEOF(decoder); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	dsn := strings.TrimSpace(request.DSN)
	source := "input"
	if dsn == "" && s.settingsStore != nil {
		dsn = strings.TrimSpace(s.settingsStore.Snapshot().Credentials.KLineMySQLDSN)
		source = "settings"
	}
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("A_STOCK_KLINE_MYSQL_DSN"))
		source = "env"
	}
	if dsn == "" {
		writeError(w, http.StatusBadRequest, "未配置 MySQL K 线源 DSN")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	options := []mysqldb.Option{mysqldb.WithDSN(dsn)}
	if s.logger != nil {
		options = append(options, mysqldb.WithLogger(s.logger))
	}
	client := mysqldb.NewClient(options...)
	defer func() { _ = client.Close() }()

	result := map[string]any{"source": source}
	if err := client.Ping(ctx); err != nil {
		result["ok"] = false
		result["message"] = "连接失败：" + redactKLineDSN(err.Error(), dsn)
		writeJSON(w, http.StatusOK, map[string]any{"data": result})
		return
	}

	result["ok"] = true
	result["probe_symbol"] = klineMySQLProbeSymbol
	lines, err := client.KLine(ctx, klineMySQLProbeSymbol, "day", 1)
	if err != nil || len(lines) == 0 {
		message := "连接成功，但读取日线失败"
		if err != nil {
			message += "：" + redactKLineDSN(err.Error(), dsn)
		}
		result["ok"] = false
		result["message"] = message
		writeJSON(w, http.StatusOK, map[string]any{"data": result})
		return
	}

	last := lines[len(lines)-1].Time.In(shanghaiLocation).Format("2006-01-02")
	today := time.Now().In(shanghaiLocation).Format("2006-01-02")
	result["latest_bar"] = last
	result["today"] = today
	if last >= today {
		result["missing_trading_days"] = 0
		result["stale"] = false
		result["message"] = "连接成功，库内日线已更新到今天。"
		writeJSON(w, http.StatusOK, map[string]any{"data": result})
		return
	}

	missing, err := client.MissingTradingDays(ctx, last, today)
	if err != nil {
		result["stale"] = true
		result["message"] = "连接成功，但无法判定库内日线是否完整（" + redactKLineDSN(err.Error(), dsn) + "）；启用后会降级到网络源。"
		writeJSON(w, http.StatusOK, map[string]any{"data": result})
		return
	}
	result["missing_trading_days"] = missing
	result["stale"] = missing > 0
	if missing > 0 {
		result["message"] = fmt.Sprintf("连接成功，但库内日线停在 %s，落后 %d 个交易日；启用后 K 线会整体降级到网络源。", last, missing)
	} else {
		result["message"] = fmt.Sprintf("连接成功，库内日线到 %s，只缺正在形成的当根；启用后盘中由实时行情补齐。", last)
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": result})
}

// redactKLineDSN 抹掉错误信息里可能回显的连接串或密码。
func redactKLineDSN(message string, dsn string) string {
	message = strings.ReplaceAll(message, dsn, "<dsn>")
	if at := strings.Index(dsn, "@"); at > 0 {
		if colon := strings.Index(dsn[:at], ":"); colon >= 0 && colon+1 < at {
			if password := dsn[colon+1 : at]; password != "" {
				message = strings.ReplaceAll(message, password, "***")
			}
		}
	}
	return message
}
