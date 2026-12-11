package tdx

import (
	"fmt"
	"strings"
	"time"
)

// 交易日历：A股和国内期货共用沪深交易所休市日（周一至周五里的法定节假日），美股按 NYSE 规则推算。
// 国内休市日按国务院每年 11 月前后公布的节假日安排维护，新的一年公布后在这里补上。

// cnHolidays 是周一至周五中的休市日（周末本来就不交易，不列）。
var cnHolidays = func() map[string]bool {
	m := map[string]bool{}
	for _, d := range strings.Fields(`
		2026-01-01 2026-01-02
		2026-02-16 2026-02-17 2026-02-18 2026-02-19 2026-02-20 2026-02-23
		2026-04-06
		2026-05-01 2026-05-04 2026-05-05
		2026-06-19
		2026-09-25
		2026-10-01 2026-10-02 2026-10-05 2026-10-06 2026-10-07
		2027-01-01
		2027-02-05 2027-02-08 2027-02-09 2027-02-10 2027-02-11 2027-02-12
		2027-04-05
		2027-05-03 2027-05-04 2027-05-05
		2027-06-09
		2027-09-15
		2027-10-01 2027-10-04 2027-10-05 2027-10-06 2027-10-07`) {
		m[d] = true
	}
	return m
}()

// CNCalendarUntil 是国内休市表覆盖到的最后一年。
const CNCalendarUntil = 2027

// CNTradingDay 判断某天（按北京日期）是否为沪深交易日。
func CNTradingDay(t time.Time) bool {
	t = t.In(marketZone)
	if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return false
	}
	return !cnHolidays[t.Format("2006-01-02")]
}

// CNHoliday 判断某个工作日是否因节假日休市。
func CNHoliday(t time.Time) bool { return cnHolidays[t.In(marketZone).Format("2006-01-02")] }

// nextCNTradingDay 返回 d 之后的第一个交易日（d 为北京当日零点）。
func nextCNTradingDay(d time.Time) time.Time {
	for i := 0; i < 30; i++ {
		d = d.AddDate(0, 0, 1)
		if CNTradingDay(d) {
			return d
		}
	}
	return d
}

// CNSession 判断真实时刻（轮询时刻，K 线收盘后）是否在 A 股交易时段内。
func CNSession(real time.Time) bool {
	t := real.In(marketZone)
	if !CNTradingDay(t) {
		return false
	}
	hm := t.Format("15:04")
	return hm > "09:30" && hm <= "11:31" || hm > "13:00" && hm <= "15:01"
}

// ---- 期货 ----

// 夜盘收盘时间：没有列出的品种没有夜盘。
var futuresNight = map[string]string{}

func init() {
	for end, list := range map[string]string{
		"23:00": "A B M Y P C CS L V PP J JM I EG EB PG RR BZ RB HC FU BU RU SP BR OP SR CF TA MA FG RM OI SA PF PX SH PR CY ZC",
		"01:00": "CU AL ZN PB NI SN SS AO AD",
		"02:30": "AU AG",
	} {
		for _, p := range strings.Fields(list) {
			futuresNight[p] = end
		}
	}
}

// 日盘时段：股指期货、国债期货与商品期货不同。
var (
	daySessionsCommodity = [][2]string{{"09:00", "10:15"}, {"10:30", "11:30"}, {"13:30", "15:00"}}
	daySessionsIndex     = [][2]string{{"09:30", "11:30"}, {"13:00", "15:00"}}
	daySessionsBond      = [][2]string{{"09:30", "11:30"}, {"13:00", "15:15"}}
)

func futuresProductOf(symbol string) string {
	if m := futuresRe.FindStringSubmatch(symbol); m != nil {
		return m[1]
	}
	return ""
}

func daySessions(product string) [][2]string {
	switch product {
	case "IF", "IH", "IC", "IM":
		return daySessionsIndex
	case "T", "TF", "TS", "TL":
		return daySessionsBond
	}
	return daySessionsCommodity
}

// FuturesNightEnd 返回品种夜盘收盘时刻（如 23:00、01:00、02:30），没有夜盘返回空。
func FuturesNightEnd(symbol string) string { return futuresNight[futuresProductOf(symbol)] }

// hasNight 判断交易日 d（北京零点）晚上是否有夜盘：节假日前最后一个交易日的晚上不开夜盘
// （普通周五晚上照常，接下周一）。
func hasNight(d time.Time) bool {
	if !CNTradingDay(d) {
		return false
	}
	return nextCNTradingDay(d).Equal(nextWeekday(d))
}

// inRange 判断轮询时刻 hm 是否落在 (start, end+1 分钟] 内，即该时段里某根 K 线刚收盘。
func inRange(hm, start, end string) bool {
	e, _ := time.Parse("15:04", end)
	return hm > start && hm <= e.Add(time.Minute).Format("15:04")
}

