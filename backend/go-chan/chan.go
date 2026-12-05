// chan.go 对应 rust-chan/src/lib.rs。
// Rust 版通过 extern "C" 暴露给通达信（TDXDLL2），这里以纯 Go 函数提供完全相同的计算逻辑，
// 输入输出均为 float32 切片（对应 Rust 的裸指针缓冲区）。
// Rust 版的 RegisterTdxFunc / G_CALC_FUNC_SETS 属于 TDX 插件 ABI 注册，与算法无关，未移植。
package gochan

import (
	"fmt"
	"io"
)

// logWriter 对应 Rust 版写 c:/tdx/demo.txt 的日志；默认丢弃，测试时可替换。
var logWriter io.Writer = io.Discard

// writeLogEntry 对应 Rust lib.rs 的 write_log_entry
func writeLogEntry(entry string) {
	if logWriter != nil {
		_, _ = io.WriteString(logWriter, entry)
	}
}

// ZigzagConfig 对应 Rust lib.rs 的 struct ZigzagConfig
/*
 * 严格笔，推笔（不允许顶底包含），缺口直接突破成笔
 * 使用千位数值拆分，
 * bi_mode 使用千位拆分，通过位运算，默认严格笔 1，+次高成笔 2， +缺口突破 4，值相加组合
 * pivot mode 使用十位， x0x 表示笔, x1x 表示段, x2x 表示趋势
 * 日志使用个位，xx0 表示无日志(除2的余数为0)，xx1 表示打印日志(除2的余数为1), 大于 2 表示不设进入段
 *
 * pole 使用百位，1xx 表示极值, 2xx 表示极点类型，笔、段端点标识(-1,1;-100,100, -200(临时段端点))
 * 或者
 * mode=5, 小顶底，-1/1, 强顶底,-2/2
 * mode=4, 买卖点，4xx 表示买卖点
 * mode=2，中枢高, 2xx 表示中枢高
 * mode=3，中枢低, 如果中枢扩展，为负值; 3xx 表示中枢低
 * mode=1（默认值), 中枢位置(-2,2);  1xx 表示中枢起始位置
 */
type ZigzagConfig struct {
	BiMode        BiMode
	Log           bool
	SegmentEntry  bool
	PivotMode     PivotMode
	PoleValueMode bool
	PoleEdgeMode  bool

	Signal        bool
	Zg            bool
	Zd            bool
	Fx            bool // 小顶底
	PivotPosition bool
}

// NewZigzagConfig 对应 Rust ZigzagConfig::new(mode, pivot)
func NewZigzagConfig(mode int, pivot bool) ZigzagConfig {
	biMode := NewBiMode(mode)

	var zd, zg, fx, signal, pivotPosition, poleValueMode, poleEdgeMode bool
	modeValue := mode % 1000 / 100 // {获取转折点类型，笔、段、走势高低点}
	if pivot {
		signal = modeValue == 4
		zd = modeValue == 3
		zg = modeValue == 2
		pivotPosition = modeValue == 1
		fx = modeValue == 5
	} else {
		poleValueMode = modeValue == 1
		poleEdgeMode = modeValue == 2
	}

	return ZigzagConfig{
		BiMode:        biMode,
		Log:           mode%10%2 == 1,
		SegmentEntry:  mode%10/2 == 0,
		PivotMode:     NewPivotMode(mode),
		PoleValueMode: poleValueMode,
		PoleEdgeMode:  poleEdgeMode,
		Signal:        signal,
		Zg:            zg,
		Zd:            zd,
		PivotPosition: pivotPosition,
		Fx:            fx,
	}
}

// TdxZigzag 对应 Rust lib.rs 的 extern "C" fn zigzag
// （Rust 中函数名 zigzag 小写、与类型 Zigzag 分属不同模块；Go 同包重名，故加 Tdx 前缀）
func TdxZigzag(dataLen int, pfOUT []float32, pfINaHigh []float32, pfINbLow []float32, mode float32) {
	config := NewZigzagConfig(int(mode), false)
	market := MarketWithBiMode(dataLen, pfINaHigh, pfINbLow, config.BiMode)
	if config.Log {
		writeLogEntry(fmt.Sprintf("\ncreate_market!(%d,%v,%v)\n", dataLen, market.High, market.Low))
	}
	zr := market.Zigzag(config.PivotMode, config.Log, config.SegmentEntry)
	if config.Log {
		writeLogEntry(fmt.Sprintf("\nzr: %v\n", zr))
	}
	var zz *Zigzag
	switch config.PivotMode {
	case PivotModeBI:
		zz = zr.BiZigzag
	case PivotModeDUAN:
		zz = zr.DuanZigzag
	case PivotModeTREND:
		zz = zr.TrendZigzag
	}
	poles := zr.Spins
	for i := range poles {
		pole := &poles[i]
		var value float32
		if config.PoleValueMode {
			value = pole.Value
		} else {
			var level float32
			if (config.PivotMode.IsBi() && pole.Segmented) ||
				(config.PivotMode.IsDuan() && pole.Trended) ||
				(config.PivotMode.IsTrend() && pole.TrendUpgraded) {
				level = 100.
			} else if (config.PivotMode.IsBi() && !pole.Segmented && !pole.Trended && !pole.TrendUpgraded) ||
				(config.PivotMode.IsDuan() && pole.Segmented) ||
				(config.PivotMode.IsTrend() && pole.Trended) {
				level = 1.
			} else {
				level = 0.
			}
			tipMul := float32(1.)
			if zz.Tip > 0 && pole.Index == zz.Tip {
				tipMul = 200.
			}
			value = float32(pole.Edge) * level * tipMul
		}

		pfOUT[pole.Index] = value
	}
	if config.PivotMode == PivotModeBI && config.PoleEdgeMode { // 将最后分段的 state 写入最后一个极点前
		for i := range zz.Intermediate {
			pole := &zz.Intermediate[i]
			pfOUT[pole.Index] = float32(pole.Edge) * 3.
		}
		if len(poles) > 0 {
			pole := &poles[len(poles)-1]
			if pole.Index > 0 {
				pfOUT[pole.Index-1] = float32(zz.State)
			}
		}
	} else {
		for i := range zz.Intermediate {
			pfOUT[zz.Intermediate[i].Index] = zz.Intermediate[i].Value
		}
	}
}

