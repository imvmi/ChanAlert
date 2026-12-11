package chanlun

import (
	"math"
	"strings"
)

// 三买（卖方向镜像即三卖）的逐根因果跟踪（2026-12-10 按评审修改）：
//   - 中枢与一买、二买用同一套规则（trendCenters：三笔种子 + 成对延伸），只是方向相反：
//     向上离开的中枢由“下、上、下”三笔构成，延伸看下跌笔是否还和 [ZD, ZG] 重叠。
//   - 中枢之后：上涨离开笔 + 下跌回抽笔，两者的端点都高于 ZG（回抽笔不和中枢重叠，中枢因此结束）。
//   - 每根K线更新状态：触及 ZG → 失效；突破离开笔高点 → 确认；回抽后的上涨笔走完 → 窗口关闭；
//     笔结构修正使这组中枢/离开/回抽不再存在 → 撤销（结构修正）。已报过的三买不会静默消失。

type thirdCand struct {
	key         string
	c           Center
	ci          int // 中枢序号
	leave, back Stroke
	closed      bool // 回抽之后的上涨笔已经走完
	centerStart int  // 中枢起点 K 线索引
}

func thirdCands(e *Engine) ([]thirdCand, []Center, []Stroke) {
	ss := e.Strokes()
	cs := trendCenters(ss, false, e.Cfg.CenterMaxStrokes)
	out := []thirdCand{}
	for k, c := range cs {
		i := c.Last + 1
		if i+1 >= len(ss) || !ss[i].Up() || ss[i+1].Up() {
			continue
		}
		leave, back := ss[i], ss[i+1]
		if !Lt(c.ZG, leave.B.Price) || !Lt(c.ZG, back.B.Price) {
			continue
		}
		key := e.Bars[ss[c.First].A.Bar].Time + "|" + e.Bars[back.B.Bar].Time
		out = append(out, thirdCand{key: key, c: c, ci: k, leave: leave, back: back, closed: i+2 < len(ss), centerStart: ss[c.First].A.Bar})
	}
	return out, cs, ss
}

type ThirdTracker struct {
	sell   bool
	seen   map[string]bool
	list   []*Third
	active map[string]*thirdState
}

type thirdState struct {
	t         *Third
	zg, leave float64 // 引擎坐标
	confirmed bool
}

func NewThirdTracker(sell bool) *ThirdTracker {
	return &ThirdTracker{sell: sell, seen: map[string]bool{}, active: map[string]*thirdState{}}
}

// step 在每根主周期K线之后调用；firstIdx 为截至此刻已确认/成立/走强的一买 L0 索引。
func (tr *ThirdTracker) Step(e *Engine, firstIdx []int) {
	if len(e.Bars) == 0 {
		return
	}
	bar := e.Bars[len(e.Bars)-1]
	cands, cs, ss := thirdCands(e)
	now := map[string]thirdCand{}
	for _, c := range cands {
		now[c.key] = c
	}
	sideName := map[bool]string{false: "上涨", true: "下跌"}[tr.sell]
	zgName := map[bool]string{false: "ZG", true: "ZD"}[tr.sell]
	brk := map[bool]string{false: "突破", true: "跌破"}[tr.sell]
	for key, st := range tr.active {
		c, ok := now[key]
		switch {
		case !ok:
			st.t.State = "撤销（结构修正）"
			if !st.confirmed {
				st.t.State = "撤销（结构修正·未" + brk + "）" // 未确认过，只记录不推送；避免用“确认”二字以免被当作活跃状态（用户 2026-12-10 决定）
			}
		case !Lt(st.zg, bar.Low):
			st.t.State = "失效（回到中枢 " + zgName + "）"
		default:
			if !st.confirmed && Lt(st.leave, bar.High) {
				st.confirmed = true
				st.t.State = "确认（" + brk + "离开段" + map[bool]string{false: "高点", true: "低点"}[tr.sell] + "）"
			}
			if !c.closed {
				continue
			}
			if st.confirmed {
				st.t.State = "窗口关闭（已" + brk + "并走出" + sideName + "笔）"
			} else {
				st.t.State = "窗口关闭（走出" + sideName + "笔，未" + brk + "离开段）"
			}
		}
		st.t.Ended = true
		delete(tr.active, key)
	}
	for _, c := range cands {
		if tr.seen[c.key] {
			continue
		}
		tr.seen[c.key] = true
		if c.closed {
			continue // 结构修正后才露出来的旧三买，窗口早已结束，不补报
		}
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, b := range e.Bars[c.back.B.Bar+1:] {
			lo, hi = math.Min(lo, b.Low), math.Max(hi, b.High)
		}
		if !Lt(c.c.ZG, lo) {
			continue // 识别时已回到中枢
		}
		day := func(i int) string { return e.Bars[i].Time }
		t := &Third{Sell: tr.sell, Date: day(c.back.B.Bar), Confirm: day(c.back.B.Confirmed), Detected: bar.Time,
			Price: price(tr.sell, c.back.B.Price), ZD: price(tr.sell, c.c.ZD), ZG: price(tr.sell, c.c.ZG),
			CenterFrom: day(ss[c.c.First].A.Bar), CenterTo: day(ss[c.c.Last].B.Bar), Leave: price(tr.sell, c.leave.B.Price), State: "观察窗口"}
		if tr.sell {
			t.ZD, t.ZG = t.ZG, t.ZD
		}
		t.Context = "前面没有已确认的第一" + point(tr.sell) + "点"
		best := -1
		for _, x := range firstIdx {
			if x <= c.centerStart && x > best {
				best = x
			}
		}
		if best >= 0 {
			t.Context = "第一" + point(tr.sell) + "点后首个中枢"
			for _, o := range cs[:c.ci] {
				if ss[o.First].A.Bar >= best {
					t.Context = "第一" + point(tr.sell) + "点后非首个中枢"
					break
				}
			}
		}
		t.zgEng = c.c.ZG
		st := &thirdState{t: t, zg: c.c.ZG, leave: c.leave.B.Price}
		if Lt(st.leave, hi) {
			st.confirmed = true
			t.State = "确认（" + brk + "离开段" + map[bool]string{false: "高点", true: "低点"}[tr.sell] + "）"
		}
		tr.list = append(tr.list, t)
		tr.active[c.key] = st
	}
}

func (tr *ThirdTracker) Result() []Third {
	out := make([]Third, 0, len(tr.list))
	for _, t := range tr.list {
		out = append(out, *t)
	}
	return out
}

// ThirdActive 判断三买状态是否仍在窗口内（观察窗口或已确认）。
func ThirdActive(state string) bool {
	return state == "观察窗口" || strings.HasPrefix(state, "确认")
}

// Count 返回已识别的三买个数；New(n) 返回第 n 个及之后新识别的三买。
func (tr *ThirdTracker) Count() int           { return len(tr.list) }
func (tr *ThirdTracker) Since(n int) []*Third { return tr.list[n:] }

// ZGEngine 返回三买中枢 ZG 的引擎坐标（卖方向为镜像值）。
func (t Third) ZGEngine() float64 { return t.zgEng }
