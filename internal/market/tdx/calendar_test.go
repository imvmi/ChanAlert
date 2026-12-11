package tdx

import (
	"testing"
	"time"
)

func bj(s string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", s, marketZone)
	return t
}

func TestCalendar(t *testing.T) {
	cases := []struct {
		sym, at string
		want    bool
	}{
		{"M2705", "2026-12-10 22:30", true},
		{"M2705", "2026-12-10 23:05", false},
		{"CU2702", "2026-12-11 00:45", true}, // 周四夜盘延续
		{"AU2706", "2026-12-12 02:20", true}, // 周五夜盘到周六凌晨
		{"AU2706", "2026-12-12 02:40", false},
		{"M2705", "2026-12-12 10:00", false}, // 周六
		{"M2705", "2027-02-04 22:00", false}, // 春节前最后交易日无夜盘
		{"M2705", "2027-02-05 10:00", false}, // 春节休市
		{"M2705", "2027-02-15 10:00", true},
		{"M2705", "2026-12-11 22:00", true},  // 普通周五夜盘照常
		{"M2705", "2026-12-10 13:15", false}, // 商品午休到 13:30
		{"IF2701", "2026-12-10 13:15", true},
		{"JD2705", "2026-12-10 21:30", false}, // 鸡蛋无夜盘
		{"LH2705", "2026-12-10 10:20", false}, // 10:15–10:30 小节休息
	}
	for _, c := range cases {
		if got := FuturesSessionFor(c.sym, bj(c.at)); got != c.want {
			t.Errorf("%s %s = %v, want %v", c.sym, c.at, got, c.want)
		}
	}
	if CNSession(bj("2027-10-04 10:00")) || !CNSession(bj("2027-10-08 10:00")) {
		t.Error("A股国庆")
	}
	ny := func(s string) time.Time { t, _ := time.ParseInLocation("2006-01-02", s, NewYork); return t }
	for _, d := range []string{"2026-12-25", "2027-01-01", "2027-03-26", "2027-11-25", "2027-07-05", "2026-07-03"} {
		if !USHoliday(ny(d)) {
			t.Errorf("美股 %s 应休市", d)
		}
	}
	if USHoliday(ny("2026-12-24")) {
		t.Error("12-24 不是全天休市")
	}
	cn, us := UpcomingHolidays(bj("2026-12-10 12:00"), 3)
	t.Log(cn, us)
}
