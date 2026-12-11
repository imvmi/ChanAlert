package tdx

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
)

// marketZone：行情时间都是北京时间，与本机时区无关。
var marketZone = time.FixedZone("Asia/Shanghai", 8*3600)

// Bar 是一根不复权K线。分钟线的 Time 是收盘时刻，日线为当日 15:00。
type Bar struct {
	Symbol string    `json:"symbol"`
	Time   time.Time `json:"datetime"`
	Open   float64   `json:"open"`
	High   float64   `json:"high"`
	Low    float64   `json:"low"`
	Close  float64   `json:"close"`
	Volume float64   `json:"volume_raw"`
	Amount float64   `json:"amount"`
	// Invalid：开高低收自相矛盾（只在早年指数数据里出现），由调用方决定如何处理。
	Invalid bool `json:"invalid,omitempty"`
}

// K线类别。
const (
	Category5Min   = 0
	Category15Min  = 1
	Category30Min  = 2
	Category60Min  = 3
	CategoryMinute = 8
	CategoryDaily  = 9
)

// MaxBars 是一次请求最多能取的K线根数。
const MaxBars = 800

// IsIndex 判断是否为指数（上证 000xxx、深证 399xxx）。指数K线每根多 4 字节（涨跌家数）。
func IsIndex(symbol string) bool {
	return len(symbol) == 8 && (symbol[:5] == "sh000" || symbol[:5] == "sz399")
}

// Bars 取不复权K线：从最新一根往前数第 start 根起，取 count 根，按时间从早到晚返回。
// 交易时段内最新一根可能还没走完。
func (c *Client) Bars(ctx context.Context, symbol string, category uint16, start, count int) ([]Bar, error) {
	market, code, err := splitSymbol(symbol)
	if err != nil {
		return nil, err
	}
	if start < 0 || count < 1 || count > MaxBars || start+count > 65536 {
		return nil, errors.New("请求范围无效")
	}
	p := make([]byte, 0, 26)
	p = binary.LittleEndian.AppendUint16(p, market)
	p = append(p, code...)
	p = binary.LittleEndian.AppendUint16(p, category)
	p = binary.LittleEndian.AppendUint16(p, 1) // 周期倍数
	p = binary.LittleEndian.AppendUint16(p, uint16(start))
	p = binary.LittleEndian.AppendUint16(p, uint16(count))
	p = append(p, make([]byte, 10)...) // 复权方式及保留字节：0 即不复权
	body, err := c.call(ctx, cmdBars, 0, p)
	if err != nil {
		return nil, err
	}
	daily := category >= 4 && category != 7 && category != 8
	bars, err := parseBars(body, symbol, count, daily)
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("%s K线：%w", symbol, err)
	}
	return bars, nil
}

// reader 依次读取响应体。
type reader struct {
	b   []byte
	err error
}

