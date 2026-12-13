package chanlun

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Third 是一次三买（卖方向镜像后即三卖）。
type Third struct {
	Sell       bool    `json:"sell"`
	Date       string  `json:"date"`         // 回抽低点（三卖为反弹高点）日期
	Confirm    string  `json:"confirm_date"` // 底分型确认日
	Price      float64 `json:"price"`
	ZD         float64 `json:"zd"`
	ZG         float64 `json:"zg"`
	CenterFrom string  `json:"center_from"`
	CenterTo   string  `json:"center_to"`
	Leave      float64 `json:"leave_extreme"`
	Context    string  `json:"context"`  // 一买后首个中枢 / 非首个中枢 / 前面没有已确认的一买
	State      string  `json:"state"`    // 观察窗口 / 确认 / 失效 / 窗口关闭 / 撤销（结构修正）
	Detected   string  `json:"detected"` // 识别出的K线
	Ended      bool    `json:"ended"`
	zgEng      float64 // 引擎坐标的 ZG（卖方向为镜像值）
}

// View 是从某一方向（买方向即真实价格；卖方向为镜像）看到的结构状态。
type View struct {
	Piv       []Pivot // 线段端点
	Centers   []Center
	Trend     string // up / down / range / none（引擎坐标系）
	TrendN    int    // 同方向连续分离中枢个数
	Position  string // inside / above / below
	Last      Center
	Diverge   string  // 离开最后中枢向下时的背驰状态：""/pending/none
	AreaRatio float64 // 当前离开段 / 进入笔 负柱面积
	NewLow    bool
}

func view(e *Engine) View {
	piv := e.Units()
	ss := strokesOf(piv)
	cs := e.Centers(ss)
	v := View{Piv: piv, Centers: cs, Trend: "none"}
	if len(cs) == 0 || len(e.Bars) == 0 {
		return v
	}
	last := cs[len(cs)-1]
	v.Last = last
	v.Trend, v.TrendN = "range", 1
	for k := len(cs) - 1; k > 0; k-- {
		a, b := cs[k-1], cs[k]
		dir := ""
		if Lt(a.GG, b.DD) {
			dir = "up"
		} else if Lt(b.GG, a.DD) {
			dir = "down"
		}
		if dir == "" || a.Level() != b.Level() || (v.TrendN > 1 && dir != v.Trend) { // 趋势只连同级别中枢
			break
		}
		v.Trend = dir
		v.TrendN++
	}
	c := e.Bars[len(e.Bars)-1].Close
	switch {
	case Lt(c, last.ZD):
		v.Position = "below"
	case Lt(last.ZG, c):
		v.Position = "above"
	default:
		v.Position = "inside"
	}
	// 向下离开：比较 当前离开段（离开段起点到最新K线）与 进入段（中枢前一段）的 MACD 负柱面积。
	if v.Position == "below" {
		// 进入段 P：中枢前的那一段；离开段 Q：中枢后第一段（离开段）起点到最新K线。
		pi := last.First - 1
		if v.Trend == "up" || (v.Trend != "down" && pi >= 0 && ss[pi].Up()) {
			// 中枢是从下方向上进入的（上涨中枢），向下离开不是背驰比较的场景，而是反向离开。
			v.Diverge = "against"
			pi = -1
		}
		if pi >= 0 {
			enter := ss[pi]
			startIdx := ss[len(ss)-1].B.Bar
			if last.Last+1 < len(ss) {
				startIdx = ss[last.Last+1].A.Bar
			}
			ap := e.Area(enter.A.Bar, enter.B.Bar)
			aq := e.Area(startIdx, len(e.Bars)-1)
			lo := math.Inf(1)
			for _, b := range e.Bars[startIdx:] {
				lo = math.Min(lo, b.Low)
			}
			v.NewLow = Lt(lo, enter.B.Price)
			if ap > 0 {
				v.AreaRatio = aq / ap
				if v.NewLow && Lt(aq, ap) {
					v.Diverge = "pending"
				} else {
					v.Diverge = "none"
				}
			}
		}
	}
	return v
}

// Item 是一个候选解释。
type Item struct {
	Priority int    `json:"priority"`
	Phase    string `json:"phase"`
	Detail   string `json:"detail"`
	Brief    string `json:"brief"` // 一句话结论，带关键价位
}

