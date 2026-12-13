package chanlun

import (
	"fmt"
	"math"
)

// Center 是由笔构成的中枢。First、Last 是构成中枢的首末笔在笔序列中的下标。
// [ZD, ZG] 是前三笔的重叠区间（中枢核心，形成后固定），[DD, GG] 是中枢内各笔终点的波动区间（不含第一笔起点）。
type Center struct {
	First int     `json:"first"`
	Last  int     `json:"last"`
	ZD    float64 `json:"zd"`
	ZG    float64 `json:"zg"`
	DD    float64 `json:"dd"`
	GG    float64 `json:"gg"`
}

// Strokes 返回中枢包含的笔数。
func (c Center) Strokes() int { return c.Last - c.First + 1 }

// downChain 返回结尾处依次降低、相互分离的同级别中枢（后一个的最高点低于前一个的最低点）。
// 趋势要求同级别中枢（第17、20课），级别不同的中枢不连成趋势。
func downChain(cs []Center) []Center {
	if len(cs) == 0 {
		return nil
	}
	i := len(cs) - 1
	for i > 0 && Lt(cs[i].GG, cs[i-1].DD) && cs[i].Level() == cs[i-1].Level() {
		i--
	}
	return cs[i:]
}

// Centers 找中枢。图表、走势类型与位置、一买二买三买都用这一套规则，保证同一张图上只有一种分解：
//   - 任意连续三笔重叠即成中枢，核心 [ZD, ZG] 为三笔重叠部分（形成后固定）；
//   - 之后终点仍在核心内的笔算延伸；终点离开核心的笔，只有下一笔回到核心（与核心重叠）
//     才算延伸（下一笔是否延伸再按同样规则看），否则它就是离开笔，下一个中枢从离开笔之后开始找
//     （第54课：两个同级别中枢之间必须有次级别走势连接）；中枢最后一笔已在核心外、
//     下一笔整笔不碰核心时，下一个中枢从这一笔开始找；
//   - maxStrokes > 0 时中枢最多延伸到这么多笔。
func Centers(ss []Stroke, maxStrokes int) []Center {
	return centersIn(ss, 0, len(ss), maxStrokes)
}

// Centers 用引擎的切断点（Cuts）找中枢，见 cutCenters。
func (e *Engine) Centers(ss []Stroke) []Center {
	return cutCenters(ss, e.Cuts, len(ss), e.Cfg.CenterMaxStrokes)
}

// cutCenters 在 ss[:hi] 里找中枢，中枢不跨过 cuts（K线序号）处的端点：
// 终点在切断点上的那一笔（一买的 Q、一卖的离开笔）是旧走势的最后一笔，既不进前面的中枢，
// 也不进后面的中枢（第54课：同级别中枢之间要有次级别走势连接），新中枢从切断点之后的笔开始找。
func cutCenters(ss []Stroke, cuts []int, hi, maxStrokes int) []Center {
	at := map[int]bool{}
	for _, b := range cuts {
		at[b] = true
	}
	out := []Center{}
	lo := 0
	for q := 0; q < hi; q++ {
		if at[ss[q].B.Bar] {
			out = append(out, centersIn(ss, lo, q, maxStrokes)...)
			lo = q + 1
		}
	}
	return append(out, centersIn(ss, lo, hi, maxStrokes)...)
}

// centersIn 只在笔 ss[lo:hi] 里找中枢。ss[hi]（若存在）不进入任何中枢，只用来判断
// ss[hi-1] 这一笔离开核心后是否被下一笔拉回：拉回则 ss[hi-1] 算延伸。
func centersIn(ss []Stroke, lo, hi, maxStrokes int) []Center {
	out := []Center{}
	i := lo
	for i+2 < hi {
		zd := math.Max(ss[i].Low(), math.Max(ss[i+1].Low(), ss[i+2].Low()))
		zg := math.Min(ss[i].High(), math.Min(ss[i+1].High(), ss[i+2].High()))
		if !Lt(zd, zg) {
			i++
			continue
		}
		c := Center{First: i, Last: i + 2, ZD: zd, ZG: zg}
		overlap := func(s Stroke) bool { return !Lt(s.High(), zd) && !Lt(zg, s.Low()) }
		inside := func(p float64) bool { return !Lt(p, zd) && !Lt(zg, p) }
		full := func(last int) bool { return maxStrokes > 0 && last-i+1 > maxStrokes }
		// 下一笔可以用来判断“是否被拉回”：在范围内，或正好是范围外紧接着的那一笔。
		peek := func(n int) bool { return n < hi || (n == hi && hi < len(ss)) }
		j := i + 3
		for j < hi && overlap(ss[j]) && !full(j) {
			// 终点在核心内，或终点离开核心但下一笔拉回核心，都算中枢延伸；否则这一笔是离开笔。
			if !inside(ss[j].B.Price) && !(peek(j+1) && overlap(ss[j+1])) {
				break
			}
			c.Last = j
			j++
		}
		c.span(ss)
		out = append(out, c)
		i = j + 1
		if j < hi && !overlap(ss[j]) {
			i = j // 中枢最后一笔已经离开、这一笔没有拉回：离开在中枢内完成，下一个中枢从这一笔开始找
		}
	}
	return out
}

// span 计算波动区间 [DD, GG]：中枢内各笔终点的最低、最高价。第一笔的起点是进入中枢之前的位置，
// 不算围绕中枢的波动（第20课 GG、DD 取围绕中枢的次级别走势的高低点），否则一根很长的进入笔
// 会把波动区间拉到进入前的位置，让本来分离的中枢看起来重叠。
func (c *Center) span(ss []Stroke) {
	c.DD, c.GG = math.Inf(1), math.Inf(-1)
	for _, s := range ss[c.First : c.Last+1] {
		c.DD, c.GG = math.Min(c.DD, s.B.Price), math.Max(c.GG, s.B.Price)
	}
}

// UpgradeAt：中枢延伸到这么多笔（段）及以上，视为升级为高一级中枢（第59课：延伸 9 段成为高一级中枢）。
const UpgradeAt = 9

// Level 是中枢相对笔（段）中枢的级别：不到 9 笔为 0，9 笔起每满三倍高一级（9 笔为 1，27 笔为 2）。
func (c Center) Level() int {
	l := 0
	for n := c.Strokes(); n >= UpgradeAt; n /= 3 {
		l++
	}
	return l
}

// Expands 判断 c 与前一中枢 p 是否构成中枢扩张（第20课）：同级别、核心 [ZD, ZG] 互不重叠，
// 而波动区间 [DD, GG] 重叠。核心本身重叠的两个中枢不算扩张，只是分解上的延续。
func Expands(p, c Center) bool {
	if p.Level() != c.Level() {
		return false
	}
	apart := Lt(c.ZG, p.ZD) || Lt(p.ZG, c.ZD)
	return apart && !Lt(c.GG, p.DD) && !Lt(p.GG, c.DD)
}

// CenterNote 描述第 k 个中枢的升级或扩张；unit 为“笔”或“段”。
func CenterNote(cs []Center, k int, unit string) string {
	c, n := cs[k], cs[k].Strokes()
	switch {
	case n >= UpgradeAt:
		return fmt.Sprintf("已延伸 %d %s，升级为高一级中枢", n, unit)
	case k > 0 && Expands(cs[k-1], c):
		return "与前一中枢波动区间重叠（中枢扩张），合成高一级中枢"
	}
	return ""
}
