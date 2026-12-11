package tdx

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"
)

// XDXR 是一条除权除息记录。类别 1 的数值都按每 10 股计：分红（元）、配股价、送转股、配股；
// 类别 11、12 为扩缩股，Suogu 是比例。
type XDXR struct {
	Date        time.Time
	Category    int
	Fenhong     float64
	Peigujia    float64
	Songzhuangu float64
	Peigu       float64
	Suogu       float64
}

// XDXRInfo 取一只股票的全部除权除息记录。
// 响应：前 9 字节为市场和代码，之后 2 字节条数，每条 29 字节：
// 市场、代码（8 字节）、日期 YYYYMMDD（4）、类别（1）、4 个 float32 数值（16）。
func (c *Client) XDXRInfo(ctx context.Context, symbol string) ([]XDXR, error) {
	market, code, err := splitSymbol(symbol)
	if err != nil {
		return nil, err
	}
	p := []byte{1, 0, byte(market)}
	p = append(p, code...)
	body, err := c.call(ctx, cmdXDXR, 1, p)
	if err != nil {
		return nil, err
	}
	if len(body) < 11 {
		return nil, nil
	}
	n := int(binary.LittleEndian.Uint16(body[9:]))
	if len(body) != 11+29*n {
		c.Close()
		return nil, fmt.Errorf("%s 除权记录长度 %d 与条数 %d 不符", symbol, len(body), n)
	}
	out := make([]XDXR, 0, n)
	for i := range n {
		rec := body[11+29*i : 11+29*(i+1)]
		d := binary.LittleEndian.Uint32(rec[8:])
		t := time.Date(int(d/10000), time.Month(d%10000/100), int(d%100), 0, 0, 0, 0, marketZone)
		x := XDXR{Date: t, Category: int(rec[12])}
		v := rec[13:]
		switch x.Category {
		case 1:
			x.Fenhong, x.Peigujia, x.Songzhuangu, x.Peigu = f32(v), f32(v[4:]), f32(v[8:]), f32(v[12:])
		case 11, 12:
			x.Suogu = f32(v[8:])
		}
		out = append(out, x)
	}
	return out, nil
}