func (r *reader) next(n int) []byte {
	if r.err != nil {
		return make([]byte, n)
	}
	if len(r.b) < n {
		r.err = errors.New("响应数据不完整")
		return make([]byte, n)
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

// price 读一个变长有符号整数（价格，单位千分之一元）：
// 第一个字节低 6 位为数值、第 7 位为符号、最高位表示后面还有字节；之后每字节 7 位数值。
func (r *reader) price() float64 {
	first := r.next(1)[0]
	v := int64(first & 0x3f)
	more := first&0x80 != 0
	for shift := 6; more && r.err == nil; shift += 7 {
		if shift > 27 {
			r.err = errors.New("价格字段过长")
			break
		}
		b := r.next(1)[0]
		v |= int64(b&0x7f) << shift
		more = b&0x80 != 0
	}
	if first&0x40 != 0 {
		v = -v
	}
	return float64(v) / 1000
}

func f32(b []byte) float64 { return float64(math.Float32frombits(binary.LittleEndian.Uint32(b))) }

// minuteTime 解析分钟K线的时间：前 2 字节为日期（高 5 位为 2004 年起的年数，低 11 位为 月×100+日），后 2 字节为当日分钟数。
func minuteTime(date, minutes uint32) (time.Time, bool) {
	y, md := int(date>>11)+2004, int(date&0x7ff)
	t := time.Date(y, time.Month(md/100), md%100, int(minutes)/60, int(minutes)%60, 0, 0, marketZone)
	return t, md/100 >= 1 && md/100 <= 12 && md%100 >= 1 && minutes < 1440 && t.Day() == md%100
}

// dayTime 解析 YYYYMMDD 形式的日期，时刻取 15:00。
func dayTime(v uint32) (time.Time, bool) {
	y, m, d := int(v/10000), int(v%10000/100), int(v%100)
	t := time.Date(y, time.Month(m), d, 15, 0, 0, 0, marketZone)
	return t, m >= 1 && m <= 12 && d >= 1 && t.Day() == d && int(t.Month()) == m
}

// parseBars 解析 0x0523 的K线响应：2 字节根数，每根为 4 字节时间、开收高低 4 个变长价格（绝对值）、
// 4 字节成交量和 4 字节成交额（float32），指数再多 4 字节。
func parseBars(body []byte, symbol string, requested int, daily bool) ([]Bar, error) {
	r := &reader{b: body}
	n := int(binary.LittleEndian.Uint16(r.next(2)))
	if r.err != nil || n > requested {
		return nil, fmt.Errorf("K线根数异常：%d", n)
	}
	index := IsIndex(symbol)
	out := make([]Bar, 0, n)
	for i := 0; i < n; i++ {
		stamp := r.next(4)
		var t time.Time
		ok := false
		if daily {
			t, ok = dayTime(binary.LittleEndian.Uint32(stamp))
		} else {
			t, ok = minuteTime(uint32(binary.LittleEndian.Uint16(stamp)), uint32(binary.LittleEndian.Uint16(stamp[2:])))
		}
		open, close, high, low := r.price(), r.price(), r.price(), r.price()
		vol := r.next(8)
		if index {
			r.next(4)
		}
		if r.err != nil {
			return nil, fmt.Errorf("第 %d 根：%w", i, r.err)
		}
		if !ok {
			return nil, fmt.Errorf("第 %d 根时间无效", i)
		}
		b := Bar{Symbol: symbol, Time: t, Open: open, High: high, Low: low, Close: close, Volume: f32(vol), Amount: f32(vol[4:])}
		bad := b.Low <= 0 || b.High < b.Low || b.Open < b.Low || b.Open > b.High || b.Close < b.Low || b.Close > b.High
		amountsOK := b.Volume >= 0 && b.Amount >= 0 && !math.IsInf(b.Volume, 0) && !math.IsInf(b.Amount, 0)
		switch {
		case !amountsOK:
			return nil, fmt.Errorf("第 %d 根成交量无效", i)
		case bad && index && b.Low > 0:
			b.Invalid = true // 早年指数数据偶有开高低收矛盾
		case bad:
			return nil, fmt.Errorf("第 %d 根开高低收无效", i)
		}
		if len(out) > 0 && !t.After(out[len(out)-1].Time) {
			return nil, fmt.Errorf("第 %d 根时间没有递增", i)
		}
		out = append(out, b)
	}
	if len(r.b) != 0 {
		return nil, fmt.Errorf("响应末尾多出 %d 字节", len(r.b))
	}
	return out, nil
}

// splitSymbol 把 sh600000 拆成市场代码（深 0、沪 1、北 2）和 6 位代码。
func splitSymbol(symbol string) (uint16, string, error) {
	if len(symbol) != 8 {
		return 0, "", errors.New("代码须为 sh/sz/bj 加 6 位数字")
	}
	market, ok := map[string]uint16{"sz": 0, "sh": 1, "bj": 2}[symbol[:2]]
	if !ok {
		return 0, "", errors.New("不支持的市场前缀")
	}
	for _, ch := range symbol[2:] {
		if ch < '0' || ch > '9' {
			return 0, "", errors.New("代码须为 6 位数字")
		}
	}
	return market, symbol[2:], nil
}
