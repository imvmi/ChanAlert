package chanlun

import "testing"

// pv 把一串价格变成交替的笔端点（第一个为底则 up=true）。
func pv(up bool, prices ...float64) []Stroke {
	p := make([]Pivot, len(prices))
	for i, x := range prices {
		p[i] = Pivot{Top: (i%2 == 1) == up, Price: x, Bar: i * 5}
	}
	return strokesOf(p)
}

func TestCentersLeaveAndReturn(t *testing.T) {
	// 中枢 [95, 100]；104 离开后 98 拉回算延伸；90 离开后 93 不拉回，90 那笔是离开笔。
	ss := pv(true, 90, 100, 95, 104, 98, 102, 90, 93)
	cs := Centers(ss, 0)
	if len(cs) != 1 {
		t.Fatalf("中枢个数 %d：%+v", len(cs), cs)
	}
	c := cs[0]
	if c.First != 0 || c.Last != 4 || c.ZD != 95 || c.ZG != 100 {
		t.Fatalf("中枢不对：%+v", c)
	}
	// 波动区间不含第一笔起点 90
	if c.DD != 95 || c.GG != 104 {
		t.Fatalf("波动区间不对：%+v", c)
	}
}

func TestCentersPeekCut(t *testing.T) {
	// 最后一笔 Q（102→80）只用来判断前一笔 98→102 被拉回，自己不进中枢。
	ss := pv(true, 90, 100, 95, 98, 102, 80)
	cs := centersIn(ss, 0, len(ss)-1, 0)
	if len(cs) != 1 || cs[0].Last != len(ss)-2 {
		t.Fatalf("Q 前面应紧挨着中枢：%+v", cs)
	}
	// 不切断时，最后一笔离开核心、后面没有笔，不算延伸
	if cs := Centers(ss, 0); cs[0].Last != len(ss)-2 {
		t.Fatalf("最后一笔不应进中枢：%+v", cs)
	}
}

func TestCutCenters(t *testing.T) {
	// 中枢 [95, 100] 之后 Q（100→88）跌破，再拉回 97、94、99：不切断时 Q 和之后的笔都算中枢延伸。
	ss := pv(true, 90, 100, 95, 99, 96, 100, 88, 97, 94, 99, 95)
	if cs := Centers(ss, 0); len(cs) != 1 || cs[0].Last < 6 {
		t.Fatalf("不切断时应是一个中枢延伸过 Q：%+v", cs)
	}
	l0 := ss[5].B.Bar // Q = ss[5]（100→88）
	cs := cutCenters(ss, []int{l0}, len(ss), 0)
	if len(cs) != 2 {
		t.Fatalf("切断后应有两个中枢：%+v", cs)
	}
	if cs[0].Last != 4 || cs[1].First != 6 {
		t.Fatalf("Q 不应进入任何中枢：%+v", cs)
	}
}
