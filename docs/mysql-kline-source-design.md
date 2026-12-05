# 本地 MySQL K 线主源设计

日期：2026-11-21。目标：开源版 oss-main / upstream。状态：已实现（v1）。

## 1. 目标与范围

把用户本机 MySQL/MariaDB 行情库（缠论 pro 维护的 `changlun` 库）接入 easy-stock，作为**股票 K 线主源**：日线与 5 分钟线直接查本地库，东财降为 fallback；盘中当日日线由实时行情补一根。目标是减少对网络行情源的依赖、提升历史 K 线查询的稳定性与速度。

不在范围内：前复权（库无分红送转表）、北交所（库无数据）、1/15/30/60 分钟线（库无数据）、期货品种、ETF K 线主源切换（`ETFKLinePrimary` 是独立链路）。

## 2. 数据来源与口径实测

- 库：`changlun`（MariaDB 11.x，本机 `127.0.0.1:13306`）。K 线表 `dbbardata`（vnpy 结构 + 扩展列），联合唯一索引 `(symbol, exchange, interval, datetime)`，单票查询毫秒级。9658 万行，日线覆盖 000001 自 1991 年起、600000 自 1999 年起，更新到最近交易日收盘（由缠论 pro 同步链路维护）。
- 交易日历表 `ttradedate`（exchange/trade_date），用于判断"今天是否交易日"，不外接日历。
- **复权口径：不复权（raw）**。2026-11-21 用腾讯 `newfqkline` 三口径（bfq/qfq/hfq）对 600000/000001/600519 全历史逐日对比实测：不复权一致率 99-100%（差异均为 ±0.01 舍入），前/后复权完全对不上（<3.5%）。测试工具见 `%TEMP%/kline-adjust-test/`。
- 已知数据缺口：000001 比腾讯少 141 根早期数据；北交所完全没有。

## 3. 配置

环境变量 `A_STOCK_KLINE_MYSQL_DSN`（`backend/cmd/server/main.go` 读入 → `httpapi.Config.KLineMySQLDSN`），格式：

```
changlun:<密码>@tcp(127.0.0.1:13306)/changlun
```

也可以在「系统设置 → 行情与内容数据源」里填「本地 MySQL K 线源 DSN」（`appsettings.Credentials.KLineMySQLDSN`，`POST /api/v1/settings/kline-mysql/test` 可在保存前试连并检查库内日线尾部）。**设置页的值优先，env 只在设置页为空时兜底**；DSN 在后端启动时读取，保存后需重启后端才生效。GET 设置只回"已配置"，不回任何片段。

未设置或 Ping 失败时：保持原装配（通达信主源/东财/新浪备源），行为与旧版完全一致。DSN 含密码：设置页保存时明文存本机 `settings.json`（与 Tushare Token、Cookie 同一份文件，不进仓库），这是相对早期"只走 env"取舍的变更。

## 4. 装配与降级链

- `mysqldb.NewClient`（`backend/internal/providers/mysqldb/client.go`）实现 `foundation.KLineProvider`。
- `server.go` 装配：DSN 可用时 `KLinePrimary = liveTailKLine{mysql, Realtime, TradingDate}`，`KLineFallback = mysqlKLineFallback(tdx, eastmoney, sina)`（通达信 → 东财 → 新浪）；monitor 链 `newKLineChain(KLinePrimary, KLineFallback)` 自动变为 mysql→通达信→东财→新浪。
- `loadKLine`（`server.go`）降级条件从"仅 error"放宽为"error 或空结果"：本地库没有的标的（北交所、缺票）静默落回通达信，与 realtimeFallback/klineChain 的"空 = 失败"语义一致。
- 周期词表（对齐 `eastMoneyPeriod`）：
  - `day/daily/101` → SQL `interval='d'`
  - `week/weekly/102`、`month/monthly/103` → 查 `d` 后 Go 内聚合成周/月 K（首开/最高/最低/末收，量额累加）
  - `5` → `interval='5m'`
  - `1/15/30/60/120` → unsupported error → 走东财/新浪
- 字段映射：`turnover→Amount`、`perchange→ChangePercent`；`Meta.Source = "mysql:raw"`。

## 5. 陈旧检测与盘中补当根日线（liveTailKLine）

`backend/internal/httpapi/kline_live_tail.go`（模式照 `realtime_fallback.go`）：

1. 库内最后一根早于今天时，先用 `MissingTradingDays`（查 `ttradedate` 开区间计数）统计最后一根与今天之间**缺了几个整交易日**——同步链路可能中断多天，不能默认只缺一天；
2. **缺口 > 0：报错降级**到通达信→东财→新浪。实时行情只能组装当根 bar，回填不了历史缺口，继续用会留下断档；
3. 缺口判定查询失败：同样降级（不确定库是否完整时不赌）；
4. 缺口 == 0 且 `period=day` 且今天是交易日：调既有 Realtime 链取 Quote（Symbol 按 canonical 匹配），`Open/High/Low/Price/Volume/Amount/PreviousClose` 组装当根 bar，`Meta.Source = "realtime:live-tail"`；实时行情失败只记日志，不影响返回库内数据；
5. 缺口检测对所有周期生效（week/month/5m 陈旧超过一天也整体降级）；缺口 == 0 时周/月 K 与 5 分钟线按库内数据返回。

已知取舍：周/月 K 的当前桶与 5 分钟线盘中尾部不含今天（东财口径含）——缺口为 0 时属"只缺当根"，不再为周/月桶做实时合并。历史中段若有个别日期断档（同步瑕疵）暂不检测，只有尾部陈旧会触发降级。

## 6. 数据源健康

`source_health.go`：DSN 配置时注册 `mysql` 探针（`KLine(ctx,"600519.SH","day",2)`）与清单条目 `{ID:"mysql", Name:"本地 MySQL", Category:"kline"}`（插在财联社之后）；未配置时不出现在 `GET /api/v1/sources`。

## 7. 测试

- `providers/mysqldb/client_test.go`：周期/交易所映射、周月聚合、无 DSN 报错（离线）；真库集成测试由 `A_STOCK_LIVE_TEST=1` + `A_STOCK_KLINE_MYSQL_DSN` 门控（断言 600000 不复权收盘 10.87、交易日历判定）。
- `httpapi/kline_live_tail_test.go`：补 bar、非交易日/日历失败/实时失败不穿透、非 day 周期绕过、主源错误透传（全 stub）。
- `httpapi/kline_fallback_test.go`：新增"主源空结果降级"整站用例（模拟北交所股票）。
- `httpapi/kline_mysql_fallback_test.go`：MySQL 主源生效时的降级顺序——尾部陈旧、缺票都先落通达信，库内数据新到今天时直接用 MySQL 且不打备源。
