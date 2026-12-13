// Package signal 是多级别判断层：把主级别的买卖点和次级别的信号联立（一买的待定 → 疑似 → 确认 → 成立），
// 把一次分析结果整理成“买卖点 → 状态”表，并与上一次比较生成状态变化事件。
package signal

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/chanlun"
)

// SubShape 是次级别出现的一买形态。
type SubShape struct {
	Detected string  // 识别出它的次级别K线
	L0Time   string  // L0 所在的次级别K线
	L0       float64 // 引擎坐标（卖方向为镜像值）
}

// SubSignal 是次级别出现的二买 / 三买（卖方向为二卖 / 三卖）。Low 为引擎坐标：二买取其 L0，三买取中枢 ZG；
// Ref 为二买的 L0 时刻或三买中枢的起点。
type SubSignal struct {
	Time, Kind, Ref string
	Low             float64
}

// trackOptions 是一买跟踪的参数。
type trackOptions struct {
	Cfg     chanlun.Config
	Sell    bool
	Main    []chanlun.Bar // 主级别K线（已复权），最后一根为当前K线
	MainMin int           // 主级别分钟数，日线为 1440
	SubName string        // 次级别名称，如“5分钟”
	SubWarm string        // 次级别数据够预热的时刻
	Shapes  []SubShape    // 次级别一买形态
	Subs    []SubSignal   // 次级别二买、三买
}

// tracker 逐根回放主级别K线，按 待定 → 疑似 → 确认 → 成立 / 走强 / 失效 跟踪一买（或一卖），
// 同时逐根跟踪三买（三卖）。
//
//   - 待定：主级别出现一买形态（见 chanlun.Shape），L0 刚被确认为笔端点；
//   - 疑似：待定期间，次级别出现一买形态、二买或三买，时间在 L0 之后且价格不低于 L0；
//   - 确认：主级别出现以同一 L0 为起点的二买；
//   - 成立：确认后，二买窗口被 L2 起的向上笔关闭（结构完成，停止跟踪）；
//   - 走强：没有二买，但 L0 之后已走完三笔，且底抬高、顶抬高（L2 > L0、H2 > H1），停止跟踪；
//   - 失效：成立之前最低价触及 L0；L0 不再是笔端点；或三笔走完仍无二买且不满足走强。
//
// 买、卖两个方向逐根同步回放（trackBoth）：每根K线两边的一买、一卖记录更新完后，把两边已确认的
// L0、H0 都设为两个引擎的中枢切断点（Engine.Cuts），再跟踪三买、三卖，这样中枢的分解在两个方向
// 和图表上都是同一种。
func trackBoth(ctx context.Context, opts [2]trackOptions) (out [2]*tracker, err error) {
	for k := range opts {
		out[k] = newTracker(opts[k])
	}
	for i := range opts[0].Main {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		added := [2]bool{}
		for k, t := range out {
			if added[k], err = t.step(opts[k].Main[i]); err != nil {
				return out, err
			}
		}
		cuts := append(out[0].firsts(), out[1].firsts()...)
		for k, t := range out {
			t.e.Cuts = cuts
			if added[k] {
				t.thirds.Step(t.e, t.firsts())
			}
		}
	}
	return out, nil
}

// tracker 是一个方向的逐根跟踪状态。
type tracker struct {
	o       trackOptions
	records []*chanlun.Record
	cur     *chanlun.Record
	seen    map[string]bool
	e       *chanlun.Engine
	thirds  *chanlun.ThirdTracker
	nEvents int
}

func newTracker(o trackOptions) *tracker {
	return &tracker{o: o, seen: map[string]bool{}, e: chanlun.New(o.Cfg, o.Sell), thirds: chanlun.NewThirdTracker(o.Sell)}
}

// firsts 返回已确认、成立或走强（走弱）的一买（一卖）的 L0（H0）K线序号。
func (t *tracker) firsts() []int {
	var idx []int
	for _, r := range t.records {
		if r.Is("确认") || r.Is("成立") || r.Is(chanlun.Strong(r.Sell)) {
			idx = append(idx, r.L0Index)
		}
	}
	return idx
}

