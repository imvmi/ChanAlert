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
	cuts := 0
	for seed := int64(1); seed <= 8; seed++ {
		r := rand.New(rand.NewSource(seed))
		p := 100.0
		var bars []chanlun.Bar
		for i := 0; i < 1500; i++ {
			o := p
			p *= math.Exp(r.NormFloat64() * 0.01)
			bars = append(bars, chanlun.Bar{Time: fmt.Sprintf("2026-01-01T%06d", i), Open: o, Close: p, High: math.Max(o, p) * 1.002, Low: math.Min(o, p) * 0.998, Volume: 1})
		}
		a, err := Analyze(context.Background(), Input{Cfg: chanlun.DefaultConfig(), Main: bars, MainMin: 5})
		if err != nil {
			t.Fatal(err)
		}
		e := a.Engine
		cuts += len(e.Cuts)
		at := map[int]bool{}
		for _, c := range e.Cuts {
			at[c] = true
		}
		ss := e.Strokes()
		_, cs, _ := e.Structure(false)
		for _, c := range cs {
			for _, s := range ss[c.First : c.Last+1] {
				if at[s.B.Bar] {
					t.Fatalf("seed %d：中枢 %+v 跨过切断点 %d", seed, c, s.B.Bar)
				}
			}
		}
	}
	if cuts == 0 {
		t.Fatal("随机行情里没有出现任何已确认的一买/一卖，测试没有覆盖切断")
	}
}
