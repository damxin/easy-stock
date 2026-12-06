// macd.go — MACD 指标计算。
// 纯新增模块：不属于 rust-chan 移植范围，无 Rust 锚点；
// 供背驰检测（beichi.go）计算笔的 MACD 力度面积使用。
package gochan

// emaValues 指数移动平均。
// 播种方式与 TradingView ta.ema 一致：前 length-1 根为暖机段（输出 0，
// 对应 Pine 的 na），第 length 根取 SMA(length) 为种子，此后按
// alpha = 2/(length+1) 递推。
func emaValues(values []float32, length int) []float32 {
	out := make([]float32, len(values))
	if length <= 0 || len(values) == 0 {
		return out
	}
	alpha := 2.0 / float64(length+1)
	var sum float64
	for i, v := range values {
		if i < length-1 {
			sum += float64(v)
			continue
		}
		if i == length-1 {
			sum += float64(v)
			out[i] = float32(sum / float64(length))
			continue
		}
		out[i] = float32(alpha*float64(v) + (1-alpha)*float64(out[i-1]))
	}
	return out
}

// macdHistSeries MACD 柱值序列：hist = DIF - DEA，
// DIF = EMA(fast) - EMA(slow)，DEA = EMA(signal) of DIF。
// 通达信惯例的柱值是 2×(DIF-DEA)，背驰比较的是面积比值，常数因子约去，
// 两种定义等价。DIF 在 slow 线有效前置 0（避免快线暖机值污染 DEA 播种），
// 因此前 slow-1+signal-1 根为暖机段（输出近似 0，对应 Pine 的 na）；
// 覆盖暖机段的笔面积与 Pine 的 na 跳过语义略有差异，见 beichi.go 注释。
func macdHistSeries(close []float32, fast, slow, signal int) []float32 {
	emaFast := emaValues(close, fast)
	emaSlow := emaValues(close, slow)
	dif := make([]float32, len(close))
	for i := range close {
		if i >= slow-1 {
			dif[i] = emaFast[i] - emaSlow[i]
		}
	}
	dea := emaValues(dif, signal)
	hist := make([]float32, len(close))
	for i := range close {
		hist[i] = dif[i] - dea[i]
	}
	return hist
}
