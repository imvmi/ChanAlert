package tdx

import (
	"regexp"
	"strings"
	"time"
)

// 期货合约代码：品种字母 + 4 位年月（如 M2705、SR2705），或主连 ML8 / 指数 ML9。
var futuresRe = regexp.MustCompile(`^([A-Z]{1,2})(\d{4}|L8|L9)$`)

var futuresMarkets = map[uint8]string{
	29: "A B M Y P C CS JD L V PP J JM I EG EB PG RR LH LG BZ",        // 大连商品交易所
	30: "CU AL ZN PB NI SN AU AG RB WR HC FU BU RU SP SS AO BR AD OP", // 上海期货交易所
	28: "SR CF TA MA FG RM OI ZC SF SM AP CJ UR SA PF PK CY PX SH PR", // 郑州商品交易所
	47: "IF IH IC IM T TF TS TL",                                      // 中国金融期货交易所
	66: "SI LC PS",                                                    // 广州期货交易所
}

var futuresProduct = func() map[string]uint8 {
	m := map[string]uint8{}
	for market, list := range futuresMarkets {
		for _, p := range strings.Fields(list) {
			m[p] = market
		}
	}
	return m
}()

// FuturesMarket 返回期货合约在扩展行情里的市场编号；不是已知品种的期货合约时 ok=false。
// 美股（US.AAPL）同样走扩展行情，这里一并返回市场 74，其余流程与期货共用。
func FuturesMarket(symbol string) (market uint8, ok bool) {
	if IsUS(symbol) {
		return USMarket, true
	}
	m := futuresRe.FindStringSubmatch(symbol)
	if m == nil {
		return 0, false
	}
	market, ok = futuresProduct[m[1]]
	return market, ok
}

// IsFutures 判断代码是否为期货合约（大写，如 M2705）。
func IsFutures(symbol string) bool {
	_, ok := FuturesMarket(symbol)
	return ok
}

// 期货夜盘K线在通达信里按“所属交易日”标日期（如 12-09 晚 21:30 的K线标为 12-10 21:30），
// 时间上排在当日日盘之前。为让同一交易日内的K线按时间排序、日线可按日期聚合，内部把夜盘
// 时刻映射到凌晨：20 点→02、21→03、22→04、23→05、0→06、1→07、2→08。展示时再映射回去。

// VirtualLabel 把通达信期货分钟K线标签（交易日日期 + 实际时刻）转为内部时刻。
func VirtualLabel(t time.Time) time.Time {
	switch h := t.Hour(); {
	case h >= 20:
		return t.Add(-18 * time.Hour)
	case h < 3:
		return t.Add(6 * time.Hour)
	}
	return t
}

// VirtualNow 把真实时刻转为内部时刻（交易日 + 映射后的时刻）。
func VirtualNow(real time.Time) time.Time {
	t := real.In(marketZone)
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, marketZone)
	switch h := t.Hour(); {
	case h >= 20: // 夜盘属于下一个交易日
		return nextWeekday(d).Add(time.Duration(h-18)*time.Hour + time.Duration(t.Minute())*time.Minute + time.Duration(t.Second())*time.Second)
	case h < 3: // 凌晨属于前一晚开始的交易日
		return nextWeekday(d.AddDate(0, 0, -1)).Add(time.Duration(h+6)*time.Hour + time.Duration(t.Minute())*time.Minute + time.Duration(t.Second())*time.Second)
	case h < 9: // 夜盘已结束、日盘未开始
		if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
			d = nextWeekday(d)
		}
		return d.Add(8*time.Hour + 59*time.Minute)
	}
	return t
}

func nextWeekday(d time.Time) time.Time {
	d = d.AddDate(0, 0, 1)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

// DisplayHM 把内部时刻 HH:MM 还原为真实时刻文字，夜盘加“夜”字，如 03:30 → 夜21:30。
func DisplayHM(hm string) string {
	if len(hm) < 5 || hm[0] != '0' || hm[1] < '2' || hm[1] > '8' {
		return hm
	}
	h := int(hm[1]-'0') + 18
	if h >= 24 {
		h -= 24
	}
	return "夜" + string([]byte{byte('0' + h/10), byte('0' + h%10)}) + hm[2:]
}