// step 加入一根主级别K线并更新一买记录；零成交的K线返回 false。三买由 trackBoth 随后跟踪。
func (t *tracker) step(bar chanlun.Bar) (bool, error) {
	o, e := t.o, t.e
	records, cur, seen := t.records, t.cur, t.seen
	defer func() { t.records, t.cur = records, cur }()
	sell := o.Sell
	lvl := "日线"
	if o.MainMin < 1440 {
		lvl = fmt.Sprintf("%d分钟", o.MainMin)
	}
	low, lows, h, l, ab, bc := "最低", "L0", "H1", "L2", "触及/跌破", "上涨"
	if sell {
		low, lows, h, l, ab, bc = "最高", "H0", "L1", "H2", "触及/突破", "下跌"
	}
	pt := chanlun.Point(sell)
	{
		n := len(e.Bars)
		if err := e.Add(bar); err != nil {
			return false, err
		}
		if len(e.Bars) == n {
			return false, nil // 零成交的K线
		}
		b := e.Bars[len(e.Bars)-1]
		day := b.Time
		close := endStamp(day)
		evs := e.SecondEvents()[t.nEvents:]
		t.nEvents = len(e.SecondEvents())

		if cur != nil && !cur.Ended {
			k := e.FindPivot(false, cur.L0Index, cur.L0)
			p := e.Pivots()
			switch {
			case !chanlun.Lt(cur.L0, b.Low):
				cur.Set(day, "失效", fmt.Sprintf("K线%s %.3f %s %s %.3f", low, e.Real(b.Low), ab, lows, cur.Extreme))
				cur.Ended = true
			case k < 0:
				cur.Set(day, "失效", "笔结构修正："+lows+" 不再是"+lvl+"笔端点")
				cur.Ended = true
			case !cur.Is("确认") && len(p)-1-k >= 3:
				// 三笔走完：L0 之后已确认 H1、L2、H2 三个端点。二买只能在 L2 确认时开窗，走到 H2 仍未开窗，
				// 这个 L0 就不会再有二买。此时若底抬高、顶抬高，是没有标准回抽的直接走强（如 V 型反转）。
				h1, l2, h2 := p[k+1].Price, p[k+2].Price, p[k+3].Price
				if chanlun.Lt(cur.L0, l2) && chanlun.Lt(h1, h2) {
					cur.Set(day, chanlun.StageName(sell, chanlun.Strong(sell)), fmt.Sprintf("%s 之后%s（%s %.3f → %s %.3f），但没有出现标准第二%s点，直接%s，停止跟踪", lows, map[bool]string{false: "底抬高、顶抬高", true: "顶降低、底降低"}[sell], h, e.Real(h1), map[bool]string{false: "H2", true: "L2"}[sell], e.Real(h2), pt, chanlun.Strong(sell)))
				} else {
					cur.Set(day, "失效", fmt.Sprintf("过期：%s 之后已走完三笔，始终未出现同级别第二%s点", lows, pt))
				}
				cur.Ended = true
			}
		}
		if cur != nil && !cur.Ended && cur.Is("待定") {
			for _, m := range o.Shapes {
				if m.Detected > close || !notBefore(m.L0Time, cur.L0Date, o.MainMin) || chanlun.Lt(m.L0, cur.L0) {
					continue
				}
				at, kind := short(m.Detected), "其后回调"
				if chanlun.Eq(m.L0, cur.L0) || m.L0Time[:10] == cur.L0Date && len(cur.L0Date) == 10 {
					kind = "同一" + map[bool]string{false: "低", true: "高"}[sell] + "点"
				}
				if m.Detected <= endStamp(cur.Detected) {
					at = day
				}
				cur.Suspect = kind
				cur.Set(at, chanlun.StageName(sell, "疑似"), fmt.Sprintf("%s第一%s点形态（%s）：%s %.3f@%s，%s识别于 %s", o.SubName, pt, kind, lows, e.Real(m.L0), short(m.L0Time), o.SubName, short(m.Detected)))
				break
			}
		}
		if cur != nil && !cur.Ended && cur.Is("待定") {
			for _, g := range o.Subs {
				if g.Time > close {
					break
				}
				if g.Time <= cur.L0Date || !notBefore(g.Ref, cur.L0Date, o.MainMin) || chanlun.Lt(g.Low, cur.L0) {
					continue
				}
				at := short(g.Time)
				if g.Time <= endStamp(cur.Detected) {
					at = day
				}
				cur.Suspect = "次级别" + g.Kind
				cur.Set(at, chanlun.StageName(sell, "疑似"), fmt.Sprintf("%s出现%s（%s 识别），%s %.3f 之后未再创新%s", o.SubName, g.Kind, short(g.Time), lows, cur.Extreme, map[bool]string{false: "低", true: "高"}[sell]))
				break
			}
		}
		if cur != nil && !cur.Ended && !cur.Is("确认") {
			for _, ev := range evs {
				if s := ev.Signal; ev.Kind == "opened" && e.Time(s.L0.Bar) == cur.L0Date {
					cur.Set(day, chanlun.StageName(sell, "确认"), fmt.Sprintf("第二%s点：%s %.3f@%v，%s %.3f@%v", pt, h, e.Real(s.H1.Price), e.Time(s.H1.Bar), l, e.Real(s.L2.Price), e.Time(s.L2.Bar)))
				}
			}
		}
		if cur != nil && !cur.Ended && cur.Is("确认") {
			for _, ev := range evs {
				if ev.Kind == chanlun.SecondClosed && e.Time(ev.Signal.L0.Bar) == cur.L0Date {
					cur.Set(day, chanlun.StageName(sell, "成立"), fmt.Sprintf("二%s窗口内 %s 起的%s笔已确认，结构完成，停止跟踪", pt, l, bc))
					cur.Ended = true
					break
				}
			}
		}
		if e.Warm() {
			if why, s := e.FirstBuy(); why == "" {
				l0date := e.Time(s.L0.Bar)
				if !seen[l0date] && (cur == nil || cur.Ended) {
					seen[l0date] = true
					cur = &chanlun.Record{Sell: sell, L0: s.L0.Price, Extreme: e.Real(s.L0.Price), L0Index: s.L0.Bar, L0Date: l0date, Detected: day, Shape: s}
					cur.Covered = o.SubWarm != "" && close >= o.SubWarm
					cur.Set(day, chanlun.StageName(sell, "待定"), fmt.Sprintf("%s第一%s点形态：%s %.3f@%s，Q/P 面积比 %.3f", lvl, pt, lows, cur.Extreme, l0date, s.Ratio))
					records = append(records, cur)
				}
			}
		}
	}
	return true, nil
}

// endStamp 把日线日期换成当日 15:00 的时间戳；分钟K线本身就是收盘时刻。
func endStamp(day string) string {
	if len(day) == 10 {
		return day + "T15:00:00"
	}
	return day
}

// notBefore：次级别 L0 时刻不早于主级别 L0。主级别为日线时只比较日期；
// 主级别为分钟K线（标签为收盘时刻）时，次级别 L0 落在主级别 L0 那根K线内或之后即可。
func notBefore(sub, main string, mainMin int) bool {
	if len(main) == 10 {
		return sub[:10] >= main
	}
	return sub > startOfBar(main, mainMin) || sub == main
}

// startOfBar 返回主级别分钟K线的起点。
func startOfBar(stamp string, minutes int) string {
	t, err := time.Parse("2006-01-02T15:04:05", stamp)
	if err != nil {
		return stamp
	}
	return t.Add(-time.Duration(minutes) * time.Minute).Format("2006-01-02T15:04:05")
}

func short(v any) string {
	s := strings.Replace(fmt.Sprint(v), "T", " ", 1)
	if len(s) > 16 {
		s = s[:16]
	}
	return s
}
