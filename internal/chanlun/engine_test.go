package chanlun

import (
	"fmt"
	"math"
	"testing"
)

// zigzag 生成一段折线行情：每个转折点之间 n 根K线线性过渡。
func zigzag(points []float64, n int) []Bar {
	var bars []Bar
	for k := 0; k+1 < len(points); k++ {
		for i := 0; i < n; i++ {
			a := points[k] + (points[k+1]-points[k])*float64(i)/float64(n)
			b := points[k] + (points[k+1]-points[k])*float64(i+1)/float64(n)
			bars = append(bars, Bar{Time: fmt.Sprintf("2026-01-01T%05d", len(bars)), Open: a, Close: b, High: math.Max(a, b), Low: math.Min(a, b), Volume: 1})
		}
	}
	return bars
}

func TestStrokes(t *testing.T) {
	pts := []float64{100, 80, 95, 70, 88, 60, 75}
	e := New(DefaultConfig(), false)
	for _, b := range zigzag(pts, 8) {
		if err := e.Add(b); err != nil {
			t.Fatal(err)
		}
	}
	ss := e.Strokes()
	if len(ss) < 4 {
		t.Fatalf("笔太少：%d", len(ss))
	}
	for i, s := range ss {
		if i > 0 && s.Up() == ss[i-1].Up() {
			t.Fatalf("笔方向没有交替：%d", i)
		}
	}
	// 中间的转折点都应成为笔端点
	want := map[float64]bool{80: true, 95: true, 70: true, 88: true, 60: true}
	for _, p := range e.Pivots() {
		delete(want, math.Round(p.Price))
	}
	if len(want) > 0 {
		t.Fatalf("缺少端点 %v，实际 %+v", want, e.Pivots())
	}
}

func TestSellMirror(t *testing.T) {
	pts := []float64{100, 80, 95, 70, 88, 60, 75}
	buy, sell := New(DefaultConfig(), false), New(DefaultConfig(), true)
	for _, b := range zigzag(pts, 8) {
		buy.Add(b)
		sell.Add(b)
	}
	bp, sp := buy.Pivots(), sell.Pivots()
	if len(bp) != len(sp) {
		t.Fatalf("买卖方向端点数不同：%d vs %d", len(bp), len(sp))
	}
	for i := range bp {
		if bp[i].Bar != sp[i].Bar || math.Abs(bp[i].Price-sell.Real(sp[i].Price)) > 1e-9 {
			t.Fatalf("端点 %d 不镜像：%+v vs %+v", i, bp[i], sp[i])
		}
	}
}

func TestInclusion(t *testing.T) {
	// 第二根被第一根包含，向上时取高高
	e := New(DefaultConfig(), false)
	bars := []Bar{
		{Time: "1", Open: 10, High: 10, Low: 9, Close: 10, Volume: 1},
		{Time: "2", Open: 11, High: 12, Low: 10, Close: 12, Volume: 1},
		{Time: "3", Open: 11, High: 11.5, Low: 10.5, Close: 11, Volume: 1},
	}
	for _, b := range bars {
		e.Add(b)
	}
	m := e.pens.bars
	if len(m) != 2 || m[1].high != 12 || m[1].low != 10.5 {
		t.Fatalf("包含处理不对：%+v", m)
	}
}
