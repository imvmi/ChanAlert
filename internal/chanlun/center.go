package chanlun

import (
	"fmt"
	"math"
)

// Center 是由笔构成的中枢。First、Last 是构成中枢的首末笔在笔序列中的下标。
// [ZD, ZG] 是前三笔的重叠区间（中枢核心，形成后固定），[DD, GG] 是中枢内所有笔的波动区间。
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

// trendCenters 找某一方向走势里的中枢，用于一买、二买、三买：
//   - 从第 2 笔开始找，保证中枢前面有一笔进入笔；
//   - 三笔种子的方向由 firstUp 指定：下跌走势里的中枢是“上、下、上”，上涨走势里的是“下、上、下”；
//   - 三笔有重叠才成中枢，核心为 [三笔低点的最高者, 三笔高点的最低者]；不重叠则往后挪两笔再试；
//   - 之后每两笔一组：第二笔仍与核心重叠，则这两笔算中枢的延伸，否则中枢结束，
//     下一个中枢从这一笔开始找（它前面那一笔就是离开笔）；
//   - maxStrokes > 0 时中枢最多延伸到这么多笔，再往后视为升级，另起中枢。
func trendCenters(ss []Stroke, firstUp bool, maxStrokes int) []Center {
	out := []Center{}
	for first := 1; first+2 < len(ss); {
		seed := ss[first : first+3]
		if seed[0].Up() != firstUp || seed[1].Up() == firstUp || seed[2].Up() != firstUp {
			first++
			continue
		}
		c := Center{First: first, Last: first + 2, ZD: math.Inf(-1), ZG: math.Inf(1), DD: math.Inf(1), GG: math.Inf(-1)}
		for _, s := range seed {
			c.ZD, c.ZG = math.Max(c.ZD, s.Low()), math.Min(c.ZG, s.High())
			c.DD, c.GG = math.Min(c.DD, s.Low()), math.Max(c.GG, s.High())
		}
		if !Lt(c.ZD, c.ZG) {
			first += 2
			continue
		}
		next := c.Last + 2
		for ; next < len(ss); next += 2 {
			s := ss[next]
			if Lt(s.High(), c.ZD) || Lt(c.ZG, s.Low()) {
				break
			}
			if maxStrokes > 0 && next-first+1 > maxStrokes {
				break
			}
			m := ss[next-1]
			c.DD = math.Min(c.DD, math.Min(m.Low(), s.Low()))
			c.GG = math.Max(c.GG, math.Max(m.High(), s.High()))
			c.Last = next
		}
		out = append(out, c)
		if next >= len(ss) {
			break
		}
		first = next
	}
	return out
}

// downChain 返回结尾处依次降低、相互分离的中枢（后一个的最高点低于前一个的最低点）。
func downChain(cs []Center) []Center {
	if len(cs) == 0 {
		return nil
	}
	i := len(cs) - 1
	for i > 0 && Lt(cs[i].GG, cs[i-1].DD) {
		i--
	}
	return cs[i:]
}

// RangeCenters 找不区分方向的中枢，用于判断走势类型和位置：
// 任意连续三笔重叠即成中枢；之后终点仍在核心内的笔算延伸；终点离开核心的笔，
// 只有下一笔回到核心才连同那一笔一起算延伸，否则它就是离开笔，下一个中枢从离开笔之后开始找。
func RangeCenters(ss []Stroke) []Center {
	out := []Center{}
	i := 0
	for i+2 < len(ss) {
		zd := math.Max(ss[i].Low(), math.Max(ss[i+1].Low(), ss[i+2].Low()))
		zg := math.Min(ss[i].High(), math.Min(ss[i+1].High(), ss[i+2].High()))
		if !Lt(zd, zg) {
			i++
			continue
		}
		c := Center{First: i, Last: i + 2, ZD: zd, ZG: zg, DD: math.Inf(1), GG: math.Inf(-1)}
		overlap := func(s Stroke) bool { return !Lt(s.High(), zd) && !Lt(zg, s.Low()) }
		inside := func(p float64) bool { return !Lt(p, zd) && !Lt(zg, p) }
		j := i + 3
		for j < len(ss) && overlap(ss[j]) {
			if inside(ss[j].B.Price) {
				c.Last = j
				j++
				continue
			}
			if j+1 < len(ss) && overlap(ss[j+1]) {
				c.Last = j + 1
				j += 2
				continue
			}
			break
		}
		for _, s := range ss[c.First : c.Last+1] {
			c.DD, c.GG = math.Min(c.DD, s.Low()), math.Max(c.GG, s.High())
		}
		out = append(out, c)
		i = j + 1
	}
	return out
}

// UpgradeAt：中枢延伸到这么多笔（段）及以上，视为升级为高一级中枢。
const UpgradeAt = 9

// CenterNote 描述第 k 个中枢的扩展或扩张；unit 为“笔”或“段”。
func CenterNote(cs []Center, k int, unit string) string {
	c, n := cs[k], cs[k].Strokes()
	switch {
	case n >= UpgradeAt:
		return fmt.Sprintf("已延伸 %d %s，升级为高一级中枢", n, unit)
	case k > 0 && !Lt(c.GG, cs[k-1].DD) && !Lt(cs[k-1].GG, c.DD):
		return "与前一中枢波动区间重叠（中枢扩张），合成高一级中枢"
	}
	return ""
}
