package watch

import (
	"context"
	"regexp"
	"sort"
	"time"

	"github.com/imvmi/ChanAlert/internal/market"
	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

// sessions 给出每个交易日某周期K线的收盘时点（HH:MM:SS，按交易顺序）。
// A 股是固定的；期货按品种不同（夜盘、10:15 小节休息等），从通达信K线里实际出现的时点推出。
type sessions struct {
	fixed    []string
	perDate  map[string][]string
	template []string // 近期所有出现过的时点（并集）
}

func fixedSessions(p int) *sessions {
	if p == Day {
		return &sessions{fixed: []string{"15:00:00"}}
	}
	return &sessions{fixed: market.SessionEnds(p)}
}

func dataSessions(bars []tdx.Bar) *sessions {
	s := &sessions{perDate: map[string][]string{}}
	seen := map[string]bool{}
	for _, b := range bars {
		d, hm := b.Time.Format("2006-01-02"), b.Time.Format("15:04:05")
		s.perDate[d] = append(s.perDate[d], hm)
	}
	// 模板只取最近 20 个交易日，避免早年交易时段变化的干扰
	days := make([]string, 0, len(s.perDate))
	for d := range s.perDate {
		days = append(days, d)
	}
	sort.Strings(days)
	for _, d := range days[max(0, len(days)-20):] {
		for _, hm := range s.perDate[d] {
			seen[hm] = true
		}
	}
	for hm := range seen {
		s.template = append(s.template, hm)
	}
	sort.Strings(s.template)
	return s
}

// ends 返回某交易日的收盘时点：已有数据的时点，加上模板中晚于最后一个已有时点的部分（当日尚未走完）。
func (s *sessions) ends(date string) []string {
	if s.fixed != nil {
		return s.fixed
	}
	have := s.perDate[date]
	if len(have) == 0 {
		return s.template
	}
	out := append([]string(nil), have...)
	last := have[len(have)-1]
	for _, hm := range s.template {
		if hm > last {
			out = append(out, hm)
		}
	}
	return out
}

// aggregate 把 bars 聚合到 ends 给出的桶（每根归入当日第一个不早于它的收盘时点），只处理 days 中的交易日（nil 为全部）。
func aggregate(bars []tdx.Bar, days map[string]bool, endsOf func(string) []string, loc *time.Location) []tdx.Bar {
	var out []tdx.Bar
	idx := map[string]int{}
	cache := map[string][]string{}
	for _, b := range bars {
		day := b.Time.Format("2006-01-02")
		if days != nil && !days[day] {
			continue
		}
		ends, ok := cache[day]
		if !ok {
			ends = endsOf(day)
			cache[day] = ends
		}
		hm := b.Time.Format("15:04:05")
		i := sort.SearchStrings(ends, hm)
		if i == len(ends) {
			continue
		}
		t, _ := time.ParseInLocation(layout, day+"T"+ends[i], loc)
		key := t.Format(layout)
		if j, ok := idx[key]; ok {
			a := &out[j]
			a.High, a.Low, a.Close = max(a.High, b.High), min(a.Low, b.Low), b.Close
			a.Volume += b.Volume
			a.Amount += b.Amount
			continue
		}
		nb := b
		nb.Time = t
		idx[key] = len(out)
		out = append(out, nb)
	}
	return out
}

// bucketStart 返回主周期桶的起点：当日前一个收盘时点，第一个桶为当日 00:00。
func (w *Watcher) bucketStart(end time.Time) time.Time {
	d := end.Format("2006-01-02")
	ends := w.mainS.ends(d)
	i := sort.SearchStrings(ends, end.Format("15:04:05"))
	day, _ := time.ParseInLocation("2006-01-02", d, Beijing)
	if i <= 0 || i > len(ends) {
		return day
	}
	t, _ := time.ParseInLocation(layout, d+"T"+ends[i-1], Beijing)
	return t
}

// expectedSub 返回一个主周期桶内应有的次周期K线根数。
func (w *Watcher) expectedSub(end time.Time) int {
	start := w.bucketStart(end).Format("15:04:05")
	e := end.Format("15:04:05")
	n := 0
	for _, hm := range w.subS.ends(end.Format("2006-01-02")) {
		if hm > start && hm <= e {
			n++
		}
	}
	return n
}

// refreshSessions 在数据变化后重建收盘时点表。
func (w *Watcher) refreshSessions() {
	if !w.futures {
		w.mainS, w.subS = fixedSessions(w.cfg.Main), fixedSessions(w.cfg.Sub)
		return
	}
	w.subS = dataSessions(w.sub)
	if w.cfg.Main == Day {
		w.mainS = fixedSessions(Day)
	} else {
		w.mainS = dataSessions(w.main)
	}
}

// virtual 把真实时刻转为内部时刻（期货夜盘归入下一交易日，见 tdx.VirtualNow）。
func (w *Watcher) virtual(now time.Time) time.Time {
	if tdx.IsUS(w.cfg.Symbol) {
		return tdx.USNow(now).In(Beijing)
	}
	if w.futures {
		return tdx.VirtualNow(now).In(Beijing)
	}
	return now.In(Beijing)
}

var virtRe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})[ T](\d{2}:\d{2})(?::00)?`)

// disp 把文字里的内部时刻还原为便于阅读的形式（期货夜盘显示为“夜21:30”，日期为所属交易日）。
func (w *Watcher) disp(s string) string {
	s = clean(s)
	if !w.futures {
		return s
	}
	return virtRe.ReplaceAllStringFunc(s, func(m string) string {
		p := virtRe.FindStringSubmatch(m)
		return p[1] + " " + tdx.DisplayHM(p[2])
	})
}

// Display 是 disp 的导出版本（网页状态用）。
func (w *Watcher) Display(s string) string { return w.disp(s) }

// IsFutures 报告是否为期货合约。
func (w *Watcher) IsFutures() bool { return w.futures }

// SubResult 对次周期本身做一次走势分类（只用于展示，不参与信号）：取 now 之前已走完的次周期K线。
func (w *Watcher) SubResult(ctx context.Context, now time.Time) (*Analysis, error) {
	now = w.virtual(now)
	c := *w
	c.cfg.Main, c.mainS = w.cfg.Sub, w.subS
	c.main, c.sub = nil, nil
	var done []tdx.Bar
	for _, b := range w.sub {
		if !b.Time.After(now) {
			done = append(done, b)
		}
	}
	if len(done) > 3000 { // 只看最近一段，够判断当前走势且计算快
		done = done[len(done)-3000:]
	}
	return c.analyze(ctx, done, now)
}
