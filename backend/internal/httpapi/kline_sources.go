package httpapi

import (
	"net/http"
	"strings"
)

// klineAllLimit 把 limit=all 换成各周期「尽量取全」的上限：日 / 周 / 月线全历史只有几千根，
// 分钟线全历史几十万根，接口和图表都扛不住，所以分钟周期封顶。
func klineAllLimit(period string) int {
	switch strings.ToLower(strings.TrimSpace(period)) {
	case "1", "5", "15", "30", "60", "120":
		return 20000
	default:
		return 100000
	}
}

// klineSourceCatalog 是界面上可指定的 A 股 K 线来源，顺序即展示顺序。
var klineSourceCatalog = []struct {
	ID   string
	Name string
}{
	{ID: "mysql", Name: "本地 MySQL 行情库"},
	{ID: "tdx", Name: "通达信"},
	{ID: "eastmoney", Name: "东方财富"},
	{ID: "sina", Name: "新浪财经"},
}

func klineSourceKnown(id string) bool {
	for _, item := range klineSourceCatalog {
		if item.ID == id {
			return true
		}
	}
	return false
}

// klineSources 告诉界面每个来源当前是否可用：MySQL 没配 DSN 或连不上时 available=false。
func (s *Server) klineSources(w http.ResponseWriter, r *http.Request) {
	items := make([]map[string]any, 0, len(klineSourceCatalog))
	for _, item := range klineSourceCatalog {
		_, available := s.kLineSources[item.ID]
		items = append(items, map[string]any{"id": item.ID, "name": item.Name, "available": available})
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}
