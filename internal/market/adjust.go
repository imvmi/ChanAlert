package market

import (
	"fmt"
	"math"
	"sort"

	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

// Adjuster 做前复权：价格 × 当日后复权因子 ÷ 锚点因子。锚点是截至 asOf 的最后一个交易日的因子，
// 所以 asOf 当天的价格保持不变，更早的价格按其后的分红送转向下调整。
type Adjuster struct {
	factor map[string]float64 // 日期 → 后复权因子
	anchor float64
	Days   []TradingDay // 截至 asOf 的交易日（按日期升序）
}

// TradingDay 是一个交易日及其成交量（成交量为 0 的是停牌日）。
type TradingDay struct {
	Date   string
	Volume float64
}

// NewAdjuster 用不复权日线和除权记录计算截至 asOf（含）的复权因子。期货、美股没有除权记录，因子全为 1。
func NewAdjuster(daily []tdx.Bar, actions []tdx.XDXR, asOf string) (*Adjuster, error) {
	f, err := hfqFactors(daily, actions)
	if err != nil {
		return nil, err
	}
	a := &Adjuster{factor: map[string]float64{}}
	for i, b := range daily {
		d := b.Time.Format("2006-01-02")
		if d > asOf {
			break
		}
		a.factor[d], a.anchor = f[i], f[i]
		a.Days = append(a.Days, TradingDay{d, b.Volume})
	}
	return a, nil
}

// Scale 返回某个交易日的前复权比例；没有这天的因子时 ok 为 false。
func (a *Adjuster) Scale(date string) (float64, bool) {
	f, ok := a.factor[date]
	if !ok || !(f > 0) || !(a.anchor > 0) || math.IsInf(f, 0) || math.IsInf(a.anchor, 0) {
		return 0, false
	}
	r := f / a.anchor
	return r, r > 0 && !math.IsInf(r, 0)
}

// dividend 是落在同一个交易日的除权除息（每 10 股）。
type dividend struct{ cash, bonus, rights, rightsPrice float64 }

// hfqFactors 计算每个交易日的后复权因子，第一天为 1。
// 除权日的参考前收盘价 = (前收盘 × 10 − 现金分红 + 配股 × 配股价) ÷ (10 + 送转股 + 配股)，
// 因子在除权日乘以 前收盘 ÷ 参考前收盘。记录日不是交易日的，落到其后的第一个交易日。
func hfqFactors(daily []tdx.Bar, actions []tdx.XDXR) ([]float64, error) {
	if len(daily) == 0 {
		return nil, nil
	}
	dates := make([]string, len(daily))
	for i, b := range daily {
		dates[i] = b.Time.Format("2006-01-02")
	}
	divs := map[int]*dividend{}
	for _, x := range actions {
		if x.Category != 1 {
			continue
		}
		i := sort.SearchStrings(dates, x.Date.Format("2006-01-02"))
		if i == 0 || i >= len(dates) {
			continue // 早于第一天（没有前收盘）或晚于最后一天
		}
		d := divs[i]
		if d == nil {
			d = &dividend{}
			divs[i] = d
		}
		d.cash += x.Fenhong
		d.bonus += x.Songzhuangu
		d.rights += x.Peigu
		if x.Peigujia > 0 {
			d.rightsPrice = x.Peigujia
		}
	}
	out := make([]float64, len(daily))
	f := 1.0
	out[0] = f
	for i := 1; i < len(daily); i++ {
		if d := divs[i]; d != nil {
			prev := daily[i-1].Close
			ref := prev
			if den := 10 + d.bonus + d.rights; den != 0 {
				ref = (prev*10 - d.cash + d.rights*d.rightsPrice) / den
			}
			r := prev / ref
			if !(ref > 0) || math.IsInf(ref, 0) || !(r > 0) || math.IsInf(r, 0) || math.IsInf(f*r, 0) {
				return nil, fmt.Errorf("%s：除权参考价无效（前收盘 %g，参考价 %g）", dates[i], prev, ref)
			}
			if math.Abs(r-1) >= 1e-9 {
				f *= r
			}
		}
		out[i] = f
	}
	return out, nil
}
