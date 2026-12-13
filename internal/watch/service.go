package watch

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/imvmi/ChanAlert/internal/chanlun"
	"github.com/imvmi/ChanAlert/internal/market"
	"github.com/imvmi/ChanAlert/internal/market/tdx"
	"github.com/imvmi/ChanAlert/internal/notify"
	"github.com/imvmi/ChanAlert/internal/signal"
	"github.com/imvmi/ChanAlert/internal/store"
)

// Options 是监控服务的运行参数。
type Options struct {
	Servers     []string
	Timeout     time.Duration
	MinBars     int // 每个级别至少有这么多根有效K线才判断买卖点
	HistoryDays int
	Unit        string // 构造中枢的单位：pen（笔，默认）或 seg（线段）
}

// rules 返回买卖点规则。
func (s *Service) rules() chanlun.Config {
	c := chanlun.DefaultConfig()
	if s.opt.MinBars > 0 {
		c.MinBars = s.opt.MinBars
	}
	c.Unit = s.opt.Unit
	return c
}

// Alert 是当前处在待定/疑似/确认/观察窗口的一个买卖点。
type Alert struct {
	Short string `json:"short"`
	Key   string `json:"key"`
	Point string `json:"point"`
	Value string `json:"value"`
	Desc  string `json:"desc"`
}

// Level 是某一级别的走势概要。
type Level struct {
	Name     string `json:"name"`     // 日线 / 30分钟 / 5分钟
	Main     bool   `json:"main"`     // 是否主周期（只有主周期判断买卖点）
	Trend    string `json:"trend"`    // 走势类型：上涨 / 下跌 / 盘整 / 无中枢
	Center   string `json:"center"`   // 中枢价格，如 2814–2839
	Span     string `json:"span"`     // 中枢时间
	Position string `json:"position"` // 位置：中枢内震荡 / 向上离开中枢 / 向下离开中枢
	Brief    string `json:"brief"`    // 一句话判断
	Segs     int    `json:"segs"`     // 中枢段数
	Note     string `json:"note"`     // 中枢扩展、扩张升级说明
}

func levelOf(name string, main bool, r chanlun.Result, w *Watcher) Level {
	l := Level{Name: name, Main: main, Trend: r.TrendType, Position: r.Position, Brief: w.Display(r.Primary.Brief), Segs: r.CenterSegs, Note: r.CenterNote}
	if r.CenterHi > 0 {
		l.Center = signal.TrimNum(r.CenterLo) + "–" + signal.TrimNum(r.CenterHi)
		dot := func(s string) string { return strings.ReplaceAll(w.Display(s), "-", ".") }
		l.Span = dot(r.CenterFrom) + " – " + dot(r.CenterTo)
	}
	return l
}

