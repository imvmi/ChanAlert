package market

import (
	"fmt"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

// Beijing 是北京时间。
var Beijing = time.FixedZone("Asia/Shanghai", 8*3600)

// Day 表示日线周期（以一天的分钟数表示，便于比较大小）。
const Day = 1440

// SessionEnds 返回 A 股某个分钟周期每天各根K线的收盘时刻（上午 09:30–11:30、下午 13:00–15:00 分别切分）。
func SessionEnds(p int) []string {
	if p == Day {
		return []string{"15:00:00"}
	}
	if p <= 0 || 120%p != 0 {
		return nil
	}
	var out []string
	for _, open := range []int{9*60 + 30, 13 * 60} {
		for m := open + p; m <= open+120; m += p {
			out = append(out, fmt.Sprintf("%02d:%02d:00", m/60, m%60))
		}
	}
	return out
}

// LastCompleteDay 返回 now 时已经收盘的最近一个日历日（北京时间 15:00 前为前一天）。
// 是否为交易日由调用方按实际日线判断。
func LastCompleteDay(now time.Time) string {
	t := now.In(Beijing)
	if t.Hour() < 15 {
		t = t.AddDate(0, 0, -1)
	}
	return t.Format("2006-01-02")
}

// Supported 判断代码是否受支持：沪深主板、创业板、指数、期货、美股。
func Supported(symbol string) bool {
	if tdx.IsIndex(symbol) || tdx.IsFutures(symbol) || tdx.IsUS(symbol) {
		return true
	}
	if len(symbol) != 8 || strings.Trim(symbol[2:], "0123456789") != "" {
		return false
	}
	return strings.HasPrefix(symbol, "sh60") || strings.HasPrefix(symbol, "sz00") || strings.HasPrefix(symbol, "sz30")
}
