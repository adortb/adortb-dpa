package audience

import "time"

// LookbackWindow 定义回看窗口策略
type LookbackWindow struct {
	Days          int
	RecencyWeight float64 // 越近权重越高（乘法因子）
}

// DefaultLookback 默认 30 天
var DefaultLookback = LookbackWindow{Days: 30, RecencyWeight: 1.0}

// WeightForAge 根据事件发生时间计算权重衰减
// age 为事件距当前的时间，weight = RecencyWeight * (1 - age/window)
func (w LookbackWindow) WeightForAge(age time.Duration) float64 {
	window := time.Duration(w.Days) * 24 * time.Hour
	if age >= window {
		return 0
	}
	ratio := 1.0 - float64(age)/float64(window)
	return w.RecencyWeight * ratio
}

// Since 返回回看窗口起始时刻
func (w LookbackWindow) Since() time.Time {
	return time.Now().UTC().AddDate(0, 0, -w.Days)
}
