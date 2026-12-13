package signal

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/imvmi/ChanAlert/internal/chanlun"
)

// Input 是一次多级别分析的输入（价格都已复权）。
type Input struct {
	Cfg     chanlun.Config
	Main    []chanlun.Bar   // 主级别K线，最后一根为当前K线
	MainMin int             // 主级别分钟数，日线为 1440
	SubName string          // 次级别名称，如“5分钟”；没有次级别时为空
	Sub     [][]chanlun.Bar // 次级别K线，按数据缺口切成连续段；只含不晚于主级别最后一根的
	SubWarm string          // 次级别数据够预热的时刻（第 MinBars 根次级别K线）
}

// Analysis 是某一时刻主级别的完整状态。
type Analysis struct {
	Bar     string            // 最后一根参与计算的主级别K线
	Partial bool              // 最后一根是否还没走完（盘中预览）
	Result  chanlun.Result    // 走势阶段
	State   map[string]string // 买卖点（或“阶段”）→ 状态
	Desc    map[string]string // 详细说明
	Short   map[string]string // 简短说明（关键价位）
	Engine  *chanlun.Engine   `json:"-"` // 买方向引擎（笔、中枢，图表用）
}

// Analyze 做一次多级别分析。
func Analyze(ctx context.Context, in Input) (*Analysis, error) {
	if len(in.Main) == 0 {
		return nil, fmt.Errorf("没有主级别K线")
	}
	last := in.Main[len(in.Main)-1].Time
	inputs := chanlun.Inputs{}
	var recs [2][]*chanlun.Record
	var thirds [2][]chanlun.Third
	var engines [2]*chanlun.Engine
	var opts [2]trackOptions
	for k, sell := range []bool{false, true} {
		shapes, subs, err := subSignals(ctx, in.Cfg, in.Sub, sell)
		if err != nil {
			return nil, err
		}
		opts[k] = trackOptions{Cfg: in.Cfg, Sell: sell, Main: in.Main, MainMin: in.MainMin, SubName: in.SubName, SubWarm: in.SubWarm, Shapes: shapes, Subs: subs}
	}
	ts, err := trackBoth(ctx, opts)
	if err != nil {
		return nil, err
	}
	for k, sell := range []bool{false, true} {
		r, th, e := ts[k].records, ts[k].thirds.Result(), ts[k].e
		recs[k], thirds[k], engines[k] = r, th, e
		var open *chanlun.Second
		if n := len(e.Bars); n > 0 && e.Bars[n-1].Time == last {
			open = e.ActiveSecond() // 最后一根停牌（零成交）时不算处在窗口内
		}
		if sell {
			inputs.Sell, inputs.SellRecs, inputs.SellThird, inputs.Sell2 = e, r, th, open
		} else {
			inputs.Buy, inputs.BuyRecs, inputs.BuyThird, inputs.Buy2 = e, r, th, open
		}
	}
	a := &Analysis{Bar: last, Result: chanlun.Classify(inputs), State: map[string]string{}, Desc: map[string]string{}, Short: map[string]string{}, Engine: engines[0]}
	names := [2][3]string{{"一买", "二买", "三买"}, {"一卖", "二卖", "三卖"}}
	for k, sell := range []bool{false, true} {
		e := engines[k]
		rs := recs[k]
		for _, x := range rs[max(0, len(rs)-3):] {
			key := names[k][0] + ":" + map[int]string{0: "L0 ", 1: "H0 "}[k] + short(x.L0Date)
			a.State[key] = strings.Trim(strings.TrimPrefix(strings.TrimPrefix(x.Stage, "第一买点"), "第一卖点"), "（）")
			h := x.History[len(x.History)-1]
			a.Desc[key] = fmt.Sprintf("极值 %.3f@%s；%s", x.Extreme, short(x.L0Date), h.Note) + difNote(x.Shape)
			a.Short[key] = map[int]string{0: "低点 ", 1: "高点 "}[k] + TrimNum(x.Extreme)
		}
		sigs := e.Seconds()
		for _, g := range sigs[max(0, len(sigs)-3):] {
			l0, h1, l2 := e.Real(g.L0.Price), e.Real(g.H1.Price), e.Real(g.L2.Price)
			key := names[k][1] + ":" + map[int]string{0: "L2 ", 1: "H2 "}[k] + short(e.Time(g.L2.Bar))
			a.State[key] = secondState(g.State, sell)
			a.Desc[key] = fmt.Sprintf("信号K线 %s", short(g.Opened))
			if k == 0 {
				a.Short[key] = fmt.Sprintf("L0 %s → L2 %s", TrimNum(l0), TrimNum(l2))
			} else {
				a.Short[key] = fmt.Sprintf("H0 %s → H2 %s", TrimNum(l0), TrimNum(l2))
			}
			if g.State == chanlun.SecondActive {
				if k == 0 {
					a.Desc[key] += fmt.Sprintf("，L0 %.3f → H1 %.3f → L2 %.3f", l0, h1, l2)
				} else {
					a.Desc[key] += fmt.Sprintf("，H0 %.3f → L1 %.3f → H2 %.3f", l0, h1, l2)
				}
			}
			a.Desc[key] += difNote(g.Shape)
		}
		ts := thirds[k]
		for _, t := range ts[max(0, len(ts)-2):] {
			key := names[k][2] + ":" + short(t.Date)
			a.State[key] = t.State
			a.Desc[key] = fmt.Sprintf("回抽 %.3f@%s，中枢 [%.3f, %.3f]（%s）", t.Price, short(t.Date), t.ZD, t.ZG, t.Context)
			a.Short[key] = fmt.Sprintf("%s %s，中枢 %s–%s", map[int]string{0: "回抽", 1: "反抽"}[k], TrimNum(t.Price), TrimNum(t.ZD), TrimNum(t.ZG))
		}
	}
	a.State["阶段"] = a.Result.Primary.Phase
	a.Desc["阶段"] = a.Result.Primary.Detail
	return a, nil
}

