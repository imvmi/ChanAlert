package signal

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"testing"

	"github.com/imvmi/ChanAlert/internal/chanlun"
)

// 随机行情回放后，图表中枢都不跨过已确认的一买 L0、一卖 H0。
func TestCentersRespectCuts(t *testing.T) {
	for _, unit := range []string{"pen", "seg"} {
		t.Run(unit, func(t *testing.T) { centersRespectCuts(t, unit) })
	}
}

func centersRespectCuts(t *testing.T, unit string) {
	cuts, states := 0, 0
	cfg := chanlun.DefaultConfig()
	cfg.Unit = unit
	seeds, n := int64(8), 1500
	if unit == "seg" {
		seeds, n = 12, 5000 // 线段级别的一买一卖少，行情要长一些
	}
	for seed := int64(1); seed <= seeds; seed++ {
		r := rand.New(rand.NewSource(seed))
		p := 100.0
		var bars []chanlun.Bar
		for i := 0; i < n; i++ {
			o := p
			p *= math.Exp(r.NormFloat64() * 0.01)
			bars = append(bars, chanlun.Bar{Time: fmt.Sprintf("2026-01-01T%06d", i), Open: o, Close: p, High: math.Max(o, p) * 1.002, Low: math.Min(o, p) * 0.998, Volume: 1})
		}
		a, err := Analyze(context.Background(), Input{Cfg: cfg, Main: bars, MainMin: 5})
		if err != nil {
			t.Fatal(err)
		}
		e := a.Engine
		cuts += len(e.Cuts)
		at := map[int]bool{}
		for _, c := range e.Cuts {
			at[c] = true
		}
		states += len(a.State)
		ss := e.Strokes()
		_, cs, _ := e.Structure(unit == "seg")
		if unit == "seg" {
			ss = nil
			piv, _, _ := e.Structure(true)
			for i := 1; i < len(piv); i++ {
				ss = append(ss, chanlun.Stroke{A: piv[i-1], B: piv[i]})
			}
		}
		for _, c := range cs {
			for _, s := range ss[c.First : c.Last+1] {
				if at[s.B.Bar] {
					t.Fatalf("seed %d：中枢 %+v 跨过切断点 %d", seed, c, s.B.Bar)
				}
			}
		}
	}
	t.Logf("%s：切断点 %d，买卖点状态 %d", unit, cuts, states)
	if cuts == 0 {
		t.Fatal("随机行情里没有出现任何已确认的一买/一卖，测试没有覆盖切断")
	}
}
