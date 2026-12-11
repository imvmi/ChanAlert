// Package chanlun 是单级别的缠论结构计算：K线包含处理、分型、笔、中枢、MACD 面积背驰，
// 以及在此之上的一买、二买、三买（卖点用价格镜像得到）和走势阶段。
//
// 这一层是纯计算：不联网、不读数据库、不看系统时钟，只按时间顺序接收K线。
// 每来一根K线只使用它和它之前的数据，所以逐根回放与实时计算的结果一致。
package chanlun

import (
	"errors"
	"math"
)

// Bar 是一根K线。Time 是K线标签：日线为 2006-01-02，分钟线为收盘时刻 2006-01-02T15:04:05，
// 标签按字符串比较必须严格递增。
type Bar struct {
	Time   string  `json:"time"`
	Open   float64 `json:"open"`
	High   float64 `json:"high"`
	Low    float64 `json:"low"`
	Close  float64 `json:"close"`
	Volume float64 `json:"volume"`
}

// Eq、Lt 是带相对误差的价格比较，避免浮点舍入把相等的价格判成大小不同。
func Eq(a, b float64) bool { return math.Abs(a-b) <= 1e-10*math.Max(math.Abs(a), math.Abs(b)) }
func Lt(a, b float64) bool { return a < b && !Eq(a, b) }

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// Check 校验一根K线的价格和成交量。
func (b Bar) Check() error {
	for _, v := range []float64{b.Open, b.High, b.Low, b.Close} {
		if !finite(v) || v <= 0 {
			return errors.New("价格必须是正数")
		}
	}
	if Lt(math.Min(b.Open, b.Close), b.Low) || Lt(b.High, math.Max(b.Open, b.Close)) {
		return errors.New("开高低收不一致")
	}
	if !finite(b.Volume) || b.Volume < 0 {
		return errors.New("成交量无效")
	}
	return nil
}

// mirror 把价格取负：卖点在镜像后的价格上按买点规则计算，高低互换。
func (b Bar) mirror() Bar {
	b.Open, b.High, b.Low, b.Close = -b.Open, -b.Low, -b.High, -b.Close
	return b
}

func barRange(bars []Bar) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, b := range bars {
		lo, hi = math.Min(lo, b.Low), math.Max(hi, b.High)
	}
	return
}