// secondState 把二买（二卖）的内部状态写成中文。
func secondState(s string, sell bool) string {
	switch s {
	case chanlun.SecondActive:
		return "观察窗口"
	case chanlun.SecondTouchL0:
		return map[bool]string{false: "失效（触及L0）", true: "失效（触及H0）"}[sell]
	case chanlun.SecondBreakL2:
		return map[bool]string{false: "失效（跌破L2）", true: "失效（升破H2）"}[sell]
	case chanlun.SecondClosed:
		return map[bool]string{false: "窗口关闭（上涨笔成立）", true: "窗口关闭（下跌笔成立）"}[sell]
	case chanlun.SecondRevised:
		return "失效（笔结构修正）"
	}
	return s
}

// difNote 显示 DIF 是否底（顶）背离，仅供参考，不参与判定。
func difNote(s *chanlun.Shape) string {
	if s == nil {
		return ""
	}
	return map[bool]string{true: "；DIF 背离：是（仅参考）", false: "；DIF 背离：否（仅参考）"}[s.DifDiverge]
}

// TrimNum 把价格写成简短形式（最多 3 位小数，去掉末尾的 0）。
func TrimNum(f float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", f), "0"), ".")
}

// TrendShort 返回“下跌 · 向上离开中枢（中枢 2814–2839）”这样的简短走势描述。
func TrendShort(r chanlun.Result) string {
	t := strings.SplitN(r.Trend, "（", 2)[0]
	if r.Position != "" {
		t += " · " + r.Position
	}
	if r.CenterHi > 0 {
		t += fmt.Sprintf("（中枢 %s–%s）", TrimNum(r.CenterLo), TrimNum(r.CenterHi))
	}
	return t
}

// PointName 取状态键里的买卖点名称（一买…三卖），不是买卖点时返回空。
func PointName(key string) string {
	name := strings.SplitN(key, ":", 2)[0]
	for _, p := range []string{"一买", "二买", "三买", "一卖", "二卖", "三卖"} {
		if name == p {
			return p
		}
	}
	return ""
}

var keyDateRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}|\d{4}-\d{2}-\d{2}`)

// KeyDate 取状态键里的时间（日期或日期加时分）。
func KeyDate(key string) string { return keyDateRe.FindString(strings.Replace(key, "T", " ", 1)) }

// LatestPoints 返回最近的 n 个买卖点（不分买卖、不论状态），最新的在前。
func LatestPoints(a *Analysis, n int) []string {
	type kv struct{ k, d string }
	var all []kv
	for k := range a.State {
		if PointName(k) != "" {
			all = append(all, kv{k, KeyDate(k)})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].d != all[j].d {
			return all[i].d > all[j].d
		}
		return all[i].k < all[j].k
	})
	var out []string
	for _, x := range all[:min(n, len(all))] {
		out = append(out, x.k)
	}
	return out
}

// Alerting 判断一个状态是否“正在进行”：买卖点处在待定、疑似、确认或观察窗口。
func Alerting(key, v string) bool {
	if key == "阶段" {
		return false
	}
	for _, s := range []string{"待定", "疑似", "确认", "观察窗口"} {
		if strings.Contains(v, s) {
			return true
		}
	}
	return false
}

// SortedKeys 返回按字典序排列的键。
func SortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
