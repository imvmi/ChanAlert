package watch

import (
	"context"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/market"
	"github.com/imvmi/ChanAlert/internal/market/tdx"
	"github.com/imvmi/ChanAlert/internal/signal"
)

// Chart 是一个级别的图表数据：K线、笔、中枢、线段和买卖点。横轴用K线序号，Labels 是对应的显示时间。
type Chart struct {
	Level      string       `json:"level"` // 日线 / 30分钟 / 5分钟
	Main       bool         `json:"main"`
	Labels     []string     `json:"labels"`
	Bars       [][4]float64 `json:"bars"` // 开 高 低 收
	Pens       []ChartPt    `json:"pens"`
	Centers    []ChartBox   `json:"centers"`
	Segs       []ChartPt    `json:"segs"`
	SegCenters []ChartBox   `json:"segCenters"`
	Points     []ChartMark  `json:"points"`
	Trend      string       `json:"trend"`
	Position   string       `json:"position"`
	Brief      string       `json:"brief"`
	Unit       string       `json:"unit"` // “中枢”图层的单位：笔 / 段
}

type ChartPt struct {
	I     int     `json:"i"`
	Price float64 `json:"p"`
}

type ChartBox struct {
	A    int     `json:"a"`
	B    int     `json:"b"`
	ZD   float64 `json:"zd"`
	ZG   float64 `json:"zg"`
	DD   float64 `json:"dd"`
	GG   float64 `json:"gg"`
	N    int     `json:"n"`
	Note string  `json:"note"`
}

type ChartMark struct {
	I      int    `json:"i"`
	Point  string `json:"point"` // 三买 / 一卖 …
	Buy    bool   `json:"buy"`
	State  string `json:"state"`
	Active bool   `json:"active"` // 待定/疑似/确认/观察窗口
	Short  string `json:"short"`
	Key    string `json:"key"`
}

// ChartOf 把一次分析结果转成图表数据（只读 a，不改 Watcher）。
func (w *Watcher) ChartOf(a *Analysis, level string, main bool) *Chart {
	e := a.Engine
	c := &Chart{Level: level, Main: main, Trend: a.Result.TrendType, Position: a.Result.Position, Brief: w.Display(a.Result.Primary.Brief),
		Pens: []ChartPt{}, Centers: []ChartBox{}, Segs: []ChartPt{}, SegCenters: []ChartBox{}, Points: []ChartMark{}}
	if e == nil {
		return c
	}
	c.Unit = e.UnitName()
	idx := map[string]int{}
	for i, b := range e.Bars {
		c.Labels = append(c.Labels, w.Display(b.Time))
		c.Bars = append(c.Bars, [4]float64{b.Open, b.High, b.Low, b.Close})
		idx[dayKey(b.Time)] = i
	}
	for _, seg := range []bool{false, true} {
		piv, cs, notes := e.Structure(seg)
		pts, boxes := &c.Pens, &c.Centers
		if seg {
			pts, boxes = &c.Segs, &c.SegCenters
		}
		for _, p := range piv {
			*pts = append(*pts, ChartPt{p.Bar, p.Price})
		}
		if !seg && e.Seg() {
			piv, cs, notes = e.Structure(true) // 用线段判断买卖点时，“中枢”图层画的也是线段中枢
		}
		for k, x := range cs {
			*boxes = append(*boxes, ChartBox{A: piv[x.First].Bar, B: piv[x.Last+1].Bar, ZD: x.ZD, ZG: x.ZG, DD: x.DD, GG: x.GG, N: x.Last - x.First + 1, Note: notes[k]})
		}
	}
	for _, k := range signal.SortedKeys(a.State) {
		p := signal.PointName(k)
		if p == "" {
			continue
		}
		d := signal.KeyDate(k[strings.Index(k, ":")+1:])
		i, ok := idx[d]
		if !ok { // 键里只有日期（或K线标签对不上）：取当天最后一根
			for j := len(e.Bars) - 1; j >= 0; j-- {
				if strings.HasPrefix(dayKey(e.Bars[j].Time), d) {
					i, ok = j, true
					break
				}
			}
		}
		if !ok || d == "" {
			continue
		}
		c.Points = append(c.Points, ChartMark{I: i, Point: p, Buy: strings.HasSuffix(p, "买"), State: w.Display(a.State[k]), Active: signal.Alerting(k, a.State[k]), Short: w.Display(a.Short[k]), Key: w.Display(k)})
	}
	return c
}

// DayResult 以日线为主周期做一次完整分析（含买卖点），供日线图表展示；每个交易日只算一次。
func (w *Watcher) DayResult(ctx context.Context, now time.Time) (*Analysis, error) {
	asOf := market.LastCompleteDay(now)
	if w.dayA != nil && w.dayAsOf == asOf {
		return w.dayA, nil
	}
	var daily []tdx.Bar
	for _, b := range w.daily {
		if b.Time.Format("2006-01-02") <= asOf {
			daily = append(daily, b)
		}
	}
	c := *w
	c.cfg.Main, c.mainS = Day, fixedSessions(Day)
	c.main = nil
	a, err := c.analyze(ctx, daily, w.virtual(now))
	if err != nil {
		return nil, err
	}
	w.dayA, w.dayAsOf = a, asOf
	return a, nil
}

// dayKey 把K线标签规范成键里的写法：2026-12-10T14:15:00 → 2026-12-10 14:15。
func dayKey(d string) string {
	d = strings.Replace(d, "T", " ", 1)
	if len(d) > 16 {
		d = d[:16]
	}
	return d
}
