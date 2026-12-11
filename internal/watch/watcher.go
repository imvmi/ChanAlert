// Package watch 是监控调度层：为每个品种维护行情数据、按交易时段轮询、在每根次级别K线走完后
// 调用多级别判断并比较状态变化，失败计数、历史回放也在这里。
package watch

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/chanlun"
	"github.com/imvmi/ChanAlert/internal/market"
	"github.com/imvmi/ChanAlert/internal/market/tdx"
	"github.com/imvmi/ChanAlert/internal/signal"
)

var Beijing = market.Beijing

const layout = "2006-01-02T15:04:05"

// Day 表示日线周期（分钟数取一天，便于比较大小）。
const Day = market.Day

// Periods 是可选周期（分钟），以及对应的通达信K线类别。
var categories = map[int]uint16{1: tdx.CategoryMinute, 5: tdx.Category5Min, 15: 1, 30: tdx.Category30Min, 60: 3, Day: tdx.CategoryDaily}

// PeriodName 返回周期的中文名，如 30分钟、日线。
func PeriodName(p int) string {
	if p == Day {
		return "日线"
	}
	return fmt.Sprintf("%d分钟", p)
}

// CheckPeriods 校验主周期、次周期组合：主周期 5/15/30/60 分钟或日线，次周期 1/5/15/30 分钟，次周期须小于主周期且能整除。
func CheckPeriods(main, sub int) error {
	okMain := map[int]bool{5: true, 15: true, 30: true, 60: true, Day: true}
	okSub := map[int]bool{1: true, 5: true, 15: true, 30: true}
	if !okMain[main] {
		return fmt.Errorf("主周期只能是 5/15/30/60 分钟或日线")
	}
	if !okSub[sub] {
		return fmt.Errorf("次周期只能是 1/5/15/30 分钟")
	}
	if sub >= main || (main != Day && main%sub != 0) {
		return fmt.Errorf("次周期须小于主周期，且主周期是次周期的整数倍")
	}
	return nil
}

type Config struct {
	Symbol  string
	Servers []string
	Timeout time.Duration
	Rules   chanlun.Config // 买卖点规则；MinBars 为 0 时用默认规则
	Main    int            // 主周期分钟数，Day 为日线；0 表示 30
	Sub     int            // 次周期分钟数；0 表示 5
	// HistoryDays 是初始拉取的次周期K线覆盖的交易日数（默认 125，受通达信可取历史限制）。
	HistoryDays int
}

// Watcher 保存一只股票的序列和上一次状态。
type Watcher struct {
	cfg       Config
	daily     []tdx.Bar
	actions   []tdx.XDXR
	main      []tdx.Bar // 主周期为分钟线时：通达信主周期K线 + 由次周期聚合的当日部分
	sub       []tdx.Bar
	xdxrDay   string
	bgDay     string
	bg        string
	bgContent string
	bgBrief   string
	bgResult  *chanlun.Result
	// CacheNote 说明 Load 时各周期是从缓存读的还是全量拉的
	CacheNote string
	dayA      *Analysis // 日线图表用的完整分析（DayResult 缓存）
	dayAsOf   string
	differ    *signal.Differ
	Server    string
	futures   bool
	mainS     *sessions
	subS      *sessions
}

func New(cfg Config) *Watcher {
	if cfg.Main == 0 {
		cfg.Main = 30
	}
	if cfg.Sub == 0 {
		cfg.Sub = 5
	}
	if cfg.HistoryDays <= 0 {
		cfg.HistoryDays = 125
	}
	if cfg.Rules.MinBars == 0 {
		cfg.Rules = chanlun.DefaultConfig()
	}
	w := &Watcher{cfg: cfg, differ: signal.NewDiffer(), futures: tdx.IsFutures(cfg.Symbol)}
	w.refreshSessions()
	return w
}

// Main / Sub 返回主、次周期分钟数。
func (w *Watcher) Main() int { return w.cfg.Main }
func (w *Watcher) Sub() int  { return w.cfg.Sub }

func perDay(p int) int { return 240 / p }

