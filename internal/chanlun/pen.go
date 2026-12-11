package chanlun

import "math"

// Pivot 是笔的端点（顶分型或底分型）。
type Pivot struct {
	Top       bool    `json:"top"`
	Price     float64 `json:"price"`
	Bar       int     `json:"bar"`       // 极值所在的原始K线序号
	Merged    int     `json:"merged"`    // 所在的包含处理后K线序号
	Confirmed int     `json:"confirmed"` // 分型被确认时的K线序号（右侧K线）
}

// Stroke 是一笔，A 为起点、B 为终点。
type Stroke struct{ A, B Pivot }

func (s Stroke) Up() bool      { return !s.A.Top }
func (s Stroke) Low() float64  { return math.Min(s.A.Price, s.B.Price) }
func (s Stroke) High() float64 { return math.Max(s.A.Price, s.B.Price) }
func strokesOf(p []Pivot) []Stroke {
	out := make([]Stroke, 0, max(0, len(p)-1))
	for i := 1; i < len(p); i++ {
		out = append(out, Stroke{p[i-1], p[i]})
	}
	return out
}

// merged 是包含处理后的一根K线。
type merged struct {
	high, low       float64
	highBar, lowBar int // 高点、低点所在的原始K线
	endBar          int // 合并进来的最后一根原始K线
}

// pens 逐根维护包含处理后的K线和笔端点。
//
// 笔的规则：
//   - 包含处理：方向向上取高高，向下取低低；第一根之前没有方向，后一根直接替换前一根。
//   - 分型：中间一根的高点、低点都高于（低于）左右两根，为顶（底）分型。
//   - 成笔：相邻顶底之间（按包含处理后的K线）相隔至少 4 根，即顶底不共用K线且中间至少有一根独立K线；
//     并且顶是这一段的最高点、底是最低点，顶高于底。
//   - 同类分型：更高的顶（更低的底）替换前一个端点。
//   - 若新的顶不低于上一个顶，而两者之间已经跌破了再前面的底，说明上一组顶底不再成立，
//     把它们一起删掉，再与更早的端点比较（底分型镜像）。
//
// 最后一根包含处理后的K线在下一根独立K线出现之前都可能继续合并，所以由它确认的分型是暂定的：
// 合并发生时撤销那次分型对端点的改动，再用合并后的K线重新判断。
type pens struct {
	bars   []merged
	dir    int // 1 向上，-1 向下，0 尚无方向
	pivots []Pivot
	last   *Pivot // 本根K线确认的分型（没有则为 nil）
	undo   *pivotUndo
}

// pivotUndo 记录一次分型对端点表的改动：先删掉末尾若干个端点，再替换或追加一个。
type pivotUndo struct {
	removed  []Pivot // 被删掉的端点（原顺序）
	replaced *Pivot  // 被替换的端点原值
	appended bool
}

func (p *pens) rollback() {
	u := p.undo
	p.undo = nil
	if u == nil {
		return
	}
	if u.appended {
		p.pivots = p.pivots[:len(p.pivots)-1]
	}
	if u.replaced != nil {
		p.pivots[len(p.pivots)-1] = *u.replaced
	}
	p.pivots = append(p.pivots, u.removed...)
}

func (p *pens) extrema(a, b int) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, m := range p.bars[a : b+1] {
		lo, hi = math.Min(lo, m.low), math.Max(hi, m.high)
	}
	return
}

// higher 报告分型 v 是否不弱于 w（顶不低于、底不高于）。
func higher(v, w Pivot) bool {
	if v.Top {
		return !Lt(v.Price, w.Price)
	}
	return !Lt(w.Price, v.Price)
}

func (p *pens) apply(v Pivot) {
	u := &pivotUndo{}
	p.undo = u
	for n := len(p.pivots); n >= 2 && v.Top == p.pivots[n-1].Top; n = len(p.pivots) {
		last, prev := p.pivots[n-1], p.pivots[n-2]
		lo, hi := p.extrema(prev.Merged, v.Merged)
		broken := Lt(prev.Price, hi) // prev 是顶：其后出现了更高的价格
		if !prev.Top {
			broken = Lt(lo, prev.Price)
		}
		if !higher(v, last) || !broken {
			break
		}
		u.removed = append(append([]Pivot{}, p.pivots[n-2:]...), u.removed...)
		p.pivots = p.pivots[:n-2]
	}
	n := len(p.pivots)
	if n == 0 {
		p.pivots, u.appended = append(p.pivots, v), true
		return
	}
	last := p.pivots[n-1]
	if v.Top == last.Top {
		if higher(v, last) {
			u.replaced = &last
			p.pivots[n-1] = v
		}
		return
	}
	if v.Merged-last.Merged < 4 {
		return
	}
	top, bottom := v, last
	if !v.Top {
		top, bottom = last, v
	}
	lo, hi := p.extrema(last.Merged, v.Merged)
	if Lt(bottom.Price, top.Price) && Eq(top.Price, hi) && Eq(bottom.Price, lo) {
		p.pivots, u.appended = append(p.pivots, v), true
	}
}

// add 处理第 i 根原始K线。
func (p *pens) add(b Bar, i int) {
	p.last = nil
	m := merged{b.High, b.Low, i, i, i}
	n := len(p.bars)
	if n == 0 {
		p.bars = append(p.bars, m)
		return
	}
	prev := p.bars[n-1]
	inside := !Lt(prev.high, m.high) && !Lt(m.low, prev.low)
	outside := !Lt(m.high, prev.high) && !Lt(prev.low, m.low)
	if inside || outside {
		p.rollback()
		if p.dir == 0 {
			p.bars[n-1] = m
			return
		}
		// 向上取高高、向下取低低；价格相同时极值位置记到新的这根
		takeHigh, takeLow := !Lt(m.high, prev.high), !Lt(m.low, prev.low)
		if p.dir < 0 {
			takeHigh, takeLow = !Lt(prev.high, m.high), !Lt(prev.low, m.low)
		}
		if takeHigh {
			prev.high, prev.highBar = m.high, i
		}
		if takeLow {
			prev.low, prev.lowBar = m.low, i
		}
		prev.endBar = i
		p.bars[n-1] = prev
	} else {
		p.undo = nil
		p.dir = -1
		if Lt(prev.high, m.high) {
			p.dir = 1
		}
		p.bars = append(p.bars, m)
	}
	n = len(p.bars)
	if n < 3 {
		return
	}
	a, c, d := p.bars[n-3], p.bars[n-2], p.bars[n-1]
	var v Pivot
	switch {
	case Lt(math.Max(a.high, d.high), c.high) && Lt(math.Max(a.low, d.low), c.low):
		v = Pivot{Top: true, Price: c.high, Bar: c.highBar, Merged: n - 2, Confirmed: i}
	case Lt(c.low, math.Min(a.low, d.low)) && Lt(c.high, math.Min(a.high, d.high)):
		v = Pivot{Price: c.low, Bar: c.lowBar, Merged: n - 2, Confirmed: i}
	default:
		return
	}
	p.last = &v
	p.apply(v)
}