// TdxPivot 对应 Rust lib.rs 的 extern "C" fn pivot
func TdxPivot(dataLen int, pfOUT []float32, pfINaHigh []float32, pfINbLow []float32, mode float32) {
	config := NewZigzagConfig(int(mode), true)
	market := MarketWithBiMode(dataLen, pfINaHigh, pfINbLow, config.BiMode)
	if config.Fx {
		for k, v := range market.FxIndexes {
			pfOUT[k] = float32(v)
		}
		return
	}
	zr := market.Zigzag(config.PivotMode, config.Signal, config.SegmentEntry)

	var zz *Zigzag
	switch config.PivotMode {
	case PivotModeBI:
		zz = zr.BiZigzag
	case PivotModeDUAN:
		zz = zr.DuanZigzag
	case PivotModeTREND:
		zz = zr.TrendZigzag
	}
	if config.Signal {
		if zz.Signals != nil {
			for index, signal := range zz.Signals {
				pfOUT[index] = float32(signal)
			}
		}
		return
	}

	for i := range zz.Pivots {
		pivot := &zz.Pivots[i]
		if config.Zg {
			sign := float32(1.)
			if pivot.Extended {
				sign = -1.
			}
			for k := pivot.Start(); k <= pivot.End(); k++ {
				pfOUT[k] = pivot.High() * sign
			}
		} else if config.Zd {
			sign := float32(1.)
			if pivot.Extended {
				sign = -1.
			}
			for k := pivot.Start(); k <= pivot.End(); k++ {
				pfOUT[k] = pivot.Low() * sign
			}
		} else if config.PivotPosition {
			pfOUT[pivot.Start()] = -2.
			pfOUT[pivot.End()] = 2.
		}
	}
}

// TdxPivotNew 对应 Rust lib.rs 的 extern "C" fn pivot_new
func TdxPivotNew(dataLen int, pfOUT []float32, pfINaHigh []float32, pfINbLow []float32, mode float32) {
	// 解析配置参数
	config := NewZigzagConfig(int(mode), true)
	// 根据配置和输入数据初始化市场数据
	market := MarketWithBiMode(dataLen, pfINaHigh, pfINbLow, config.BiMode)
	// 获取极点信息
	poles := market.Tracer.Poles()
	// 如果是段模式，需要对极点进行标记（stain）
	if config.PivotMode == PivotModeDUAN {
		poles = market.StainDuan(poles)
	}
	// 创建枢轴点查找器实例
	finder := NewPivotFinder()
	// 查找枢轴点（中枢）入口
	entries := finder.Find(poles)
	// 遍历每个枢轴点入口
	for _, entry := range entries {
		// 如果配置要求输出信号
		if config.Signal {
			if entry.Signals != nil {
				for index, signal := range entry.Signals {
					pfOUT[index] = float32(signal)
				}
			}
			continue
		}
		// 如果存在枢轴点，则根据配置输出不同的枢轴点信息
		if entry.Pivot != nil {
			pivot := entry.Pivot
			// 输出中枢的最高值（zg）到对应区间
			if config.Zg {
				sign := float32(1.)
				if pivot.Extended {
					// 如果中枢扩展，则输出负值
					sign = -1.
				}
				for k := pivot.Start(); k <= pivot.End(); k++ {
					pfOUT[k] = pivot.High() * sign
				}
				// 输出中枢的最低值（zd）到对应区间
			} else if config.Zd {
				sign := float32(1.)
				if pivot.Extended {
					// 如果中枢扩展，则输出负值
					sign = -1.
				}
				for k := pivot.Start(); k <= pivot.End(); k++ {
					pfOUT[k] = pivot.Low() * sign
				}
				// 输出中枢的位置（用-2和2标记中枢的起点和终点）
			} else if config.PivotPosition {
				pfOUT[pivot.Start()] = -2.
				pfOUT[pivot.End()] = 2.
			}
		}
	}
}
