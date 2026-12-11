package market

import (
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

// 行情本地缓存：K线存在 Cache（本地数据库），按代码、周期类别、时间为键。
//
//   - 启动时先读缓存，再从行情源拉最新一段（不够衔接就逐步加大），与缓存重叠的部分逐根核对。
//   - 重叠部分的价格对不上（美股长桥是前复权，除权除息后历史价格整体变化；或数据源修正），
//     就丢掉缓存整体重拉。A股、指数、期货缓存的是不复权原始价，复权在计算时按除权记录现算，
//     所以除权不影响缓存。
//   - 运行中每次增量拉取的K线也并入缓存，重启时只需补拉停机期间缺的部分。

// BarStore 是K线缓存的存储（由 internal/store 实现）。
type BarStore interface {
	LoadBars(symbol string, category uint16, since int64) ([]tdx.Bar, error)
	LastBars(symbol string, category uint16, n int) ([]tdx.Bar, int, error)
	PutBars(symbol string, category uint16, bars []tdx.Bar, replace bool) error
	DropBars(symbol string, category uint16) error
}

var (
	// Cache 为 nil 时不用缓存（命令行工具默认如此）。
	Cache BarStore
	// CacheEnabled 返回当前是否启用缓存（界面设置里的开关）。
	CacheEnabled = func() bool { return true }
)

// CacheOn 报告本次是否走缓存。
func CacheOn() bool { return Cache != nil && CacheEnabled() }

var cacheMu sync.Mutex

func readCache(symbol string, category uint16) []tdx.Bar {
	bars, _ := Cache.LoadBars(symbol, category, 0)
	return bars
}

// mergeBars 用 fresh 覆盖 old 中同一时刻及之后的K线。
func mergeBars(old, fresh []tdx.Bar) []tdx.Bar {
	if len(fresh) == 0 {
		return old
	}
	out := make([]tdx.Bar, 0, len(old)+len(fresh))
	for _, b := range old {
		if b.Time.Before(fresh[0].Time) {
			out = append(out, b)
		}
	}
	return append(out, fresh...)
}

func samePrice(a, b float64) bool { return math.Abs(a-b) <= 1e-6*math.Max(1, math.Abs(a)) }

// consistent 核对 fresh 与缓存重叠的K线（不含缓存最后一根，它可能是当时还没走完的K线）。
func consistent(old, fresh []tdx.Bar) bool {
	byTime := make(map[int64]tdx.Bar, len(fresh)) // 用 Unix 秒作键：解码出的 time.Time 时区指针不同，不能直接当 map 键
	for _, b := range fresh {
		byTime[b.Time.Unix()] = b
	}
	for _, o := range old[:len(old)-1] {
		f, ok := byTime[o.Time.Unix()]
		if !ok {
			continue
		}
		if !samePrice(o.Open, f.Open) || !samePrice(o.High, f.High) || !samePrice(o.Low, f.Low) || !samePrice(o.Close, f.Close) {
			return false
		}
	}
	return true
}

// CachedBars 同 FetchBars（返回最新 count 根），但先读本地缓存，只补拉缺的部分。
// 第二个返回值是数据源服务器；第三个说明本次怎么取的（全量 / 增量 N 根 / 缓存失效重拉），用于日志。
func CachedBars(symbol string, servers []string, timeout time.Duration, category uint16, count int) ([]tdx.Bar, string, string, error) {
	if !CacheOn() {
		bars, server, err := FetchBars(symbol, servers, timeout, category, count)
		return bars, server, "未启用缓存", err
	}
	cacheMu.Lock()
	old := readCache(symbol, category)
	cacheMu.Unlock()
	full := func(why string) ([]tdx.Bar, string, string, error) {
		bars, server, err := FetchBars(symbol, servers, timeout, category, count)
		if err != nil {
			return nil, "", "", err
		}
		cacheMu.Lock()
		werr := Cache.PutBars(symbol, category, bars, true)
		cacheMu.Unlock()
		if werr != nil {
			why += "（写缓存失败：" + werr.Error() + "）"
		}
		return bars, server, why, nil
	}
	if len(old) < 2 {
		return full("全量拉取")
	}
	last := old[len(old)-2].Time // 倒数第二根：一定是已走完的
	var fresh []tdx.Bar
	var server string
	for k := 200; ; k *= 4 {
		k = min(k, count)
		var err error
		fresh, server, err = FetchBars(symbol, servers, timeout, category, k)
		if err != nil {
			return nil, "", "", err
		}
		if len(fresh) == 0 || !fresh[0].Time.After(last) || len(fresh) < k { // 已与缓存衔接，或数据源已给尽
			break
		}
		if k >= count {
			break
		}
	}
	if len(fresh) == 0 {
		return tail(old, count), server, "数据源无新数据，用缓存", nil
	}
	if fresh[0].Time.After(last) && len(fresh) >= count { // 拉满 count 仍衔接不上：直接用新数据
		return full("缓存太旧，全量拉取")
	}
	if !consistent(old, fresh) {
		return full("缓存与数据源不一致（可能除权或数据修正），全量重拉")
	}
	merged := mergeBars(old, fresh)
	cacheMu.Lock()
	werr := Cache.PutBars(symbol, category, fresh, false)
	cacheMu.Unlock()
	why := fmt.Sprintf("缓存 %d 根 + 补拉 %d 根", len(old), len(fresh))
	if werr != nil {
		why += "（写缓存失败：" + werr.Error() + "）"
	}
	return tail(merged, count), server, why, nil
}

// SaveBars 把运行中增量拉到的K线并入缓存（失败只影响下次启动速度，不影响监控）。
func SaveBars(symbol string, category uint16, fresh []tdx.Bar) error {
	if !CacheOn() || len(fresh) == 0 {
		return nil
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	old, total, err := Cache.LastBars(symbol, category, len(fresh)+2)
	if err != nil || total == 0 {
		return err // 还没有完整历史的缓存，不用零散数据建缓存
	}
	if fresh[0].Time.After(old[len(old)-1].Time) {
		return nil // 中间有缺口，留给下次启动补拉
	}
	if !consistent(old, fresh) {
		return Cache.DropBars(symbol, category) // 价格对不上：作废，下次启动全量拉
	}
	return Cache.PutBars(symbol, category, fresh, false)
}

func tail(b []tdx.Bar, n int) []tdx.Bar {
	if len(b) > n {
		return b[len(b)-n:]
	}
	return b
}
