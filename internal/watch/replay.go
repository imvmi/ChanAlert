package watch

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/market"
	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

// Replay 在 base 已 Load 的数据上，按 [from, to] 内每根次周期K线的时刻逐步重演 Step。
// baseline 在起点前建立（不产生事件）；emit 收到每个事件；progress(done, total) 可为 nil。
func Replay(ctx context.Context, base *Watcher, from, to string, emit func(Event), progress func(int, int)) (*Analysis, error) {
	if to == "" {
		to = market.LastCompleteDay(time.Now())
	}
	var times []time.Time
	for _, b := range base.sub {
		d := b.Time.Format("2006-01-02")
		if d >= from && d <= to {
			times = append(times, b.Time)
		}
	}
	if len(times) == 0 {
		return nil, fmt.Errorf("回放区间内没有%sK线（已加载的从 %s 开始）", PeriodName(base.cfg.Sub), firstDay(base.sub))
	}
	start := times[0].Add(-time.Duration(base.cfg.Sub) * time.Minute)
	v := base.Truncate(start)
	_, base0, err := v.StepVirtual(ctx, start)
	if err != nil {
		return nil, err
	}
	base.Adopt(v)
	for i, t := range times {
		if err := ctx.Err(); err != nil {
			return base0, err
		}
		v := base.Truncate(t)
		events, _, err := v.StepVirtual(ctx, t)
		if err != nil {
			continue
		}
		base.Adopt(v)
		for _, e := range events {
			emit(e)
		}
		if progress != nil {
			progress(i+1, len(times))
		}
	}
	return base0, nil
}

func firstDay(bars []tdx.Bar) string {
	if len(bars) == 0 {
		return "-"
	}
	return bars[0].Time.Format("2006-01-02")
}

// NextPollFor 计算到下一次轮询的等待：每根次周期 K 线收盘后 15 秒拉取，按品种所在市场的交易时段和休市日跳过
// 非交易时间（A股/指数按沪深交易日，期货按品种日盘、夜盘和节假日，美股按美东常规时段和 NYSE 休市日）。
func NextPollFor(now time.Time, interval time.Duration, symbol string) time.Duration {
	inSession := tdx.CNSession
	switch {
	case tdx.IsUS(symbol):
		inSession = tdx.USSession
	case tdx.IsFutures(symbol):
		inSession = func(t time.Time) bool { return tdx.FuturesSessionFor(symbol, t) }
	}
	next := now.In(Beijing).Truncate(interval).Add(interval + 15*time.Second)
	for i := 0; i < 30*24*60; i++ {
		if inSession(next) {
			return next.Sub(now)
		}
		next = next.Add(interval)
	}
	return interval
}

// Normalize 把 600000 / SH600000 等写法规范成 sh600000；不支持的代码返回错误。
func Normalize(s string) (string, error) {
	if u := strings.ToUpper(strings.TrimSpace(s)); tdx.IsFutures(u) {
		return u, nil
	}
	if u, ok := tdx.USSymbol(s); ok && !strings.ContainsAny(s, "0123456789") {
		return u, nil // 美股：AAPL / US.AAPL
	}
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) == 6 {
		switch s[0] {
		case '6':
			s = "sh" + s
		case '0', '3':
			s = "sz" + s
		}
	}
	if !market.Supported(s) {
		return "", fmt.Errorf("不支持的代码 %q：支持沪深主板/创业板股票（sh60/sz00/sz30）、指数（sh000/sz399，须带前缀）、期货合约（如 M2705、SR2705、ML8 主连）和美股（如 AAPL、US.BRK.B）", s)
	}
	return s, nil
}