// Status 是某只股票的最新监控状态。
type Status struct {
	Symbol     string `json:"symbol"`
	Main       int    `json:"main"`
	Sub        int    `json:"sub"`
	State      string `json:"state"` // 加载中 / 运行中 / 出错
	Error      string `json:"error,omitempty"`
	Server     string `json:"server,omitempty"`
	LastPoll   string `json:"lastPoll,omitempty"`
	Bar        string `json:"bar,omitempty"`
	BarBJ      string `json:"barBJ,omitempty"` // 最新 K 线的北京时间（美股由美东换算）
	Trend      string `json:"trend,omitempty"`
	Position   string `json:"position,omitempty"`
	Phase      string `json:"phase,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Background string `json:"background,omitempty"`
	// 简短版本（首页卡片用），上面的完整描述放在“详情”里
	TrendBrief string `json:"trendBrief,omitempty"`
	Brief      string `json:"brief,omitempty"`
	DailyBrief string `json:"dailyBrief,omitempty"`
	SubBrief   string `json:"subBrief,omitempty"`
	// Levels 按级别从大到小：日线、主周期、次周期
	Levels []Level `json:"levels"`
	// Recent 是没有有效买卖点时展示的最近 2 个买卖点（不分买卖，最新在前，含已失效、窗口关闭的）
	Recent []Alert `json:"recent"`
	Alerts []Alert `json:"alerts"`
}

// Job 是一次历史回放任务。
type Job struct {
	ID      int    `json:"id"`
	Symbol  string `json:"symbol"`
	Main    int    `json:"main"`
	Sub     int    `json:"sub"`
	From    string `json:"from"`
	To      string `json:"to"`
	State   string `json:"state"` // 排队中 / 加载数据 / 回放中 / 完成 / 失败
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Events  int    `json:"events"`
	Points  int    `json:"points"`
	Error   string `json:"error,omitempty"`
	Started string `json:"started"`
	Elapsed string `json:"elapsed,omitempty"`

	ctx    context.Context
	cancel context.CancelFunc
}

type Service struct {
	opt   Options
	store *store.Store

	mu       sync.Mutex
	watchers map[string]*Watcher
	status   map[string]*Status
	charts   map[string]map[string]*Chart // 代码 → day/main/sub → 图表数据
	lastSlot map[string]time.Time
	nextPoll time.Time
	jobs     []*Job
	wake     chan struct{}
	outbox   *notify.Outbox
	health   *notify.Health
	replayMu sync.Mutex // 回放很耗 CPU，一次只跑一个
}

func NewService(opt Options, st *store.Store) *Service {
	return &Service{opt: opt, store: st, watchers: map[string]*Watcher{}, status: map[string]*Status{}, charts: map[string]map[string]*Chart{}, lastSlot: map[string]time.Time{},
		wake: make(chan struct{}, 1), health: notify.NewHealth(), outbox: notify.NewOutbox(256, func(id int64, status, msg string) { st.SetNotify(id, status, msg) })}
}

// Wake 让监控循环立即跑一轮（新增股票、手动刷新时调用）。
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run 是实时监控循环：交易时段按各标的次周期（每根次周期K线走完后）拉取并检测状态变化。
func (s *Service) Run(ctx context.Context) {
	go s.outbox.Run(ctx)
	force := true
	for {
		s.cycle(ctx, time.Now(), force)
		wait := time.Hour // 没有监控标的时每小时看一次
		if len(s.store.Settings().Watch) > 0 {
			wait = 7 * 24 * time.Hour
		}
		for _, it := range s.store.Settings().Watch {
			wait = min(wait, NextPollFor(time.Now(), time.Duration(it.Sub)*time.Minute, it.Symbol))
		}
		s.mu.Lock()
		s.nextPoll = time.Now().Add(wait)
		s.mu.Unlock()
		force = false
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-s.wake:
			force = true
		}
	}
}

// cycle 对到期的标的跑一轮；force 时全部都跑（启动、新增、手动刷新）。
func (s *Service) cycle(ctx context.Context, now time.Time, force bool) {
	set := s.store.Settings()
	want := map[string]store.Item{}
	for _, it := range set.Watch {
		want[it.Symbol] = it
	}
	s.mu.Lock()
	for sym, w := range s.watchers {
		if it, ok := want[sym]; !ok || it.Main != w.Main() || it.Sub != w.Sub() {
			delete(s.watchers, sym) // 删除或改了周期：丢弃旧状态，重新加载
			delete(s.lastSlot, sym)
		}
	}
	for sym := range s.status {
		if _, ok := want[sym]; !ok {
			delete(s.status, sym)
			delete(s.charts, sym)
		}
	}
	s.mu.Unlock()

	notifier := s.notifier(set)
	for _, it := range set.Watch {
		if ctx.Err() != nil {
			return
		}
		sym := it.Symbol
		slot := now.Truncate(time.Duration(it.Sub) * time.Minute)
		s.mu.Lock()
		w := s.watchers[sym]
		due := force || w == nil || !s.lastSlot[sym].Equal(slot)
		s.mu.Unlock()
		if !due {
			continue
		}
		if w == nil {
			s.ensureName(sym)
			s.setStatus(&Status{Symbol: sym, Main: it.Main, Sub: it.Sub, State: "加载中"})
			w = New(Config{Symbol: sym, Servers: s.servers(), Timeout: s.opt.Timeout, Rules: s.rules(), Main: it.Main, Sub: it.Sub, HistoryDays: s.opt.HistoryDays})
			if err := w.Load(); err != nil {
				s.setStatus(&Status{Symbol: sym, Main: it.Main, Sub: it.Sub, State: "出错", Error: "初始化失败：" + err.Error()})
				s.report(sym, it.Main, now, fmt.Errorf("初始化失败：%w", err), notifier)
				continue
			}
			if w.CacheNote != "" {
				log.Printf("%s 行情加载：%s", sym, w.CacheNote)
			}
			s.mu.Lock()
			if cur, ok := s.wanted(sym); !ok || cur != it {
				s.mu.Unlock()
				continue
			}
			s.watchers[sym] = w
			s.mu.Unlock()
		}
		s.mu.Lock()
		s.lastSlot[sym] = slot
		s.mu.Unlock()
		if err := w.Poll(now); err != nil {
			s.markError(sym, "拉取失败："+err.Error())
			s.report(sym, it.Main, now, fmt.Errorf("拉取失败：%w", err), notifier)
			continue
		}
		events, conf, err := w.Step(ctx, now)
		if err != nil {
			s.markError(sym, "计算失败："+err.Error())
			s.report(sym, it.Main, now, fmt.Errorf("计算失败：%w", err), notifier)
			continue
		}
		s.report(sym, it.Main, now, nil, notifier)
		st := statusOf(sym, w, conf, now)
		charts := map[string]*Chart{"main": w.ChartOf(conf, PeriodName(w.Main()), true)}
		if sub, err := w.SubResult(ctx, now); err == nil {
			st.SubBrief = w.Display(signal.TrendShort(sub.Result))
			st.Levels = append(st.Levels, levelOf(PeriodName(w.Sub()), false, sub.Result, w))
			charts["sub"] = w.ChartOf(sub, PeriodName(w.Sub()), false)
		}
		if w.Main() != Day {
			if day, err := w.DayResult(ctx, now); err == nil {
				charts["day"] = w.ChartOf(day, "日线", false)
			}
		}
		s.mu.Lock()
		s.charts[sym] = charts
		s.mu.Unlock()
		s.setStatus(st)
		ids, err := s.store.AppendIDs("live", events)
		if err != nil {
			log.Println("保存事件失败：", err)
		}
		s.outbox.Put(notifier, events, ids)
	}
}

// ensureName 在后台取品种名称并存库（已有就跳过；取不到下次加载再试）。
func (s *Service) ensureName(sym string) {
	if s.store.Names()[sym] != "" {
		return
	}
	go func() {
		n, err := market.Name(sym, s.servers(), s.opt.Timeout)
		if err != nil || n == "" {
			if err != nil {
				log.Printf("%s 取名称失败：%v", sym, err)
			}
			return
		}
		s.store.SetName(sym, n)
	}()
}

// servers 返回设置里的通达信服务器，没设置就用启动参数。
func (s *Service) servers() []string {
	if v := s.store.Settings().Servers; len(v) > 0 {
		return v
	}
	return s.opt.Servers
}

// Reload 丢弃全部监控状态并重新加载（改了数据源设置后调用）。
func (s *Service) Reload() {
	s.mu.Lock()
	s.watchers = map[string]*Watcher{}
	s.lastSlot = map[string]time.Time{}
	s.mu.Unlock()
	s.Wake()
}

func (s *Service) wanted(sym string) (store.Item, bool) {
	for _, v := range s.store.Settings().Watch {
		if v.Symbol == sym {
			return v, true
		}
	}
	return store.Item{}, false
}

func (s *Service) notifier(set store.Settings) *notify.Webhook {
	if set.Webhook == "" || set.Notify == "none" {
		return nil
	}
	return &notify.Webhook{URL: set.Webhook, Filter: set.Rules.Filter()}
}

func statusOf(sym string, w *Watcher, a *Analysis, now time.Time) *Status {
	st := &Status{Symbol: sym, Main: w.Main(), Sub: w.Sub(), State: "运行中", Server: w.Server, LastPoll: now.In(Beijing).Format("2006-01-02 15:04:05"),
		Bar: w.Display(a.Bar), Trend: w.Display(a.Result.Trend), Position: w.Display(a.Result.Position),
		Phase: w.Display(a.Result.Primary.Phase), Detail: w.Display(a.Result.Primary.Detail), Background: w.BackgroundText(), Alerts: []Alert{},
		TrendBrief: w.Display(signal.TrendShort(a.Result)), Brief: w.Display(a.Result.Primary.Brief), DailyBrief: w.Display(w.BackgroundBrief())}
	if len(st.Bar) > 16 {
		st.Bar = st.Bar[:16]
	}
	st.BarBJ = st.Bar
	if tdx.IsUS(sym) {
		if t, err := time.ParseInLocation("2006-01-02 15:04", st.Bar, tdx.NewYork); err == nil {
			st.BarBJ = t.In(Beijing).Format("2006-01-02 15:04")
		}
	}
	if bg := w.BackgroundResult(); bg != nil {
		st.Levels = append(st.Levels, levelOf("日线", false, *bg, w))
	}
	st.Levels = append(st.Levels, levelOf(PeriodName(w.Main()), true, a.Result, w))
	st.Recent = []Alert{}
	for _, k := range signal.LatestPoints(a, 2) {
		st.Recent = append(st.Recent, Alert{Key: w.Display(k), Point: signal.PointName(k), Value: w.Display(a.State[k]), Desc: w.Display(a.Desc[k]), Short: w.Display(a.Short[k])})
	}
	for _, k := range signal.SortedKeys(a.State) {
		if k != "阶段" && signal.Alerting(k, a.State[k]) {
			st.Alerts = append(st.Alerts, Alert{Key: w.Display(k), Point: signal.PointName(k), Value: w.Display(a.State[k]), Desc: w.Display(a.Desc[k]), Short: w.Display(a.Short[k])})
		}
	}
	return st
}

func (s *Service) setStatus(st *Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st.Alerts == nil {
		st.Alerts = []Alert{}
	}
	s.status[st.Symbol] = st
}

// report 记录一次拉取结果；连续失败或恢复需要提醒时，记入信号记录并推送。
func (s *Service) report(sym string, main int, now time.Time, err error, notifier *notify.Webhook) {
	ev := s.health.Report(sym, now, err)
	if ev == nil {
		return
	}
	ev.Time, ev.Symbol, ev.Level = now.In(Beijing).Format("2006-01-02 15:04"), sym, PeriodName(main)
	ids, err2 := s.store.AppendIDs("live", []Event{*ev})
	if err2 != nil {
		log.Println("保存事件失败：", err2)
	}
	log.Printf("%s %s：%s（%s）", sym, ev.Kind, ev.To, ev.Message)
	s.outbox.Put(notifier, []Event{*ev}, ids)
}

func (s *Service) markError(sym, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status[sym]
	if st == nil {
		st = &Status{Symbol: sym, Alerts: []Alert{}}
		s.status[sym] = st
	}
	c := *st
	c.State, c.Error = "出错", msg
	s.status[sym] = &c
}

// Statuses 按自选顺序返回状态；尚未开始加载的显示为“等待中”。
func (s *Service) Statuses() ([]Status, string) {
	set := s.store.Settings()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Status, 0, len(set.Watch))
	for _, it := range set.Watch {
		if st := s.status[it.Symbol]; st != nil && st.Main == it.Main && st.Sub == it.Sub {
			out = append(out, *st)
		} else {
			out = append(out, Status{Symbol: it.Symbol, Main: it.Main, Sub: it.Sub, State: "等待中", Alerts: []Alert{}})
		}
	}
	next := ""
	if !s.nextPoll.IsZero() {
		next = s.nextPoll.In(Beijing).Format("2006-01-02 15:04:05")
	}
	return out, next
}

// StartReplay 启动一次历史回放，结果以 source=replay 存入记录（同一区间的旧回放记录会被替换）。
func (s *Service) StartReplay(symbol string, main, sub int, from, to string) (*Job, error) {
	if err := CheckPeriods(main, sub); err != nil {
		return nil, err
	}
	if _, err := time.Parse("2006-01-02", from); err != nil {
		return nil, fmt.Errorf("起始日期格式应为 YYYY-MM-DD")
	}
	if to == "" {
		to = time.Now().In(Beijing).Format("2006-01-02")
	} else if _, err := time.Parse("2006-01-02", to); err != nil {
		return nil, fmt.Errorf("结束日期格式应为 YYYY-MM-DD")
	}
	if to < from {
		return nil, fmt.Errorf("结束日期早于起始日期")
	}
	s.mu.Lock()
	j := &Job{ID: len(s.jobs) + 1, Symbol: symbol, Main: main, Sub: sub, From: from, To: to, State: "排队中", Started: time.Now().In(Beijing).Format("2006-01-02 15:04:05")}
	j.ctx, j.cancel = context.WithCancel(context.Background())
	s.jobs = append(s.jobs, j)
	s.mu.Unlock()
	go s.runReplay(j)
	return j, nil
}

func (s *Service) updateJob(j *Job, fn func(*Job)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(j)
}

func (s *Service) runReplay(j *Job) {
	s.replayMu.Lock()
	defer s.replayMu.Unlock()
	defer j.cancel()
	t0 := time.Now()
	fail := func(err error) {
		if j.ctx.Err() != nil {
			s.updateJob(j, func(j *Job) { j.State, j.Elapsed = "已取消", time.Since(t0).Round(time.Second).String() })
			return
		}
		s.updateJob(j, func(j *Job) {
			j.State, j.Error, j.Elapsed = "失败", err.Error(), time.Since(t0).Round(time.Second).String()
		})
	}
	if j.ctx.Err() != nil { // 排队时已取消
		fail(j.ctx.Err())
		return
	}
	s.updateJob(j, func(j *Job) { j.State = "加载数据" })
	// 次周期K线：回放起点至今 + 前面约 125 个交易日的预热
	from, _ := time.Parse("2006-01-02", j.From)
	days := int(time.Since(from).Hours()/24*5/7) + 10 + s.opt.HistoryDays
	w := New(Config{Symbol: j.Symbol, Servers: s.servers(), Timeout: s.opt.Timeout, Rules: s.rules(), Main: j.Main, Sub: j.Sub, HistoryDays: days})
	if err := w.Load(); err != nil {
		fail(fmt.Errorf("加载数据失败：%w", err))
		return
	}
	if j.ctx.Err() != nil {
		fail(j.ctx.Err())
		return
	}
	if err := s.store.DropReplay(j.Symbol, PeriodName(j.Main), j.From, j.To); err != nil {
		fail(err)
		return
	}
	s.updateJob(j, func(j *Job) { j.State = "回放中" })
	_, err := Replay(j.ctx, w, j.From, j.To, func(e Event) {
		// 发现一条写一条，回放中即可在记录里查到
		if err := s.store.Append("replay", []Event{e}); err != nil {
			log.Println("保存回放事件失败：", err)
		}
		s.updateJob(j, func(j *Job) {
			j.Events++
			if signal.PointName(e.Key) != "" && signal.Alerting(e.Key, e.To) {
				j.Points++
			}
		})
	}, func(done, total int) {
		s.updateJob(j, func(j *Job) { j.Done, j.Total = done, total })
	})
	if err != nil {
		fail(err)
		return
	}
	s.updateJob(j, func(j *Job) { j.State, j.Elapsed = "完成", time.Since(t0).Round(time.Second).String() })
}

func (s *Service) Jobs() []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Job, len(s.jobs))
	for i, j := range s.jobs {
		out[i] = *j
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID > out[b].ID })
	return out
}

// CancelReplay 取消排队中或运行中的回放；已跑完的时点结果保留在记录里。
func (s *Service) CancelReplay(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.ID == id {
			switch j.State {
			case "完成", "失败", "已取消":
				return fmt.Errorf("任务已结束")
			}
			j.cancel()
			if j.State == "排队中" {
				j.State = "已取消"
			} else {
				j.State = "取消中"
			}
			return nil
		}
	}
	return fmt.Errorf("没有这个任务")
}

// Chart 返回某只股票某个级别（day/main/sub）最近一轮算出的图表数据。
func (s *Service) Chart(sym, level string) *Chart {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.charts[sym][level]
}
