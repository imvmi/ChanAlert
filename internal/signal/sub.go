package signal

import (
	"context"

	"github.com/imvmi/ChanAlert/internal/chanlun"
)

// subSignals 逐根回放次级别K线，得到次级别一买形态，以及次级别二买、三买出现的时刻（用于把主级别一买标为疑似）。
// segs 是按数据缺口切开的连续K线段：每段从头新建引擎，缺口前后的结构不连在一起。
func subSignals(ctx context.Context, cfg chanlun.Config, segs [][]chanlun.Bar, sell bool) ([]SubShape, []SubSignal, error) {
	shapes := []SubShape{}
	subs := []SubSignal{}
	seen := map[string]bool{}
	pt := chanlun.Point(sell)
	for _, seg := range segs {
		e := chanlun.New(cfg, sell)
		tr := chanlun.NewThirdTracker(sell)
		nSec := 0
		for _, b := range seg {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			n := len(e.Bars)
			if err := e.Add(b); err != nil {
				return nil, nil, err
			}
			if len(e.Bars) == n || !e.Warm() {
				continue
			}
			if why, s := e.FirstBuy(); why == "" {
				if t := e.Time(s.L0.Bar); !seen[t] {
					seen[t] = true
					shapes = append(shapes, SubShape{Detected: b.Time, L0Time: t, L0: s.L0.Price})
				}
			}
			for _, g := range e.Seconds()[nSec:] {
				subs = append(subs, SubSignal{Time: b.Time, Kind: "二" + pt, Ref: e.Time(g.L0.Bar), Low: g.L0.Price})
			}
			nSec = len(e.Seconds())
			k := tr.Count()
			tr.Step(e, nil)
			for _, t := range tr.Since(k) {
				subs = append(subs, SubSignal{Time: b.Time, Kind: "三" + pt, Ref: t.CenterFrom, Low: t.ZGEngine()})
			}
		}
	}
	return shapes, subs, nil
}
