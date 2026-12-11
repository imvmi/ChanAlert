package tdx

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net"
	"time"
)

// 通达信扩展行情（期货、港美股等，端口 7727）。报文头与主站相同，只是首字节为 0x01，
// 并需先发送固定的登录报文。协议参考公开的 pytdx / bensema/gotdx（MIT）。
const (
	exLoginCommand = 0x2454
	exBarsCommand  = 0x23ff
	exQuoteCommand = 0x23fa
)

const exLoginPayload = "e5bb1c2fafe525941f32c6e5d53dfb415b734cc9cdbf0ac92021bfdd1eb06d22d008884c1611cb1378f6abd824d899d21f32c6e5d53dfb411f32c6e5d53dfb41a9325ac935dc0837335a16e4ce17c1bb"

// ExHosts 是公开的扩展行情服务器（来自 gotdx 内置列表，可用性会变化）。
var ExHosts = []string{
	"112.74.214.43:7727", "120.25.218.6:7727", "43.139.173.246:7727", "159.75.90.107:7727", "106.52.170.195:7727",
	"175.24.47.69:7727", "139.9.191.175:7727", "150.158.9.199:7727", "150.158.20.127:7727", "49.235.119.116:7727",
	"49.234.13.160:7727", "116.205.143.214:7727", "124.71.223.19:7727", "123.60.173.210:7727", "113.45.175.47:7727",
	"118.89.69.202:7727",
}

// DialEx 连接扩展行情服务器并登录。
func DialEx(ctx context.Context, address string, timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		return nil, errors.New("timeout must be positive")
	}
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	c := &Client{conn: conn, lead: 0x01, timeout: timeout, busy: make(chan struct{}, 1)}
	payload, _ := hex.DecodeString(exLoginPayload)
	if _, err := c.call(ctx, exLoginCommand, 1, payload); err != nil {
		conn.Close()
		return nil, fmt.Errorf("TDX ex login: %w", err)
	}
	return c, nil
}

func exCode(code string) ([9]byte, error) {
	var b [9]byte
	if len(code) == 0 || len(code) > 9 {
		return b, fmt.Errorf("invalid ex code %q", code)
	}
	copy(b[:], code)
	return b, nil
}

// ExBars 取扩展行情K线，从最新一根往前数 start 根开始取 count 根，按时间从早到晚返回。
// period 与主站相同：0=5分钟 1=15分钟 2=30分钟 3=60分钟 4=日线 7/8=1分钟 9=日线。
// 期货的 Volume 为成交量（手），Amount 字段存持仓量。
func (c *Client) ExBars(ctx context.Context, market uint8, code string, period uint16, start uint32, count uint16) ([]Bar, error) {
	cb, err := exCode(code)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, 0, 20)
	payload = append(payload, market)
	payload = append(payload, cb[:]...)
	payload = binary.LittleEndian.AppendUint16(payload, period)
	payload = binary.LittleEndian.AppendUint16(payload, 1)
	payload = binary.LittleEndian.AppendUint32(payload, start)
	payload = binary.LittleEndian.AppendUint16(payload, count)
	body, err := c.call(ctx, exBarsCommand, 1, payload)
	if err != nil {
		return nil, err
	}
	if len(body) < 20 {
		return nil, fmt.Errorf("short ex bars response: %d bytes", len(body))
	}
	n := int(binary.LittleEndian.Uint16(body[18:20]))
	minute := period < 4 || period == 7 || period == 8
	out := make([]Bar, 0, n)
	pos := 20
	f32 := func(p int) float64 { return float64(math.Float32frombits(binary.LittleEndian.Uint32(body[p:]))) }
	for i := 0; i < n; i++ {
		if pos+32 > len(body) {
			return nil, fmt.Errorf("truncated ex bar %d", i)
		}
		num := binary.LittleEndian.Uint32(body[pos:])
		var t time.Time
		if minute {
			zip := num & 0xffff
			y, md, mins := int(zip>>11)+2004, int(zip&0x7ff), int(num>>16)
			t = time.Date(y, time.Month(md/100), md%100, mins/60, mins%60, 0, 0, marketZone)
		} else {
			t = time.Date(int(num/10000), time.Month(num%10000/100), int(num%100), 15, 0, 0, 0, marketZone)
		}
		b := Bar{Symbol: code, Time: t, Open: f32(pos + 4), High: f32(pos + 8), Low: f32(pos + 12), Close: f32(pos + 16),
			Amount: float64(binary.LittleEndian.Uint32(body[pos+20:])), Volume: float64(binary.LittleEndian.Uint32(body[pos+24:]))}
		if t.Year() < 1990 || t.Year() > time.Now().Year()+1 || !(b.High >= b.Low) {
			b.Invalid = true
		}
		out = append(out, b)
		pos += 32
	}
	return out, nil
}

// ExQuote 是扩展行情的实时报价（期货）。
type ExQuote struct {
	Code                      string
	PreClose, Open, High, Low float64
	Price                     float64
	Volume, OpenInterest      uint32
	Bid1, Ask1                float64
	BidVol1, AskVol1          uint32
}

// ExQuote 取单个合约的实时报价。
func (c *Client) ExQuote(ctx context.Context, market uint8, code string) (*ExQuote, error) {
	cb, err := exCode(code)
	if err != nil {
		return nil, err
	}
	body, err := c.call(ctx, exQuoteCommand, 1, append([]byte{market}, cb[:]...))
	if err != nil {
		return nil, err
	}
	if len(body) < 14+136 {
		return nil, fmt.Errorf("short ex quote response: %d bytes", len(body))
	}
	p := 14
	f := func(i int) float64 { return float64(math.Float32frombits(binary.LittleEndian.Uint32(body[p+4*i:]))) }
	u := func(i int) uint32 { return binary.LittleEndian.Uint32(body[p+4*i:]) }
	return &ExQuote{Code: code, PreClose: f(0), Open: f(1), High: f(2), Low: f(3), Price: f(4), Volume: u(7), OpenInterest: u(13),
		Bid1: f(14), BidVol1: u(19), Ask1: f(24), AskVol1: u(29)}, nil
}
