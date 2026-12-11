// Package market 是数据采集层：从通达信（A股、指数、期货）和长桥（美股）取不复权K线和除权记录，
// 带本地缓存；并提供复权、交易时段等与行情相关的计算。上层只拿到整理好的K线。
package market

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

var DefaultServers = "110.41.147.114:7709,124.70.199.56:7709,119.97.185.59:7709"

type Data struct {
	Server  string
	Daily   []tdx.Bar
	Min30   []tdx.Bar
	Actions []tdx.XDXR
}

// Fetch tries servers in order. with30m also pages all available 30-minute bars
// (TDX 服务器实测上限约 4000 根，约两年).
func Fetch(symbol string, servers []string, timeout time.Duration, with30m bool) (*Data, error) {
	if tdx.IsFutures(symbol) {
		cats, limits := []uint16{tdx.CategoryDaily}, []int{65536}
		if with30m {
			cats, limits = append(cats, tdx.Category30Min), append(limits, 65536)
		}
		res, server, err := fetchFutures(symbol, timeout, cats, limits)
		if err != nil {
			return nil, err
		}
		d := &Data{Server: server, Daily: res[0]}
		if with30m {
			d.Min30 = res[1]
		}
		return d, nil
	}
	var errs []error
	for _, server := range servers {
		server = strings.TrimSpace(server)
		if server == "" {
			continue
		}
		d, err := fetchFrom(symbol, server, timeout, with30m)
		if err == nil {
			return d, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", server, err))
	}
	return nil, fmt.Errorf("所有通达信服务器均失败：%w", errors.Join(errs...))
}

func fetchFrom(symbol, server string, timeout time.Duration, with30m bool) (*Data, error) {
	ctx := context.Background()
	c, err := tdx.Dial(ctx, server, timeout)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	d := &Data{Server: server}
	if d.Daily, err = pages(ctx, c, symbol, tdx.CategoryDaily); err != nil {
		return nil, err
	}
	if with30m {
		if d.Min30, err = pages(ctx, c, symbol, tdx.Category30Min); err != nil {
			return nil, err
		}
	}
	if d.Actions, err = c.XDXRInfo(ctx, symbol); err != nil {
		return nil, err
	}
	return d, nil
}

// FetchBars 从某服务器起依次尝试，取最新 count 根（count<=800 为一页，否则翻页取尽可能多但不超过 count）。
func FetchBars(symbol string, servers []string, timeout time.Duration, category uint16, count int) ([]tdx.Bar, string, error) {
	if tdx.IsFutures(symbol) {
		res, server, err := fetchFutures(symbol, timeout, []uint16{category}, []int{count})
		if err != nil {
			return nil, "", err
		}
		return res[0], server, nil
	}
	var errs []error
	for _, server := range servers {
		server = strings.TrimSpace(server)
		if server == "" {
			continue
		}
		bars, err := func() ([]tdx.Bar, error) {
			ctx := context.Background()
			c, err := tdx.Dial(ctx, server, timeout)
			if err != nil {
				return nil, err
			}
			defer c.Close()
			return pagesN(ctx, c, symbol, category, count)
		}()
		if err == nil {
			return bars, server, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", server, err))
	}
	return nil, "", fmt.Errorf("所有通达信服务器均失败：%w", errors.Join(errs...))
}

// FetchXDXR 取除权除息记录。
func FetchXDXR(symbol string, servers []string, timeout time.Duration) ([]tdx.XDXR, error) {
	if tdx.IsUS(symbol) {
		return nil, nil // 长桥K线已前复权
	}
	if tdx.IsFutures(symbol) {
		return nil, nil // 期货没有除权
	}
	var errs []error
	for _, server := range servers {
		server = strings.TrimSpace(server)
		c, err := tdx.Dial(context.Background(), server, timeout)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		x, err := c.XDXRInfo(context.Background(), symbol)
		c.Close()
		if err == nil {
			return x, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

// pages 从最新端向前翻页取全部可得K线（原规格要求使用截止前全部历史）。
func pages(ctx context.Context, c *tdx.Client, symbol string, category uint16) ([]tdx.Bar, error) {
	return pagesN(ctx, c, symbol, category, 65536)
}

func pagesN(ctx context.Context, c *tdx.Client, symbol string, category uint16, limit int) ([]tdx.Bar, error) {
	var ps [][]tdx.Bar
	for start := 0; start < limit && start+tdx.MaxBars <= 65536; start += tdx.MaxBars {
		n := min(tdx.MaxBars, limit-start)
		page, err := c.Bars(ctx, symbol, category, start, n)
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
	var bars []tdx.Bar
	for i := len(ps) - 1; i >= 0; i-- {
		for _, b := range ps[i] {
			if len(bars) > 0 && !b.Time.After(bars[len(bars)-1].Time) {
				return nil, fmt.Errorf("翻页数据重叠或乱序：%s", b.Time.Format("2006-01-02 15:04"))
			}
			bars = append(bars, b)
		}
	}
	// 指数早年存在 OHLC 自相矛盾的K线：只用最后一根矛盾K线之后的连续历史，不修补数据。
	for i := len(bars) - 1; i >= 0; i-- {
		if bars[i].Invalid {
			bars = bars[i+1:]
			break
		}
	}
	return bars, nil
}
