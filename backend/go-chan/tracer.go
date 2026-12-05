// tracer.go — 分笔器（Tracer）。
// 对应 rust-chan/src/market.rs:887-1071（Tracer 结构体、update、poles）。
// 拆分自 market.go（架构评审候选 A）：同包移动，声明顺序与 Rust 一致，不改变任何行为。
package gochan

// Tracer 分笔器（对应 Rust struct Tracer）
type Tracer struct {
	Strokes []Stroke
	biMode  BiMode
}

// NewTracer 对应 Rust Tracer::new
func NewTracer(capacity int) *Tracer {
	return &Tracer{Strokes: make([]Stroke, 0, capacity), biMode: BiMode{}}
}

// TracerWithBiMode 对应 Rust Tracer::with_bi_mode
func TracerWithBiMode(capacity int, biMode BiMode) *Tracer {
	return &Tracer{Strokes: make([]Stroke, 0, capacity), biMode: biMode}
}

// TracerWith 对应 Rust Tracer::with
func TracerWith(strokes []Stroke) *Tracer {
	return &Tracer{Strokes: strokes, biMode: BiMode{}}
}

// Update 根据K线及前后关系逐一扫描进行分笔（对应 Rust Tracer::update）
// merged 为 true 表示K线包含
// gap 为 true 表示有缺口
// up 为 true 表示与前K线相比的方向向上
func (t *Tracer) Update(index int, high, low float32, up, merged, gap bool) {
	if index == 0 {
		t.Strokes = append(t.Strokes, NewStroke(index, high, low, up))
		return
	}
	lastStroke := &t.Strokes[len(t.Strokes)-1]

	if merged || up == lastStroke.Up {
		leap := false
		if !merged {
			var prevStroke *Stroke
			if len(t.Strokes) > 2 {
				prevStroke = &t.Strokes[len(t.Strokes)-2]
			}
			if prevStroke != nil {
				// 缺口突破
				leap = (up && low < prevStroke.High && high > prevStroke.High && gap) || // 只保留缺口突破处理
					(!up && high > prevStroke.Low && low < prevStroke.Low && gap)
			}
		}
		ls := &t.Strokes[len(t.Strokes)-1]
		if !merged {
			if leap && t.biMode.Quekou {
				ls.Count = Steps
			} else {
				ls.Count++
			}
		}
		ls.EndIndex = index
		if up && ls.High < high {
			ls.High = high
		} else if !up && ls.Low > low {
			ls.Low = low
		}
	} else {
		leap := (up && !lastStroke.Up && gap && high > lastStroke.High) ||
			(!up && lastStroke.Up && gap && low < lastStroke.Low)
		nHigh, nLow := high, low
		if !up {
			nHigh = lastStroke.High
		}
		if up {
			nLow = lastStroke.Low
		}
		if index == 1 {
			ls := &t.Strokes[len(t.Strokes)-1]
			ls.Low = nLow
			ls.Count++
			ls.EndIndex = index
		} else {
			stroke := NewStroke(index-1, nHigh, nLow, up)
			if leap && t.biMode.Quekou {
				// 缺口反包
				stroke.Count = Steps
			}
			t.Strokes = append(t.Strokes, stroke)
		}
	}

	for len(t.Strokes) > 2 {
		// 对已经生成的不满足条件的笔进行合并处理
		lastStroke := t.Strokes[len(t.Strokes)-1] // 值拷贝：内层循环不会被修改
		formerIndex := len(t.Strokes) - 3
		lastEndIndex := lastStroke.EndIndex
		lastStartIndex := lastStroke.Index
		count := lastStroke.Count
		highV := lastStroke.High
		lowV := lastStroke.Low
		for {
			former := &t.Strokes[formerIndex]
			previous := &t.Strokes[formerIndex+1]
			broken := (up && lastStroke.High >= former.High) ||
				(!up && lastStroke.Low <= former.Low)
			count += former.Count + previous.Count - 2
			if !broken {
				// 是否次高点成笔
				if t.biMode.Cigao && !previous.Done() && !former.Done() {
					fm := &t.Strokes[formerIndex]
					if up {
						fm.High = highV
					} else {
						fm.Low = lowV
					}
					fm.EndIndex = lastEndIndex
					fm.Count = count
					t.Strokes = append(t.Strokes[:formerIndex+1], t.Strokes[formerIndex+3:]...)
				}
				return
			}
			rightInclude := up && previous.Low <= former.Low || !up && previous.High >= former.High
			if !previous.Done() || !former.Done() {
				if rightInclude {
					// former 笔被 previous 笔包含了，将 former+previous 笔合并到 former 前的笔
					if formerIndex > 0 {
						value := previous.Low
						if !up {
							value = previous.High
						}
						formerIndex--
						fm := &t.Strokes[formerIndex]
						count += fm.Count
						if up {
							fm.Low = value
						} else {
							fm.High = value
						}
						fm.EndIndex = lastStartIndex
						fm.Count = count
						t.Strokes = append(t.Strokes[:formerIndex+1], t.Strokes[formerIndex+3:]...)
						break
					}
					t.Strokes = append(t.Strokes[:formerIndex], t.Strokes[formerIndex+2:]...)
					return
				}
				fm := &t.Strokes[formerIndex]
				if up {
					fm.High = highV
				} else {
					fm.Low = lowV
				}
				fm.EndIndex = lastEndIndex
				fm.Count = count
				t.Strokes = t.Strokes[:formerIndex+1]
				break
			}
			if formerIndex > 1 {
				formerIndex -= 2
			} else {
				return
			}
		}
	}
}

// Poles 获取分笔完成后的所有笔极点（对应 Rust Tracer::poles）
//
// 本函数将遍历所有已完成的笔并生成极点。一个笔的起点和终点（如果笔完成）各生成一个极点。
//
// 步骤：
//  1. 从笔序列中跳过未完成的笔，然后取所有已完成的笔。
//  2. 将每个已完成的笔的起点转换为极点（根据笔的方向决定是峰还是谷）。
//  3. 如果最后一笔已完成（即count>=STEPS），则将其终点也作为一个极点添加。
func (t *Tracer) Poles() []Pole {
	// 获取所有已完成的笔（跳过开头的未完成笔，直到遇到第一个完成的笔，然后连续取后续所有完成的笔）
	start := 0
	for start < len(t.Strokes) && !t.Strokes[start].Done() {
		start++
	}
	end := start
	for end < len(t.Strokes) && t.Strokes[end].Done() {
		end++
	}
	validStrokes := t.Strokes[start:end]

	// 初始化结果: 每个笔的起点生成一个极点
	result := make([]Pole, 0, len(validStrokes)+1)
	for i := range validStrokes {
		s := &validStrokes[i]
		result = append(result, NewPole(s.Index, EdgeFrom(s.Up), s.Start(), false))
	}

	// 如果最后一笔已完成，则将其终点作为一个极点加入结果
	if len(validStrokes) > 0 {
		last := &validStrokes[len(validStrokes)-1]
		if last.Count >= Steps {
			result = append(result, NewPole(last.EndIndex, EdgeFrom(!last.Up), last.Stop(), false))
		}
	}
	return result
}