type Result struct {
	Trend      string   `json:"trend"`
	Position   string   `json:"position"`
	Center     string   `json:"center"`
	CenterLo   float64  `json:"center_lo"`   // 最后中枢 ZD
	CenterHi   float64  `json:"center_hi"`   // 最后中枢 ZG
	CenterFrom string   `json:"center_from"` // 最后中枢起止（K线标签）
	CenterTo   string   `json:"center_to"`
	CenterSegs int      `json:"center_segments"` // 最后中枢的段数
	CenterNote string   `json:"center_note"`     // 扩展/扩张升级说明
	TrendType  string   `json:"trend_type"`      // 上涨 / 下跌 / 盘整 / 无中枢
	Primary    Item     `json:"primary"`
	Candidates []Item   `json:"candidates"`
	Notes      []string `json:"notes"`
}

type Inputs struct {
	Buy, Sell           *Engine
	BuyRecs, SellRecs   []*Record
	BuyThird, SellThird []Third
	Buy2, Sell2         *Second // 正处于观察窗口的二买 / 二卖（引擎坐标），没有为 nil
}

func Classify(in Inputs) Result {
	r := Result{}
	vb, vs := view(in.Buy), view(in.Sell)
	trendName := map[string]string{"up": "上涨", "down": "下跌", "range": "盘整", "none": "无中枢"}
	r.TrendType = trendName[vb.Trend]
	if r.TrendType == "" {
		r.TrendType = "无中枢"
	}
	switch vb.Trend {
	case "up", "down":
		r.Trend = fmt.Sprintf("%s（%d 个依次%s的分离中枢）", trendName[vb.Trend], vb.TrendN, map[string]string{"up": "抬高", "down": "降低"}[vb.Trend])
	case "range":
		r.Trend = "盘整（最后两个中枢有重叠，或只有一个中枢）"
	default:
		r.Trend = "无中枢（笔数不足）"
	}
	if len(vb.Centers) > 0 {
		c := vb.Last
		r.CenterFrom = in.Buy.Time(vb.Piv[c.First].Bar)
		r.CenterTo = in.Buy.Time(vb.Piv[c.Last+1].Bar)
		r.CenterSegs = c.Last - c.First + 1
		r.CenterNote = CenterNote(vb.Centers, len(vb.Centers)-1, in.Buy.UnitName())
		r.Center = fmt.Sprintf("最后中枢 ZD %.3f ~ ZG %.3f（区间 %.3f ~ %.3f），%s ~ %s，共 %d %s", c.ZD, c.ZG, c.DD, c.GG, r.CenterFrom, r.CenterTo, r.CenterSegs, in.Buy.UnitName())
		if r.CenterNote != "" {
			r.Center += "，" + r.CenterNote
		}
		r.CenterLo, r.CenterHi = c.ZD, c.ZG
		r.Position = map[string]string{"inside": "中枢内震荡", "above": "向上离开中枢", "below": "向下离开中枢"}[vb.Position]
	}
	add := func(p int, phase, detail, brief string) {
		r.Candidates = append(r.Candidates, Item{p, phase, detail, brief})
	}

	// 1. 二买 / 二卖观察窗口
	if s, e := in.Buy2, in.Buy; s != nil {
		add(10, "下跌结束后的反转初期：第二买点观察窗口", fmt.Sprintf("L0 %.3f@%v → H1 %.3f@%v → L2 %.3f@%v，信号日 %v", e.Real(s.L0.Price), e.Time(s.L0.Bar), e.Real(s.H1.Price), e.Time(s.H1.Bar), e.Real(s.L2.Price), e.Time(s.L2.Bar), s.Opened), "二买窗口：L2 "+num(e.Real(s.L2.Price))+" 不破则有效")
	}
	if s, e := in.Sell2, in.Sell; s != nil {
		add(10, "上涨结束后的反转初期：第二卖点观察窗口", fmt.Sprintf("H0 %.3f@%v → L1 %.3f@%v → H2 %.3f@%v，信号日 %v", e.Real(s.L0.Price), e.Time(s.L0.Bar), e.Real(s.H1.Price), e.Time(s.H1.Bar), e.Real(s.L2.Price), e.Time(s.L2.Bar), s.Opened), "二卖窗口：H2 "+num(e.Real(s.L2.Price))+" 不破则有效")
	}
	// 2. 三买 / 三卖观察窗口
	for _, t := range append(append([]Third{}, in.BuyThird...), in.SellThird...) {
		if !ThirdActive(t.State) {
			continue
		}
		pr := 20
		if t.Context != "第一"+point(t.Sell)+"点后首个中枢" {
			pr = 25
		}
		dir := map[bool]string{false: "上涨中继：第三买点观察窗口", true: "下跌中继：第三卖点观察窗口"}[t.Sell]
		add(pr, dir, fmt.Sprintf("中枢 %s~%s [%.3f, %.3f]，离开极值 %.3f，回抽 %.3f@%s（%s）", t.CenterFrom, t.CenterTo, t.ZD, t.ZG, t.Leave, t.Price, t.Date, t.Context), map[bool]string{false: "三买窗口：回抽低点 " + num(t.Price) + "，守住中枢上沿 " + num(t.ZG), true: "三卖窗口：反抽高点 " + num(t.Price) + "，压在中枢下沿 " + num(t.ZD)}[t.Sell])
	}
	// 3. 一买 / 一卖进行中
	for _, recs := range [][]*Record{in.BuyRecs, in.SellRecs} {
		if len(recs) == 0 {
			continue
		}
		x := recs[len(recs)-1]
		if x.Ended {
			continue
		}
		if x.Is("确认") {
			open := in.Buy2
			if x.Sell {
				open = in.Sell2
			}
			if open == nil { // 二买（二卖）窗口已因跌破 L2 等失效，但 L0 仍有效
				add(32, map[bool]string{false: "反转初期：", true: "反转初期："}[x.Sell]+x.Stage+"，二"+point(x.Sell)+"窗口暂时失效",
					fmt.Sprintf("%s %.3f@%s 仍未被破坏，等待新的二%s或%s笔确认", map[bool]string{false: "L0", true: "H0"}[x.Sell], x.Extreme, x.L0Date, point(x.Sell), map[bool]string{false: "上涨", true: "下跌"}[x.Sell]), map[bool]string{false: "一买已确认（低点 ", true: "一卖已确认（高点 "}[x.Sell]+num(x.Extreme)+"），二"+point(x.Sell)+"窗口暂失效")
			}
			continue
		}
		pr := 30
		if x.Is("疑似") {
			pr = 28
		}
		phase := map[bool]string{false: "下跌末端：", true: "上涨末端："}[x.Sell] + x.Stage
		add(pr, phase, fmt.Sprintf("%s %.3f@%s，%s 识别", map[bool]string{false: "L0", true: "H0"}[x.Sell], x.Extreme, x.L0Date, x.Detected), "一"+point(x.Sell)+strings.Trim(strings.TrimPrefix(strings.TrimPrefix(x.Stage, "第一买点"), "第一卖点"), "（）")+map[bool]string{false: "：低点 ", true: "：高点 "}[x.Sell]+num(x.Extreme))
	}
	// 4. 背驰待定（还没有形成笔端点的离开段）
	if vb.Diverge == "pending" {
		add(40, "下跌离开段："+kind(vb)+"背驰待定（可能酝酿第一买点）", fmt.Sprintf("已低于进入笔低点，离开段/进入笔 负柱面积比 %.2f，等待底分型和笔确认", vb.AreaRatio), "下跌背驰待定，可能出一买")
	} else if vb.Diverge == "none" && vb.NewLow {
		add(45, "下跌离开段：尚未背驰", fmt.Sprintf("已低于进入笔低点，但离开段/进入笔 负柱面积比 %.2f，力度未衰竭", vb.AreaRatio), "仍在下跌，力度未衰竭")
	}
	if vs.Diverge == "pending" {
		add(40, "上涨离开段："+kind(vs)+"背驰待定（可能酝酿第一卖点）", fmt.Sprintf("已高于进入笔高点，离开段/进入笔 正柱面积比 %.2f，等待顶分型和笔确认", vs.AreaRatio), "上涨背驰待定，可能出一卖")
	} else if vs.Diverge == "none" && vs.NewLow {
		add(45, "上涨离开段：尚未背驰", fmt.Sprintf("已高于进入笔高点，但离开段/进入笔 正柱面积比 %.2f，力度未衰竭", vs.AreaRatio), "仍在上涨，力度未衰竭")
	}
	if vb.Diverge == "against" {
		add(35, "上涨中枢被向下离开：上涨走势可能结束，进入盘整或下跌", fmt.Sprintf("收盘已在中枢 ZD 之下；若反抽不回 ZD %.3f 即构成第三卖点结构，回到中枢内则仍是盘整", vb.Last.ZD), "上涨可能结束；反抽不回 "+num(vb.Last.ZD)+" 则成三卖")
	}
	if vs.Diverge == "against" {
		add(35, "下跌中枢被向上离开：下跌走势可能结束，进入盘整或上涨", fmt.Sprintf("收盘已在中枢 ZG 之上；若回抽不破 ZG %.3f 即构成第三买点结构，回到中枢内则仍是盘整", -vs.Last.ZD), "下跌可能结束；回抽不破 "+num(-vs.Last.ZD)+" 则成三买")
	}
	// 4b. 一买（一卖）成立后的新走势：最后中枢起点不早于 L0
	if len(vb.Centers) > 0 {
		start := vb.Piv[vb.Last.First].Bar
		for _, recs := range [][]*Record{in.BuyRecs, in.SellRecs} {
			if len(recs) == 0 {
				continue
			}
			x := recs[len(recs)-1]
			if !(strings.Contains(x.Stage, "成立") || strings.Contains(x.Stage, Strong(x.Sell))) || x.L0Index > start {
				continue
			}
			first := true // 只在最后中枢是 L0 之后第一个中枢时适用
			for _, c := range vb.Centers[:len(vb.Centers)-1] {
				if vb.Piv[c.First].Bar >= x.L0Index {
					first = false
				}
			}
			if !first {
				continue
			}
			dir := map[bool]string{false: "上涨", true: "下跌"}[x.Sell]
			wait := map[bool]string{false: "等待向上离开后的第三买点", true: "等待向下离开后的第三卖点"}[x.Sell]
			add(60, fmt.Sprintf("第一%s点成立后的新%s走势：%s", point(x.Sell), dir, r.Position), fmt.Sprintf("%s %.3f@%s 已成立，最后中枢在其后形成；%s", map[bool]string{false: "L0", true: "H0"}[x.Sell], x.Extreme, x.L0Date, wait), fmt.Sprintf("一%s成立后的新%s走势，%s", point(x.Sell), dir, r.Position))
		}
	}
	// 5. 默认：按走势类型和位置
	base := ""
	switch vb.Trend {
	case "down":
		base = "下跌趋势中"
	case "up":
		base = "上涨趋势中"
	case "range":
		base = "盘整中"
	default:
		base = "结构未成形"
	}
	if r.Position == "" {
		add(90, base, "笔数不足，还没有形成中枢", "结构未成形：暂无中枢")
	} else {
		add(90, base+"："+r.Position, r.Center, strings.TrimSuffix(base, "中")+"，"+r.Position)
	}

	// 稳定排序
	for i := 1; i < len(r.Candidates); i++ {
		for j := i; j > 0 && r.Candidates[j].Priority < r.Candidates[j-1].Priority; j-- {
			r.Candidates[j], r.Candidates[j-1] = r.Candidates[j-1], r.Candidates[j]
		}
	}
	r.Primary = r.Candidates[0]
	buyish, sellish := false, false
	for _, c := range r.Candidates {
		if c.Priority < 40 {
			if containsAny(c.Phase, "买点") {
				buyish = true
			}
			if containsAny(c.Phase, "卖点") {
				sellish = true
			}
		}
	}
	if buyish && sellish {
		r.Notes = append(r.Notes, "买点和卖点信号同时存在，说明处在不同解释的交界处，以价格先触发哪一侧的失效条件为准")
	}
	return r
}

// kind：所在方向已有两个以上分离中枢为趋势背驰，否则为盘整背驰。
func kind(v View) string {
	if v.Trend == "down" && v.TrendN >= 2 {
		return "趋势"
	}
	return "盘整"
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		for i := 0; i+len(x) <= len(s); i++ {
			if s[i:i+len(x)] == x {
				return true
			}
		}
	}
	return false
}

// num 把价格写成简短形式：最多 3 位小数，去掉末尾的 0。
func num(v any) string {
	f, ok := v.(float64)
	if !ok {
		return fmt.Sprint(v)
	}
	return strconv.FormatFloat(math.Round(f*1000)/1000, 'f', -1, 64)
}
