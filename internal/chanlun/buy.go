package chanlun

import "math"

// Shape 是一买形态的证据（引擎坐标）。
//
// 一买（下跌趋势背驰）：中枢用 Centers 的同一套规则（与图表一致）；
//   - 最后一笔 Q 是向下笔，终点 L0 是 Q 区间的最低点；Q 的起点是 Q 区间的最高点（允许 QStartTolerance 的误差）；
//   - Q 之前紧挨着一个中枢 Z2，再往前还有一个与它分离、位置更高的中枢 Z1（至少两个依次降低的中枢，即下跌趋势）；
//   - 进入 Z2 的那一笔 P 从 Z2 上方进入，Q 跌破 Z2 的 ZD，且 L0 创出这段下跌走势的新低；
//   - 背驰：Q 的 MACD 绿柱面积小于进入段 b 的面积（b 的取法见 Config.Divergence）。
type Shape struct {
	QStart     Pivot   `json:"q_start"`
	L0         Pivot   `json:"l0"`
	P, Q       Stroke  `json:"-"`
	AreaStart  int     `json:"-"` // 计算 Q 面积的起点
	BStart     int     `json:"b_start"`
	BEnd       int     `json:"b_end"`
	AreaB      float64 `json:"area_b"`
	AreaQ      float64 `json:"area_q"`
	Ratio      float64 `json:"area_ratio"`
	PriorLow   float64 `json:"prior_low"`
	Centers    int     `json:"trend_centers"`
	Z1, Z2     Center  `json:"-"`
	DifB, DifC float64 `json:"-"`
	DifDiverge bool    `json:"dif_divergence"` // c 段 DIF 最低值高于 b 段（仅供参考，不参与判断）
}

// shapeAt 判断以 pivots[l0] 为终点的 Q 笔是否构成一买形态，pivots[l0] 之后的K线不参与。
// 返回不满足的原因（空表示满足）。
func (e *Engine) shapeAt(pivots []Pivot) (string, *Shape) {
	n := len(pivots)
	if n < 2 || pivots[n-1].Top {
		return "最后一个端点不是底", nil
	}
	start, l0 := pivots[n-2], pivots[n-1]
	lo, hi := barRange(e.Bars[start.Bar : l0.Bar+1])
	if !Eq(l0.Price, lo) {
		return "L0 不是 Q 区间最低点", nil
	}
	if Lt(start.Price+math.Abs(start.Price)*e.Cfg.QStartTolerance, hi) {
		return "Q 起点不是 Q 区间最高点", nil
	}
	ss := strokesOf(pivots)
	q := ss[len(ss)-1]
	before := ss[:len(ss)-1]
	// 与图表同一套中枢规则；Q 不进入中枢，只用来判断它前面那一笔是否被拉回核心。
	cs := cutCenters(ss, e.Cuts, len(before), e.Cfg.CenterMaxStrokes)
	if len(cs) == 0 || cs[len(cs)-1].Last != len(before)-1 {
		return "Q 前面没有紧挨着的中枢", nil
	}
	chain := downChain(cs)
	// 进入中枢的向下笔：中枢前一笔；若那一笔向上，则中枢第一笔就是从上方下来的笔
	// （第54课把 g0d1 算进 [d1, g1] 中枢的分法），它就是进入笔。
	enter := func(c Center) (Stroke, bool) {
		if c.First > 0 && !before[c.First-1].Up() {
			return before[c.First-1], true
		}
		return before[c.First], !before[c.First].Up()
	}
	if len(chain) > 0 {
		if _, ok := enter(chain[0]); !ok {
			chain = chain[1:]
		}
	}
	if len(chain) < 2 {
		return "没有两个依次降低的分离中枢", nil
	}
	z1, z2 := chain[len(chain)-2], chain[len(chain)-1]
	p, down := enter(z2)
	if !down || q.Up() {
		return "P、Q 不都是向下笔", nil
	}
	if !Lt(z2.ZG, p.A.Price) {
		return "P 不是从中枢上方进入", nil
	}
	if !Lt(l0.Price, z2.ZD) {
		return "Q 没有跌破中枢", nil
	}
	first, _ := enter(chain[0]) // 下跌趋势从第一个中枢的进入笔的起点开始
	trendStart := first.A.Bar
	prior, _ := barRange(e.Bars[trendStart:q.A.Bar])
	if !Lt(l0.Price, prior) {
		return "L0 不是下跌走势新低", nil
	}
	s := &Shape{QStart: start, L0: l0, P: p, Q: q, AreaStart: start.Bar, PriorLow: prior, Centers: len(chain), Z1: z1, Z2: z2}
	e.divergence(s, before)
	if s.AreaB <= 0 {
		return "进入段没有绿柱面积", s
	}
	s.Ratio = s.AreaQ / s.AreaB
	if !Lt(s.AreaQ, s.AreaB) {
		return "Q 面积不小于进入段，没有背驰", s
	}
	return "", s
}

func (e *Engine) divergence(s *Shape, before []Stroke) {
	s.BStart, s.BEnd = s.P.A.Bar, s.P.B.Bar
	if e.Cfg.Divergence == "maxpen" {
		best := e.Area(s.BStart, s.BEnd)
		for _, x := range before[min(s.Z1.Last+1, len(before)):] {
			if x.B.Bar > s.P.B.Bar {
				break
			}
			if a := e.Area(x.A.Bar, x.B.Bar); !x.Up() && a > best {
				best, s.BStart, s.BEnd = a, x.A.Bar, x.B.Bar
			}
		}
	}
	s.AreaB, s.AreaQ = e.Area(s.BStart, s.BEnd), e.Area(s.AreaStart, s.Q.B.Bar)
	s.DifB, s.DifC = math.Inf(1), math.Inf(1)
	for i := s.BStart; i <= s.BEnd; i++ {
		s.DifB = math.Min(s.DifB, e.Dif[i])
	}
	for i := s.AreaStart; i <= s.Q.B.Bar; i++ {
		s.DifC = math.Min(s.DifC, e.Dif[i])
	}
	s.DifDiverge = Lt(s.DifB, s.DifC)
}

// FirstBuy 判断当前是否处在一买形态：最后一个端点是 L0，且其后的K线都没有再触及 L0。
func (e *Engine) FirstBuy() (string, *Shape) {
	p := e.pens.pivots
	if len(p) == 0 || p[len(p)-1].Top {
		return "最后一个端点不是底", nil
	}
	l0 := p[len(p)-1]
	if l0.Bar+1 < len(e.Bars) {
		if lo, _ := barRange(e.Bars[l0.Bar+1:]); !Lt(l0.Price, lo) {
			return "L0 之后又触及 L0", nil
		}
	}
	return e.shapeAt(p)
}