// FuturesSessionFor 判断真实时刻是否在该期货品种的交易时段内（含夜盘、节假日）。
func FuturesSessionFor(symbol string, real time.Time) bool {
	t := real.In(marketZone)
	hm := t.Format("15:04")
	today := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, marketZone)
	if CNTradingDay(today) {
		for _, s := range daySessions(futuresProductOf(symbol)) {
			if inRange(hm, s[0], s[1]) {
				return true
			}
		}
	}
	end := FuturesNightEnd(symbol)
	if end == "" {
		return false
	}
	if end == "23:00" {
		return hasNight(today) && inRange(hm, "21:00", end)
	}
	if hasNight(today) && hm > "21:00" {
		return true
	}
	return hasNight(today.AddDate(0, 0, -1)) && hm <= addMinute(end)
}

func addMinute(hm string) string {
	e, _ := time.Parse("15:04", hm)
	return e.Add(time.Minute).Format("15:04")
}

// FuturesSession 粗略判断期货是否可能在交易时段内（不分品种，按最晚的夜盘算）。
func FuturesSession(real time.Time) bool { return FuturesSessionFor("AU2706", real) }

// ---- 美股 ----

// USHoliday 判断美东日期是否为 NYSE 全天休市日。
func USHoliday(d time.Time) bool {
	y := d.Year()
	day := time.Date(y, d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	for _, h := range usHolidays(y) {
		if h.Equal(day) {
			return true
		}
	}
	return false
}

func usHolidays(y int) []time.Time {
	date := func(m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	nth := func(m time.Month, wd time.Weekday, n int) time.Time {
		d := date(m, 1)
		for d.Weekday() != wd {
			d = d.AddDate(0, 0, 1)
		}
		return d.AddDate(0, 0, 7*(n-1))
	}
	last := func(m time.Month, wd time.Weekday) time.Time {
		d := date(m+1, 1).AddDate(0, 0, -1)
		for d.Weekday() != wd {
			d = d.AddDate(0, 0, -1)
		}
		return d
	}
	observed := func(d time.Time) time.Time {
		switch d.Weekday() {
		case time.Saturday:
			return d.AddDate(0, 0, -1)
		case time.Sunday:
			return d.AddDate(0, 0, 1)
		}
		return d
	}
	out := []time.Time{
		nth(time.January, time.Monday, 3),    // 马丁·路德·金纪念日
		nth(time.February, time.Monday, 3),   // 总统日
		easter(y).AddDate(0, 0, -2),          // 耶稣受难日
		last(time.May, time.Monday),          // 阵亡将士纪念日
		observed(date(time.June, 19)),        // 六月节
		observed(date(time.July, 4)),         // 独立日
		nth(time.September, time.Monday, 1),  // 劳工节
		nth(time.November, time.Thursday, 4), // 感恩节
		observed(date(time.December, 25)),    // 圣诞节
	}
	if ny := date(time.January, 1); ny.Weekday() != time.Saturday { // 元旦落在周六时不补休
		out = append(out, observed(ny))
	}
	return out
}

// easter 用公历复活节算法（Anonymous Gregorian）。
func easter(y int) time.Time {
	a, b, c := y%19, y/100, y%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(y, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

// ---- 供设置页展示 ----

// SessionInfo 是一行交易时段说明。
type SessionInfo struct {
	Market string `json:"market"`
	Hours  string `json:"hours"`
}

// Sessions 返回各市场的交易时段说明（北京时间）。
func Sessions() []SessionInfo {
	group := map[string][]string{}
	for p, e := range futuresNight {
		group[e] = append(group[e], futuresNames[p])
	}
	night := func(e string) string {
		names := group[e]
		sortStrings(names)
		return strings.Join(names, "、")
	}
	return []SessionInfo{
		{"A股 / 指数", "09:30–11:30，13:00–15:00"},
		{"商品期货日盘", "09:00–10:15，10:30–11:30，13:30–15:00"},
		{"夜盘至 23:00", night("23:00")},
		{"夜盘至 01:00", night("01:00")},
		{"夜盘至 02:30", night("02:30")},
		{"股指 / 国债期货", "09:30–11:30，13:00–15:00（国债至 15:15），无夜盘"},
		{"美股", "美东 09:30–16:00（北京时间夏令时 21:30–04:00，冬令时 22:30–05:00）"},
	}
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// UpcomingHolidays 返回从 from 起的若干个国内、美股休市日（只算工作日）。
func UpcomingHolidays(from time.Time, n int) (cn, us []string) {
	d := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, marketZone)
	for i := 0; i < 400 && (len(cn) < n || len(us) < n); i++ {
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			label := fmt.Sprintf("%d-%02d-%02d（%s）", d.Year(), d.Month(), d.Day(), "日一二三四五六"[d.Weekday()*3:d.Weekday()*3+3])
			if len(cn) < n && cnHolidays[d.Format("2006-01-02")] {
				cn = append(cn, label)
			}
			if len(us) < n && USHoliday(d) {
				us = append(us, label)
			}
		}
		d = d.AddDate(0, 0, 1)
	}
	return
}