// Load 初始化：全部日线、除权、主周期K线（通达信能给的全部）、约 HistoryDays 个交易日的次周期K线。
func (w *Watcher) Load() error {
	if err := CheckPeriods(w.cfg.Main, w.cfg.Sub); err != nil {
		return err
	}
	if market.CacheOn() {
		return w.loadCached()
	}
	d, err := market.Fetch(w.cfg.Symbol, w.cfg.Servers, w.cfg.Timeout, w.cfg.Main == 30)
	if err != nil {
		return err
	}
	w.daily, w.actions, w.Server = d.Daily, d.Actions, d.Server
	switch w.cfg.Main {
	case Day:
		w.main = nil
	case 30:
		w.main = d.Min30
	default:
		if w.main, _, err = market.FetchBars(w.cfg.Symbol, w.cfg.Servers, w.cfg.Timeout, categories[w.cfg.Main], 30000); err != nil {
			return err
		}
	}
	if w.sub, _, err = market.FetchBars(w.cfg.Symbol, w.cfg.Servers, w.cfg.Timeout, categories[w.cfg.Sub], w.cfg.HistoryDays*perDay(w.cfg.Sub)); err != nil {
		return err
	}
	w.xdxrDay = time.Now().In(Beijing).Format("2006-01-02")
	w.refreshSessions()
	return nil
}

// loadCached 同 Load，但每个周期先读本地缓存，只补拉缺的部分（见 market.CachedBars）。
func (w *Watcher) loadCached() error {
	var notes []string
	get := func(name string, cat uint16, count int) ([]tdx.Bar, error) {
		bars, server, why, err := market.CachedBars(w.cfg.Symbol, w.cfg.Servers, w.cfg.Timeout, cat, count)
		if err != nil {
			return nil, err
		}
		w.Server = server
		notes = append(notes, name+"："+why)
		return bars, nil
	}
	var err error
	if w.daily, err = get("日线", tdx.CategoryDaily, 65536); err != nil {
		return err
	}
	if w.actions, err = market.FetchXDXR(w.cfg.Symbol, w.cfg.Servers, w.cfg.Timeout); err != nil {
		return err
	}
	switch w.cfg.Main {
	case Day:
		w.main = nil
	case 30:
		w.main, err = get(PeriodName(30), tdx.Category30Min, 65536)
	default:
		w.main, err = get(PeriodName(w.cfg.Main), categories[w.cfg.Main], 30000)
	}
	if err != nil {
		return err
	}
	if w.sub, err = get(PeriodName(w.cfg.Sub), categories[w.cfg.Sub], w.cfg.HistoryDays*perDay(w.cfg.Sub)); err != nil {
		return err
	}
	w.CacheNote = strings.Join(notes, "；")
	w.xdxrDay = time.Now().In(Beijing).Format("2006-01-02")
	w.refreshSessions()
	return nil
}

