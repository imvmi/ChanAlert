package market

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/longbridge/openapi-go/config"
	"github.com/longbridge/openapi-go/quote"
	"github.com/shopspring/decimal"

	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

// 长桥 OpenAPI 美股行情（US LV1 实时，前复权含分红）。美股只用长桥：通达信扩展行情的美股
// 延时约 15 分钟，不作备用；未配置凭证或长桥出错时直接报错。
//
// 凭证在界面“设置 → 数据源”里填写（存本地数据库，经 LongbridgeCreds 读取）；
// 也可以直接设环境变量 LONGBRIDGE_APP_KEY / LONGBRIDGE_APP_SECRET / LONGBRIDGE_ACCESS_TOKEN。
// 接入点默认是海外（openapi*.longbridge.com）。在国内网络里海外接入点的长连接可能被掐断，
// 这时在界面里选“国内”（openapi*.longbridge.cn），或设环境变量 LONGPORT_REGION=cn（长桥 SDK 读的变量）。

type lbCreds struct{ AppKey, AppSecret, AccessToken string }

var lb struct {
	mu sync.Mutex // 串行化建连和取数（长桥每账号一条行情长连接，限频 10 次/秒）
	qc *quote.QuoteContext
}

// LongbridgeCreds 返回界面里配置的长桥凭证（由程序启动时接上数据库）；都为空时读环境变量。
var LongbridgeCreds = func() (appKey, appSecret, accessToken string) { return "", "", "" }

// LongbridgeRegion 返回界面里选的接入点：cn 为国内，空为跟随环境变量 LONGPORT_REGION（默认海外）。
var LongbridgeRegion = func() string { return "" }

// 国内接入点（与长桥 SDK 里的一致）。
const (
	lbCNHttp  = "https://openapi.longbridge.cn"
	lbCNQuote = "wss://openapi-quote.longbridge.cn"
	lbCNTrade = "wss://openapi-trade.longbridge.cn"
)

func lbLoadCreds() (*lbCreds, bool) {
	c := &lbCreds{}
	c.AppKey, c.AppSecret, c.AccessToken = LongbridgeCreds()
	if c.AppKey == "" && c.AppSecret == "" && c.AccessToken == "" {
		c.AppKey, c.AppSecret, c.AccessToken = os.Getenv("LONGBRIDGE_APP_KEY"), os.Getenv("LONGBRIDGE_APP_SECRET"), os.Getenv("LONGBRIDGE_ACCESS_TOKEN")
	}
	return c, c.AppKey != "" && c.AppSecret != "" && c.AccessToken != ""
}

// ResetLongbridge 断开现有长桥连接，下次取数按新凭证重连（界面改了凭证后调用）。
func ResetLongbridge() {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	if lb.qc != nil {
		lb.qc.Close()
		lb.qc = nil
	}
}

// LongbridgeConfigured 报告是否配置了长桥凭证。
func LongbridgeConfigured() bool {
	_, ok := lbLoadCreds()
	return ok
}

// lbContext 返回进程内共享的长桥行情连接；调用方须持有 lb.mu。建连失败不缓存，下次再试
// （补填或更新凭证后无需重启）。
func lbContext() (*quote.QuoteContext, error) {
	if lb.qc != nil {
		return lb.qc, nil
	}
	c, ok := lbLoadCreds()
	if !ok {
		return nil, fmt.Errorf("美股行情需要长桥凭证：请在“设置 → 数据源”里填写")
	}
	cfg, err := config.New(config.WithConfigKey(c.AppKey, c.AppSecret, c.AccessToken))
	if err != nil {
		return nil, fmt.Errorf("长桥配置：%w", err)
	}
	if LongbridgeRegion() == "cn" {
		cfg.HttpURL, cfg.QuoteUrl, cfg.TradeUrl = lbCNHttp, lbCNQuote, lbCNTrade
	}
	qc, err := quote.NewFromCfg(cfg)
	if err != nil {
		return nil, fmt.Errorf("长桥行情连接（凭证是否过期？）：%w", err)
	}
	lb.qc = qc
	return qc, nil
}

