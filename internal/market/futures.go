package market

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

// 期货（通达信扩展行情）数据：不复权、无除权记录；分钟K线时刻已转为内部时刻（见 tdx.VirtualLabel）。

// exPeriod 把主站K线类别映射为扩展行情周期。
func exPeriod(category uint16) uint16 {
	switch category {
	case tdx.CategoryMinute:
		return 7
	case tdx.CategoryDaily:
		return 4
	}
	return category
}

func fetchFutures(symbol string, timeout time.Duration, categories []uint16, limits []int) ([][]tdx.Bar, string, error) {
	if tdx.IsUS(symbol) { // 美股只用长桥（通达信美股延时约 15 分钟，不作备用）
		return fetchLongbridge(symbol, categories, limits)
	}
	market, ok := tdx.FuturesMarket(symbol)
	if !ok {
		return nil, "", fmt.Errorf("不支持的期货合约：%s", symbol)
	}
	var errs []error
	for _, server := range tdx.ExHosts {
		out, err := func() ([][]tdx.Bar, error) {
			ctx := context.Background()
			c, err := tdx.DialEx(ctx, server, timeout)
			if err != nil {
				return nil, err
			}
			defer c.Close()
			var res [][]tdx.Bar
			for i, cat := range categories {
				bars, err := exPages(ctx, c, market, tdx.ExCode(symbol), exPeriod(cat), limits[i])
				if err != nil {
					return nil, err
				}
				if len(bars) == 0 {
					return nil, fmt.Errorf("%s 没有K线数据（合约代码是否正确？）", symbol)
				}
				res = append(res, bars)
			}
			return res, nil
		}()
		if err == nil {
			return out, server, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", server, err))
		if strings.Contains(err.Error(), "没有K线数据") {
			break
		}
	}
	return nil, "", fmt.Errorf("扩展行情服务器均失败：%w", errors.Join(errs...))
}

const exPage = 700

func exPages(ctx context.Context, c *tdx.Client, market uint8, code string, period uint16, limit int) ([]tdx.Bar, error) {
	var ps [][]tdx.Bar
	for start := 0; start < limit; start += exPage {
		n := min(exPage, limit-start)
		page, err := c.ExBars(ctx, market, code, period, uint32(start), uint16(n))
		if err != nil {
			return nil, err
		}
		if len(page) > 0 {
			ps = append(ps, page)
		}
		if len(page) < n {
			break
		}
	}
	minute := period != 4 && period != 9
	var bars []tdx.Bar
	for i := len(ps) - 1; i >= 0; i-- {
		for _, b := range ps[i] {
			if b.Invalid {
				continue
			}
			switch {
			case minute && market == tdx.USMarket:
				b.Time = tdx.USLabel(b.Time)
			case minute:
				b.Time = tdx.VirtualLabel(b.Time)
			}
			bars = append(bars, b)
		}
	}
	sort.SliceStable(bars, func(i, j int) bool { return bars[i].Time.Before(bars[j].Time) })
	out := bars[:0]
	for _, b := range bars {
		if len(out) > 0 && !b.Time.After(out[len(out)-1].Time) {
			out[len(out)-1] = b // 翻页重叠：保留较新的一页
			continue
		}
		out = append(out, b)
	}
	return out, nil
}
