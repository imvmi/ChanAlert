package chanlun

// 二买：一买形态（L0）之后，第一次向上笔到 H1，再回调到 L2，L2 高于 L0。
// 在 L2 的底分型确认、构成 L0→H1→L2 这三个端点时开出观察窗口，要求：
//   - L0 → Q 满足一买形态（见 Shape），且 L0 之前没有被跌破过（被跌破过的 L0 不再开窗）；
//   - H1 之后的K线都没有触及 L0，L2 是 H1 之后的最低点，也没有超过 H1。
//
// 窗口打开后逐根检查：
//   - 最低价触及 L0：失效，这个 L0 以后也不再开窗；
//   - 最低价跌破 L2：失效；
//   - 从 L2 起的向上笔确认（L2 之后出现顶端点）：窗口关闭，结构完成；
//   - 笔结构修正使 L0、H1、L2 不再是最后三个端点：失效（结构修正）。
// 同一组 L0、H1 只开一次窗口；窗口关闭或 L0 被触及后，同组不再开窗。

// Second 是一个二买信号（引擎坐标）。
type Second struct {
	ID     string  `json:"id"`    // 组 + L2 时间
	Group  string  `json:"group"` // L0 时间 + H1 时间
	L0     Pivot   `json:"l0"`
	H1     Pivot   `json:"h1"`
	L2     Pivot   `json:"l2"`
	Opened string  `json:"opened"` // 开窗的K线
	Close  float64 `json:"close"`  // 开窗K线的收盘价
	State  string  `json:"state"`  // 见 SecondStates
	Ended  string  `json:"ended"`  // 结束的K线
	UpTop  *Pivot  `json:"up_top,omitempty"`
	Shape  *Shape  `json:"shape"`
}

// 二买状态。
const (
	SecondActive  = "active"
	SecondTouchL0 = "invalid_l0"
	SecondBreakL2 = "invalid_l2"
	SecondClosed  = "closed"
	SecondRevised = "revised"
)

// SecondEvent 是二买的一次开窗或结束。
type SecondEvent struct {
	Time   string  `json:"time"`
	Kind   string  `json:"kind"` // opened 或结束状态
	Signal *Second `json:"-"`
}

type secondState struct {
	signals []*Second
	events  []SecondEvent
	active  *Second
	ids     map[string]bool
	closed  map[string]bool // 组已结束
	broken  map[int]bool    // 被触及过的 L0
	tail    tail4
	hasTail bool
}

func newSecondState() secondState {
	return secondState{ids: map[string]bool{}, closed: map[string]bool{}, broken: map[int]bool{}}
}

// Seconds 返回全部二买信号（含已结束的），按开窗顺序。
func (e *Engine) Seconds() []*Second { return e.second.signals }

// SecondEvents 返回全部二买事件。
func (e *Engine) SecondEvents() []SecondEvent { return e.second.events }

// ActiveSecond 返回当前处于观察窗口的二买（没有则为 nil）。
func (e *Engine) ActiveSecond() *Second { return e.second.active }

func (st *secondState) end(e *Engine, state string) {
	s := st.active
	s.State, s.Ended = state, e.Bars[len(e.Bars)-1].Time
	st.events = append(st.events, SecondEvent{Time: s.Ended, Kind: state, Signal: s})
	st.active = nil
}

// upTop：最后两个端点是 L2 和其后的顶，即从 L2 起的向上笔已确认。
func upTop(e *Engine, s *Second) *Pivot {
	p := e.pens.pivots
	n := len(p)
	if n < 2 {
		return nil
	}
	if b, t := p[n-2], p[n-1]; !b.Top && b.Bar == s.L2.Bar && Eq(b.Price, s.L2.Price) && t.Top {
		return &t
	}
	return nil
}

func (st *secondState) step(e *Engine) {
	b := e.Bars[len(e.Bars)-1]
	if s := st.active; s != nil {
		switch {
		case !Lt(s.L0.Price, b.Low):
			st.broken[s.L0.Bar], st.closed[s.Group] = true, true
			st.end(e, SecondTouchL0)
		case Lt(b.Low, s.L2.Price):
			st.end(e, SecondBreakL2)
		default:
			if t := upTop(e, s); t != nil {
				s.UpTop = t
				st.closed[s.Group] = true
				st.end(e, SecondClosed)
			}
		}
	}
	if n := len(st.signals); n > 0 && upTop(e, st.signals[n-1]) != nil {
		st.closed[st.signals[n-1].Group] = true
	}
	if !e.Warm() {
		return
	}
	t := e.tail()
	if st.hasTail && t.same(st.tail) {
		return
	}
	st.tail, st.hasTail = t, true
	p := e.pens.pivots
	k := len(p)
	if s := st.active; s != nil && (k < 3 || p[k-3].Bar != s.L0.Bar || p[k-2].Bar != s.H1.Bar || p[k-1].Bar != s.L2.Bar) {
		st.end(e, SecondRevised)
	}
	s := st.candidate(e)
	if s == nil || st.closed[s.Group] || st.ids[s.ID] {
		return
	}
	s.Opened, s.Close, s.State = b.Time, b.Close, SecondActive
	st.ids[s.ID] = true
	st.signals = append(st.signals, s)
	st.events = append(st.events, SecondEvent{Time: b.Time, Kind: "opened", Signal: s})
	st.active = s
}

func (st *secondState) candidate(e *Engine) *Second {
	p := e.pens.pivots
	n := len(p)
	if n < 4 || p[n-1].Top {
		return nil
	}
	l0, h1, l2 := p[n-3], p[n-2], p[n-1]
	if !Lt(l0.Price, l2.Price) || st.broken[l0.Bar] {
		return nil
	}
	lo, hi := barRange(e.Bars[h1.Bar:])
	if !Lt(l0.Price, lo) || !Eq(l2.Price, lo) || Lt(h1.Price, hi) {
		return nil
	}
	if why, sh := e.shapeAt(p[:n-2]); why != "" {
		return nil
	} else {
		group := e.Bars[l0.Bar].Time + "|" + e.Bars[h1.Bar].Time
		return &Second{ID: group + "|" + e.Bars[l2.Bar].Time, Group: group, L0: l0, H1: h1, L2: l2, Shape: sh}
	}
}
