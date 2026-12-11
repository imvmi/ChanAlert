package market

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

// 品种名称：A股和指数取通达信证券列表（一次取全市场，进程内缓存），期货用内置品种名，
// 美股取长桥静态信息（中文名，没有则英文名）。

var names struct {
	mu     sync.Mutex
	loaded map[uint16]map[string]string // 市场 → 代码 → 名称
}

// Name 返回品种的中文名称；取不到时返回空字符串和原因。
func Name(symbol string, servers []string, timeout time.Duration) (string, error) {
	switch {
	case tdx.IsUS(symbol):
		return usName(symbol)
	case tdx.IsFutures(symbol):
		return tdx.FuturesName(symbol), nil
	}
	if len(symbol) != 8 {
		return "", fmt.Errorf("不认识的代码 %s", symbol)
	}
	var market uint16
	switch symbol[:2] {
	case "sz":
		market = 0
	case "sh":
		market = 1
	default:
		return "", fmt.Errorf("不认识的市场 %s", symbol)
	}
	names.mu.Lock()
	defer names.mu.Unlock()
	if names.loaded == nil {
		names.loaded = map[uint16]map[string]string{}
	}
	if names.loaded[market] == nil {
		m, err := loadSecurityList(market, servers, timeout)
		if err != nil {
			return "", err
		}
		names.loaded[market] = m
	}
	return names.loaded[market][symbol[2:]], nil
}

func loadSecurityList(market uint16, servers []string, timeout time.Duration) (map[string]string, error) {
	var errs []string
	for _, server := range servers {
		c, err := tdx.Dial(context.Background(), strings.TrimSpace(server), timeout)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		out := map[string]string{}
		for start := 0; start < 60000; {
			page, err := c.SecurityList(context.Background(), market, start)
			if err != nil {
				errs = append(errs, err.Error())
				out = nil
				break
			}
			for _, s := range page {
				out[s.Code] = s.Name
			}
			if len(page) < 1000 {
				break
			}
			start += len(page)
		}
		c.Close()
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, fmt.Errorf("取证券列表失败：%s", strings.Join(errs, "；"))
}

func usName(symbol string) (string, error) {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	qc, err := lbContext()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	infos, err := qc.StaticInfo(ctx, []string{tdx.ExCode(symbol) + ".US"})
	if err != nil || len(infos) == 0 {
		return "", fmt.Errorf("长桥取名称失败：%v", err)
	}
	if n := strings.TrimSpace(infos[0].NameCn); n != "" {
		return n, nil
	}
	return strings.TrimSpace(infos[0].NameEn), nil
}