// Poll 增量拉取：最新次周期K线（至少两个交易日）、最新 2 根日线；每天第一次轮询时刷新除权记录。
func (w *Watcher) Poll(now time.Time) error {
	fresh, _, err := market.FetchBars(w.cfg.Symbol, w.cfg.Servers, w.cfg.Timeout, categories[w.cfg.Sub], max(100, 2*perDay(w.cfg.Sub)*(1+boolInt(w.futures))))
	if err != nil {
		return err
	}
	w.sub = merge(w.sub, fresh)
	d, _, err := market.FetchBars(w.cfg.Symbol, w.cfg.Servers, w.cfg.Timeout, tdx.CategoryDaily, 2)
	if err != nil {
		return err
	}
	w.daily = merge(w.daily, d)
	market.SaveBars(w.cfg.Symbol, categories[w.cfg.Sub], fresh) // 并入本地缓存，重启时少补拉
	market.SaveBars(w.cfg.Symbol, tdx.CategoryDaily, d)
	if day := now.In(Beijing).Format("2006-01-02"); day != w.xdxrDay {
		if x, err := market.FetchXDXR(w.cfg.Symbol, w.cfg.Servers, w.cfg.Timeout); err == nil {
			w.actions, w.xdxrDay = x, day
		}
	}
	w.subS = dataSessionsIf(w.futures, w.sub, w.subS)
	if w.cfg.Main == Day {
		return nil
	}
	// 用次周期K线重建这批K线所在交易日的主周期K线
	days := map[string]bool{}
	for _, b := range fresh {
		days[b.Time.Format("2006-01-02")] = true
	}
	kept := w.main[:0:0]
	for _, b := range w.main {
		if !days[b.Time.Format("2006-01-02")] {
			kept = append(kept, b)
		}
	}
	kept = append(kept, aggregate(w.sub, days, w.mainS.ends, Beijing)...)
	sort.Slice(kept, func(i, j int) bool { return kept[i].Time.Before(kept[j].Time) })
	w.main = kept
	w.refreshSessions()
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func dataSessionsIf(futures bool, bars []tdx.Bar, old *sessions) *sessions {
	if futures {
		return dataSessions(bars)
	}
	return old
}

// merge 合并按时间排序的K线，新数据覆盖同一时刻的旧数据（最新一根可能是未走完的）。
func merge(old, fresh []tdx.Bar) []tdx.Bar {
	if len(fresh) == 0 {
		return old
	}
	cut := sort.Search(len(old), func(i int) bool { return !old[i].Time.Before(fresh[0].Time) })
	out := append(old[:cut:cut], fresh...)
	return out
}

// countSub 统计某个主周期桶内、标签不晚于 now 的次周期K线个数。
func (w *Watcher) countSub(end time.Time, now time.Time) int {
	n := 0
	start := w.bucketStart(end)
	for i := len(w.sub) - 1; i >= 0; i-- {
		t := w.sub[i].Time
		if !t.After(start) {
			break
		}
		if !t.After(end) && !t.After(now) {
			n++
		}
	}
	return n
}

// mainBars 返回主周期K线序列。
func (w *Watcher) mainBars() []tdx.Bar {
	if w.cfg.Main == Day {
		return w.daily
	}
	return w.main
}

// Analysis 是某一时刻主周期的完整状态（见 signal.Analysis）。
type Analysis = signal.Analysis

// Event 是一次状态变化（见 signal.Event）。
type Event = signal.Event

// Snapshot 返回 now（内部时刻）：正式状态（只含已走完的主周期K线）和预览状态（含未走完的那根，若有）。
func (w *Watcher) Snapshot(ctx context.Context, now time.Time) (confirmed *Analysis, preview *Analysis, err error) {
	now = now.In(Beijing)
	var done []tdx.Bar
	var forming *tdx.Bar
	for _, b := range w.mainBars() {
		if b.Time.After(now) {
			// 未走完：now 落在该桶内
			if forming == nil && w.bucketStart(b.Time).Before(now) {
				f := b
				forming = &f
			}
			continue
		}
		// 由次周期聚合的桶，必须桶内次周期K线都已走完才算完成
		if w.cfg.Main != Day && w.coveredSub(b.Time) && w.countSub(b.Time, now) < w.expectedSub(b.Time) {
			f := b
			forming = &f
			continue
		}
		done = append(done, b)
	}
	if forming != nil && w.coveredSub(forming.Time) {
		// 未走完的桶：只用已走完的次周期K线重新聚合（日线主周期也如此，避免用到之后的数据）
		day := map[string]bool{forming.Time.Format("2006-01-02"): true}
		start := w.bucketStart(forming.Time)
		var part []tdx.Bar
		for _, b := range w.sub {
			if !b.Time.After(now) && b.Time.After(start) && !b.Time.After(forming.Time) {
				part = append(part, b)
			}
		}
		agg := aggregate(part, day, w.mainS.ends, Beijing)
		if len(agg) == 1 {
			forming = &agg[0]
		} else {
			forming = nil
		}
	}
	if confirmed, err = w.analyze(ctx, done, now); err != nil {
		return nil, nil, err
	}
	if forming != nil {
		withForming := append(append([]tdx.Bar{}, done...), *forming)
		if preview, err = w.analyze(ctx, withForming, now); err != nil {
			return nil, nil, err
		}
		preview.Partial = true
	}
	return confirmed, preview, nil
}

func (w *Watcher) coveredSub(end time.Time) bool {
	return len(w.sub) > 0 && !w.sub[0].Time.After(w.bucketStart(end).Add(time.Duration(w.cfg.Sub)*time.Minute))
}

// analyze 把主周期K线（main，最后一根为当前K线）和 now 之前已走完的次周期K线整理成复权后的输入，做一次多级别分析。
func (w *Watcher) analyze(ctx context.Context, main []tdx.Bar, now time.Time) (*Analysis, error) {
	in, err := w.input(w.cfg.Main, main, now, true)
	if err != nil {
		return nil, err
	}
	return signal.Analyze(ctx, in)
}

// input 准备 signal.Input。withSub 为 false 时不用次周期（日线背景、次周期本身的走势）。
func (w *Watcher) input(mainMin int, main []tdx.Bar, now time.Time, withSub bool) (signal.Input, error) {
	in := signal.Input{Cfg: w.cfg.Rules, MainMin: mainMin}
	if len(main) == 0 {
		return in, fmt.Errorf("没有%s K线", PeriodName(mainMin))
	}
	lastEnd := main[len(main)-1].Time.Format(layout) // 最后一根的收盘时刻（次周期截止）
	today := lastEnd[:10]
	adj, err := market.NewAdjuster(w.daily, w.actions, today)
	if err != nil {
		return in, err
	}
	for _, b := range main {
		day := b.Time.Format("2006-01-02")
		label := b.Time.Format(layout)
		if mainMin == Day {
			label = day
		}
		k, ok := adj.Scale(day)
		if !ok {
			return in, fmt.Errorf("%s数据错误：%s 没有复权因子", PeriodName(mainMin), day)
		}
		in.Main = append(in.Main, scaled(b, label, k))
	}
	if !withSub {
		return in, nil
	}
	in.SubName = PeriodName(w.cfg.Sub)
	// 次周期：只用不晚于最后一根主周期K线、且不晚于 now 的K线，按交易日的收盘时点逐根排开，缺失的K线处切段
	have := map[string]tdx.Bar{}
	first, n := "", 0
	for _, b := range w.sub {
		if b.Time.After(main[len(main)-1].Time) || b.Time.After(now) {
			continue
		}
		stamp := b.Time.Format(layout)
		if first == "" {
			first = stamp[:10]
		}
		if n++; n == w.cfg.Rules.MinBars {
			in.SubWarm = stamp
		}
		have[stamp] = b
	}
	if first == "" {
		return in, nil
	}
	var seg []chanlun.Bar
	flush := func() {
		if len(seg) > 0 {
			in.Sub = append(in.Sub, seg)
			seg = nil
		}
	}
	for _, d := range adj.Days {
		if d.Date < first || !(d.Volume > 0) {
			continue
		}
		k, kOK := adj.Scale(d.Date)
		for _, end := range w.subS.ends(d.Date) {
			stamp := d.Date + "T" + end
			if stamp > lastEnd {
				continue
			}
			b, ok := have[stamp]
			if !ok || !kOK {
				flush() // 缺失的K线：之前的结构不再延续
				continue
			}
			seg = append(seg, scaled(b, stamp, k))
		}
	}
	flush()
	return in, nil
}

func scaled(b tdx.Bar, label string, k float64) chanlun.Bar {
	return chanlun.Bar{Time: label, Open: b.Open * k, High: b.High * k, Low: b.Low * k, Close: b.Close * k, Volume: b.Volume}
}

var stampRe = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}):00`)

// clean 把文本中的 2026-06-11T11:30:00 写成 2026-06-11 11:30。
func clean(s string) string { return stampRe.ReplaceAllString(s, "$1 $2") }

// Clean 是 clean 的导出版本。
func Clean(s string) string { return clean(s) }

// Background 返回日线背景（每个交易日只算一次，用 now 之前已完成的日线）。
func (w *Watcher) Background(ctx context.Context, now time.Time) (string, bool, error) {
	if w.cfg.Main == Day {
		return "", false, nil // 主周期已是日线
	}
	asOf := market.LastCompleteDay(now)
	if asOf == w.bgDay {
		return w.bg, false, nil
	}
	var daily []tdx.Bar
	for _, b := range w.daily {
		if b.Time.Format("2006-01-02") <= asOf {
			daily = append(daily, b)
		}
	}
	in, err := w.input(Day, daily, now, false)
	if err != nil {
		return "", false, err
	}
	a, err := signal.Analyze(ctx, in)
	if err != nil {
		return "", false, err
	}
	res := a.Result
	content := fmt.Sprintf("%s；%s；%s", res.Trend, res.Position, res.Primary.Phase)
	w.bgResult = &res
	w.bgBrief = signal.TrendShort(res)
	if res.Primary.Priority < 90 { // 默认项只是重复走势和位置
		w.bgBrief += "；" + res.Primary.Brief
	}
	changed := w.bgContent != "" && w.bgContent != content
	w.bgDay, w.bgContent, w.bg = asOf, content, fmt.Sprintf("日线（截至 %s）：%s", asOf, content)
	return w.bg, changed, nil
}

// Step 在 now 时刻计算状态，并返回相对上一次的变化事件。第一次调用只建立基线，不报事件。
func (w *Watcher) Step(ctx context.Context, now time.Time) ([]Event, *Analysis, error) {
	return w.step(ctx, w.virtual(now), now.In(Beijing).Format("2006-01-02 15:04"))
}

// StepVirtual 以内部时刻 v 运行一步（回放用，v 取自次周期K线标签）。
func (w *Watcher) StepVirtual(ctx context.Context, v time.Time) ([]Event, *Analysis, error) {
	return w.step(ctx, v.In(Beijing), w.disp(v.In(Beijing).Format("2006-01-02 15:04")))
}

func (w *Watcher) step(ctx context.Context, now time.Time, stamp string) ([]Event, *Analysis, error) {
	conf, prev, err := w.Snapshot(ctx, now)
	if err != nil {
		return nil, nil, err
	}
	var events []Event
	if bg, changed, err := w.Background(ctx, now); err == nil && changed {
		events = append(events, Event{Time: stamp, Symbol: w.cfg.Symbol, Level: "daily", Kind: "背景", Key: "日线", To: bg, Message: bg})
	}
	events = append(events, w.differ.Diff(conf, prev, stamp, w.cfg.Symbol, PeriodName(w.cfg.Main), w.disp)...)
	return events, conf, nil
}

// Truncate 供回放使用：丢弃时间晚于 t 的次周期和主周期K线（模拟当时能看到的数据）。
func (w *Watcher) Truncate(t time.Time) *Watcher {
	c := *w
	c.differ = w.differ.Clone()
	c.sub = cut(w.sub, t)
	c.main = cut(w.main, t.Add(24*time.Hour)) // 保留当时正在形成的那根（Snapshot 会按次周期重算，之后的K线不会被使用）
	c.daily = cut(w.daily, t.Add(24*time.Hour))
	return &c
}

func cut(bars []tdx.Bar, t time.Time) []tdx.Bar {
	i := sort.Search(len(bars), func(i int) bool { return bars[i].Time.After(t) })
	return bars[:i]
}

// Adopt 回放时把副本上更新过的状态取回。
func (w *Watcher) Adopt(v *Watcher) {
	w.differ, w.bgDay, w.bg, w.bgContent, w.bgBrief, w.bgResult = v.differ, v.bgDay, v.bg, v.bgContent, v.bgBrief, v.bgResult
}

// SubBars 返回次周期K线（回放用）。
func (w *Watcher) SubBars() []tdx.Bar { return w.sub }

// Baseline 报告下一次 Step 是否为建立基线（不输出事件）。
func (w *Watcher) Baseline() bool { return w.differ.Baseline() }

// BackgroundResult 返回日线背景的完整分类结果（主周期为日线时为 nil）。
func (w *Watcher) BackgroundResult() *chanlun.Result { return w.bgResult }

// BackgroundBrief 返回日线背景的简短描述。
func (w *Watcher) BackgroundBrief() string { return w.bgBrief }

// BackgroundText 返回最近一次日线背景描述。
func (w *Watcher) BackgroundText() string { return w.bg }

// Analyze 用 now（真实时间）之前已走完的主周期K线做一次分析。
func (w *Watcher) Analyze(ctx context.Context, now time.Time) (*Analysis, error) {
	a, _, err := w.Snapshot(ctx, w.virtual(now))
	return a, err
}