func lbPeriod(category uint16) (quote.Period, time.Duration, error) {
	switch category {
	case tdx.Category5Min:
		return quote.PeriodFiveMinute, 5 * time.Minute, nil
	case tdx.Category30Min:
		return quote.PeriodThirtyMinute, 30 * time.Minute, nil
	case tdx.CategoryMinute:
		return quote.PeriodOneMinute, time.Minute, nil
	case tdx.CategoryDaily:
		return quote.PeriodDay, 0, nil
	}
	return 0, 0, fmt.Errorf("长桥：不支持的K线类别 %d", category)
}

const lbPage = 1000

// fetchLongbridge 取美股K线（前复权、仅常规时段），时刻转为与通达信美股相同的内部口径：
// 美东交易日 + 美东墙上时刻（分钟K线标收盘时刻 09:35…16:00），日线为当日 15:00。
func fetchLongbridge(symbol string, categories []uint16, limits []int) ([][]tdx.Bar, string, error) {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	qc, err := lbContext()
	if err != nil {
		return nil, "", err
	}
	code := tdx.ExCode(symbol) + ".US"
	var res [][]tdx.Bar
	for i, cat := range categories {
		period, step, err := lbPeriod(cat)
		if err != nil {
			return nil, "", err
		}
		bars, err := lbPages(qc, code, period, step, limits[i])
		if err != nil {
			return nil, "", fmt.Errorf("长桥 %s：%w", code, err)
		}
		if len(bars) == 0 {
			return nil, "", fmt.Errorf("长桥 %s 没有K线数据（代码是否正确？是否开通美股行情权限？）", code)
		}
		res = append(res, bars)
	}
	return res, "longbridge", nil
}

func lbPages(qc *quote.QuoteContext, code string, period quote.Period, step time.Duration, limit int) ([]tdx.Bar, error) {
	ctx := context.Background()
	seen := map[int64]*quote.Candlestick{}
	var before *time.Time
	for len(seen) < limit {
		n := int32(min(lbPage, limit-len(seen)))
		var page []*quote.Candlestick
		var err error
		if before == nil {
			page, err = qc.Candlesticks(ctx, code, period, n, quote.AdjustTypeForward)
		} else {
			page, err = qc.HistoryCandlesticksByOffset(ctx, code, period, quote.AdjustTypeForward, false, before, n)
		}
		if err != nil {
			return nil, err
		}
		added := 0
		oldest := int64(0)
		for _, c := range page {
			if _, ok := seen[c.Timestamp]; !ok {
				seen[c.Timestamp] = c
				added++
			}
			if oldest == 0 || c.Timestamp < oldest {
				oldest = c.Timestamp
			}
		}
		if added == 0 || len(page) < int(n)/2 {
			break
		}
		t := time.Unix(oldest, 0).In(tdx.NewYork)
		before = &t
	}
	keys := make([]int64, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	if len(keys) > limit {
		keys = keys[len(keys)-limit:]
	}
	// 分钟K线：长桥时间戳若是K线起点（出现 09:30 的K线），统一加一个周期改为收盘时刻。
	shift := time.Duration(0)
	if step > 0 {
		for _, k := range keys {
			if time.Unix(k, 0).In(tdx.NewYork).Format("15:04") == "09:30" {
				shift = step
				break
			}
		}
	}
	dayZone := lbDayZone(keys)
	out := make([]tdx.Bar, 0, len(keys))
	for _, k := range keys {
		c := seen[k]
		t := tdx.USNow(time.Unix(k, 0).Add(shift))
		if step == 0 {
			d := time.Unix(k, 0).In(dayZone)
			t = tdx.USNow(time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, tdx.NewYork))
			t = time.Date(t.Year(), t.Month(), t.Day(), 15, 0, 0, 0, t.Location())
		}
		b := tdx.Bar{Symbol: code, Time: t, Volume: float64(c.Volume)}
		b.Open, b.High, b.Low, b.Close = dec(c.Open), dec(c.High), dec(c.Low), dec(c.Close)
		// 长桥偶有个别K线开盘价略超出高低点（如 AAPL 2026-05-27 10:00 的 30 分钟线开盘比最低低 0.05），
		// 引擎会拒绝整段数据，这里把高低点扩到包住开收盘。
		b.High, b.Low = max(b.High, b.Open, b.Close), min(b.Low, b.Open, b.Close)
		if c.Turnover != nil {
			b.Amount = c.Turnover.InexactFloat64()
		}
		out = append(out, b)
	}
	return out, nil
}

