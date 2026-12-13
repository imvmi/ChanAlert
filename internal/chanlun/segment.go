package chanlun

// 线段：用特征序列判断笔构成的线段何时结束。
//
// 以向上线段为例（向下线段镜像）。特征序列是线段中的向下笔，t 为线段起点之后的最高点：
//   - 线段至少 3 笔，t 至少是起点之后的第二个顶。
//   - 第一种情况（无缺口）：t 之后的向下笔先合并包含关系（高高），之后出现一笔
//     低点更低的向下笔（特征序列顶分型的右侧元素），线段在 t 结束。
//   - 第二种情况（t 前一笔向下笔的高点低于 t 后第一笔向下笔的低点，即有缺口）：
//     还要求回落补上缺口，才确认结束。
//   - 价格在确认前创出新高，则 t 移到新高处，线段延续。
//   - 新线段还不满 3 笔就跌破起点（向上线段跌破起点低点），说明它不成立，前一线段
//     延伸到新的极值；已满 3 笔时，跌破起点即确认它在极值处结束。
//
// 最后一段未完成的线段以其当前极值作为临时终点，这样中枢和离开段能用到最新走势。

const (
	segNone = iota
	segEnd
	segBroken
)

// findEnd 从端点 s 开始找线段终点。返回 segEnd 时 t 为终点；segBroken 时 t 为跌破起点的端点。
func findEnd(p []Pivot, s int) (int, int) {
	sg := 1.0
	if p[s].Top {
		sg = -1
	}
	v := func(i int) float64 { return sg * p[i].Price } // 镜像后总按向上线段处理
	t, mid := -1, 0.0
	for j := s + 1; j < len(p); j++ {
		if (j-s)%2 == 1 { // 与起点反向的端点（向上线段的顶）
			if t < 0 || v(j) > v(t) {
				t = j
			}
			continue
		}
		if v(j) < v(s) { // 跌破起点
			if t >= s+3 {
				return t, segEnd
			}
			return j, segBroken
		}
		if j == t+1 { // t 后第一笔向下笔（特征序列中间元素）的低点
			mid = v(j)
			continue
		}
		if v(j) < mid {
			if t >= s+3 && (v(t-2) >= v(t+1) || v(j) < v(t-2)) { // t-2 >= s+1，有缺口时须回落补缺
				return t, segEnd
			}
			continue
		}
		mid = max(mid, v(j)) // 包含关系：高高合并
	}
	return -1, segNone
}

// Segments 返回线段端点（笔端点的子集）；最后一个是未完成线段的当前极值（若有）。
func Segments(p []Pivot) []Pivot {
	if len(p) < 2 {
		return append([]Pivot{}, p...)
	}
	ends := []int{0}
	for {
		s := ends[len(ends)-1]
		t, st := findEnd(p, s)
		if st == segEnd {
			ends = append(ends, t)
		} else if st == segBroken {
			ends[len(ends)-1] = t
		} else {
			break
		}
	}
	s := ends[len(ends)-1]
	best := -1
	for k := s + 1; k < len(p); k += 2 { // 与 s 反向的端点
		if best < 0 || (!p[s].Top && p[k].Price > p[best].Price) || (p[s].Top && p[k].Price < p[best].Price) {
			best = k
		}
	}
	if best > 0 {
		ends = append(ends, best)
	}
	out := make([]Pivot, len(ends))
	for i, k := range ends {
		out[i] = p[k]
	}
	return out
}

// Structure 返回端点和由它们构成的中枢（不区分方向，见 Centers）。
// seg 为 true 时先把笔端点连成线段，再用线段构中枢（只用于图表参考）。
func (e *Engine) Structure(seg bool) (pivots []Pivot, cs []Center, notes []string) {
	pivots = e.Pivots()
	unit := "笔"
	if seg {
		pivots, unit = Segments(pivots), "段"
	}
	cs = Centers(strokesOf(pivots), e.Cfg.CenterMaxStrokes)
	for k := range cs {
		notes = append(notes, CenterNote(cs, k, unit))
	}
	return pivots, cs, notes
}
