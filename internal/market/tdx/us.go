package tdx

import (
	"regexp"
	"strings"
	"time"
)

// 美股（通达信扩展行情市场 74）。代码在内部写作 US.AAPL，向服务器请求时去掉前缀。
//
// 通达信美股分钟K线的标签是“美国交易日日期 + 北京时间时刻”（如 12-09 22:35 … 12-09 05:00
// 都属于美东 12-09 这一交易日）。这里统一转成“美东交易日 + 美东时刻”（09:35 … 16:00，夏令时
// 自动处理），仍放在 marketZone 里当作墙上时刻使用，这样同一交易日的K线按时间自然排序，
// 交易时段从数据推出，显示时也直接是美东时间。

const USMarket uint8 = 74

var usRe = regexp.MustCompile(`^US\.([A-Z][A-Z0-9.\-]{0,8})$`)

// NewYork 是美股交易所所在时区。
var NewYork = func() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	return loc
}()

// IsUS 判断是否为美股代码（US.AAPL）。
func IsUS(symbol string) bool { return usRe.MatchString(symbol) }

// ExCode 返回扩展行情里的证券代码（美股去掉 US. 前缀，期货原样）。
func ExCode(symbol string) string {
	if m := usRe.FindStringSubmatch(symbol); m != nil {
		return m[1]
	}
	return symbol
}

// USSymbol 把 AAPL、us.aapl、AAPL.US 等写法规范成 US.AAPL；不像美股代码时 ok=false。
func USSymbol(s string) (string, bool) {
	u := strings.ToUpper(strings.TrimSpace(s))
	u = strings.TrimSuffix(u, ".US")
	if !strings.HasPrefix(u, "US.") {
		u = "US." + u
	}
	return u, usRe.MatchString(u)
}

// USLabel 把通达信美股分钟K线标签（美国交易日 + 北京时刻）转为美东墙上时刻（日期不变）。
func USLabel(t time.Time) time.Time {
	t = t.In(marketZone)
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, marketZone)
	if t.Hour() < 12 { // 北京凌晨属于前一晚开盘的美国交易日
		d = d.AddDate(0, 0, 1)
	}
	real := time.Date(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), t.Second(), 0, marketZone).In(NewYork)
	return time.Date(real.Year(), real.Month(), real.Day(), real.Hour(), real.Minute(), real.Second(), 0, marketZone)
}

// USNow 把真实时刻转为内部时刻（美东墙上时刻）。
func USNow(real time.Time) time.Time {
	r := real.In(NewYork)
	return time.Date(r.Year(), r.Month(), r.Day(), r.Hour(), r.Minute(), r.Second(), r.Nanosecond(), marketZone)
}

// USSession 判断真实时刻是否在美股常规交易时段内（美东工作日 09:30–16:00，跳过 NYSE 休市日）。
func USSession(real time.Time) bool {
	r := real.In(NewYork)
	if wd := r.Weekday(); wd == time.Saturday || wd == time.Sunday || USHoliday(r) {
		return false
	}
	hm := r.Format("15:04")
	return hm > "09:30" && hm <= "16:01"
}
