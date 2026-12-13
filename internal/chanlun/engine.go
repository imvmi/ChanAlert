package chanlun

import (
	"errors"
	"math"
	"slices"
)

// Config 是买卖点规则的可调参数。
type Config struct {
	// MinBars：至少有这么多根有效K线后才开始判断买卖点（之前只计算结构）。
	MinBars int
	// QStartTolerance：一买的 Q 笔起点应是 Q 区间的最高价，允许区间最高价超出笔顶不超过这个比例。
	QStartTolerance float64
	// Divergence 是背驰比较时进入段 b 的取法；离开段 c 总是 Q 这一笔。
	//   "maxpen"：在前一个中枢结束到 P 结束之间的下跌笔里，取 MACD 绿柱面积最大的一笔；
	//   "pen"：只取进入最后中枢的那一笔 P。
	Divergence string
	// CenterMaxStrokes > 0 时中枢最多延伸到这么多笔，再往后视为升级、另起中枢；0 为不限。
	CenterMaxStrokes int
}

// DefaultConfig 是 ChanAlert 当前使用的规则。
func DefaultConfig() Config {
	return Config{MinBars: 120, QStartTolerance: 0.001, Divergence: "maxpen"}
}

// Engine 逐根处理一个方向的K线。Sell 为 true 时内部价格取负（镜像），
// 卖点按买点的规则计算；导出的价格都是引擎坐标，用 Real 换回真实价格。
type Engine struct {
	Cfg  Config
	Sell bool
	Bars []Bar // 引擎坐标的K线（零成交的K线已跳过）
	Dif  []float64

	hist            []float64
	green           []float64 // MACD 绿柱（负柱）面积前缀和，green[i+1] 为前 i 根之和
	fast, slow, dea float64
	pens            pens

	// Cuts 是已确认的一买 L0、一卖 H0 所在的K线序号（两个方向的并集，由跟踪层逐根设置）。
	// 中枢不跨过这些点：走势在第一类买卖点结束，之后是新的走势（第60课把中枢截止在背驰低点）。
	Cuts []int

	second secondState
}

// New 创建一个方向的引擎。
func New(cfg Config, sell bool) *Engine {
	return &Engine{Cfg: cfg, Sell: sell, green: []float64{0}, second: newSecondState()}
}

// Real 把引擎坐标的价格换回真实价格。
func (e *Engine) Real(v float64) float64 {
	if e.Sell {
		return -v
	}
	return v
}

// Pivots 返回当前的笔端点（引擎坐标）。
func (e *Engine) Pivots() []Pivot { return e.pens.pivots }

// Strokes 返回当前的笔。
func (e *Engine) Strokes() []Stroke { return strokesOf(e.pens.pivots) }

// LastFractal 返回本根K线确认的分型（没有则为 nil）。
func (e *Engine) LastFractal() *Pivot { return e.pens.last }

// Time 返回第 i 根K线的标签。
func (e *Engine) Time(i int) string { return e.Bars[i].Time }

// Area 是第 a 根之后到第 b 根（含）的 MACD 绿柱面积（买方向即负柱；卖方向镜像后为红柱）。
func (e *Engine) Area(a, b int) float64 { return math.Max(0, e.green[b+1]-e.green[a+1]) }

// Warm 报告是否已有足够的K线判断买卖点。
func (e *Engine) Warm() bool { return len(e.Bars) >= e.Cfg.MinBars }

// FindPivot 返回位于第 bar 根、价格为 price 的端点在端点表中的位置，-1 表示不存在。
func (e *Engine) FindPivot(top bool, bar int, price float64) int {
	p := e.pens.pivots
	for k := len(p) - 1; k >= 0; k-- {
		if p[k].Top == top && p[k].Bar == bar && Eq(p[k].Price, price) {
			return k
		}
	}
	return -1
}

// Add 加入一根K线（真实价格）。零成交的K线跳过；时间必须严格递增。
func (e *Engine) Add(b Bar) error {
	n := len(e.Bars)
	if n > 0 {
		last := e.Bars[n-1].Time
		if b.Time <= last {
			return errors.New("K线时间没有递增：" + b.Time)
		}
	}
	if err := b.Check(); err != nil {
		return errors.New(b.Time + " " + err.Error())
	}
	if b.Volume == 0 {
		return nil
	}
	if e.Sell {
		b = b.mirror()
	}
	e.Bars = append(e.Bars, b)
	e.macd(b.Close, n)
	e.pens.add(b, n)
	e.second.step(e)
	return nil
}

// macd：EMA12、EMA26 以第一根收盘价起算，DEA 为 DIF 的 EMA9，柱 = 2 × (DIF − DEA)。
// 显式的 float64 转换避免编译器把乘加合并成一次舍入（不同平台结果才会一致）。
func (e *Engine) macd(close float64, n int) {
	if n == 0 {
		e.fast, e.slow = close, close
	} else {
		e.fast += float64((2.0 / 13) * (close - e.fast))
		e.slow += float64((2.0 / 27) * (close - e.slow))
	}
	dif := e.fast - e.slow
	e.dea += float64((2.0 / 10) * (dif - e.dea))
	h := 2 * (dif - e.dea)
	e.Dif = append(e.Dif, dif)
	e.hist = append(e.hist, h)
	e.green = append(e.green, e.green[n]+math.Max(-h, 0))
}

// tail4 是最后 4 个端点的位置和价格，变化时才需要重新判断买点。
type tail4 []Pivot

func (e *Engine) tail() tail4 {
	p := e.pens.pivots
	return slices.Clone(p[max(0, len(p)-4):])
}

func (a tail4) same(b tail4) bool {
	return slices.EqualFunc(a, b, func(x, y Pivot) bool {
		return x.Top == y.Top && x.Bar == y.Bar && x.Price == y.Price && x.Merged == y.Merged
	})
}