// lbDayZone 判断日线时间戳按哪个时区取日期：选第一个让所有日期都落在周一至周五的时区
// （长桥文档未写明日线时间戳的口径，这样不依赖它是美东零点、UTC 零点还是收盘时刻）。
func lbDayZone(keys []int64) *time.Location {
	for _, z := range []*time.Location{tdx.NewYork, time.UTC, time.FixedZone("HKT", 8*3600)} {
		ok := true
		for _, k := range keys {
			if wd := time.Unix(k, 0).In(z).Weekday(); wd == time.Saturday || wd == time.Sunday {
				ok = false
				break
			}
		}
		if ok {
			return z
		}
	}
	return tdx.NewYork
}

func dec(d *decimal.Decimal) float64 {
	if d == nil {
		return 0
	}
	return d.InexactFloat64()
}

// LongbridgeCheck 是“测试连接”的结果。
type LongbridgeCheck struct {
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	Expires  string `json:"expires,omitempty"`  // Access Token 到期时间（北京时间），解析不出为空
	DaysLeft int    `json:"daysLeft,omitempty"` // 剩余天数（向下取整）
	Expired  bool   `json:"expired,omitempty"`
	Quote    string `json:"quote,omitempty"` // 测试取到的报价，如 AAPL 195.27
}

// tokenExpiry 从 Access Token（JWT，前面可能有 hk_m_ 之类的区域前缀）里读 exp，不校验签名。
func tokenExpiry(token string) (time.Time, bool) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	seg := strings.NewReplacer("+", "-", "/", "_").Replace(strings.TrimRight(parts[1], "="))
	b, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return time.Time{}, false
	}
	var c struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(b, &c) != nil || c.Exp == 0 {
		return time.Time{}, false
	}
	return time.Unix(c.Exp, 0), true
}

// TestLongbridge 读出 Token 到期时间，并实际取一次 AAPL 报价验证凭证可用。
func TestLongbridge(ctx context.Context) LongbridgeCheck {
	var r LongbridgeCheck
	c, ok := lbLoadCreds()
	if !ok {
		r.Error = "还没有填写长桥凭证"
		return r
	}
	if exp, ok := tokenExpiry(c.AccessToken); ok {
		bj := time.FixedZone("CST", 8*3600)
		r.Expires = exp.In(bj).Format("2006-01-02 15:04")
		left := time.Until(exp)
		r.Expired = left <= 0
		if left > 0 {
			r.DaysLeft = int(left.Hours() / 24)
		}
	}
	ResetLongbridge() // 按当前凭证重新建连
	lb.mu.Lock()
	defer lb.mu.Unlock()
	qc, err := lbContext()
	if err != nil {
		r.Error = err.Error()
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	qs, err := qc.Quote(ctx, []string{"AAPL.US"})
	if err != nil {
		r.Error = "取报价失败：" + err.Error()
		return r
	}
	r.OK = true
	if len(qs) > 0 && qs[0].LastDone != nil {
		r.Quote = "AAPL " + qs[0].LastDone.String()
	}
	return r
}

// LongbridgeExpiry 返回当前 Access Token 的到期时间（北京时间）和剩余天数；读不出时 ok=false。
func LongbridgeExpiry() (expires string, daysLeft int, ok bool) {
	c, set := lbLoadCreds()
	if !set {
		return "", 0, false
	}
	exp, ok := tokenExpiry(c.AccessToken)
	if !ok {
		return "", 0, false
	}
	return exp.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04"), int(time.Until(exp).Hours() / 24), true
}
