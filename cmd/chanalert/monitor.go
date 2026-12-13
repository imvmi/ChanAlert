// chanalert monitor：命令行版实时监控和回放（不带网页）。
//
//	实时：  chanalert monitor -symbols sz002984,sh600000
//	换周期：chanalert monitor -symbols sh000001 -main 60 -sub 15     （-main day 为日线主周期）
//	回放：  chanalert monitor -symbols sz002984 -replay-from 2026-11-17 -replay-to 2026-11-25
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/chanlun"
	"github.com/imvmi/ChanAlert/internal/market"
	"github.com/imvmi/ChanAlert/internal/notify"
	"github.com/imvmi/ChanAlert/internal/signal"
	"github.com/imvmi/ChanAlert/internal/watch"
)

// Console 把事件打印到终端。
type Console struct{ JSON bool }

func (c Console) Notify(e signal.Event) error {
	if c.JSON {
		b, _ := json.Marshal(e)
		fmt.Println(string(b))
		return nil
	}
	from := e.From
	if from == "" {
		from = "新出现"
	}
	switch e.Kind {
	case "背景":
		fmt.Printf("[%s] %s 背景更新  %s\n", e.Time, e.Symbol, e.Message)
	default:
		fmt.Printf("[%s] %s %s %s  %s：%s → %s  （%sK线 %s）%s\n", e.Time, e.Symbol, e.Level, e.Kind, e.Key, from, e.To, e.Level, e.Bar, e.Message)
	}
	return nil
}

func runMonitor(args []string) {
	flag := flag.NewFlagSet("monitor", flag.ExitOnError)
	symbols := flag.String("symbols", "", "股票代码，逗号分隔，如 sz002984,600000；指数须带前缀")
	interval := flag.Duration("interval", 0, "轮询间隔，默认等于次周期")
	minBars := flag.Int("min-bars", 120, "每个级别的最少有效K线")
	unit := flag.String("unit", "pen", "构造中枢、判断买卖点的单位：pen（笔）或 seg（线段）")
	historyDays := flag.Int("history-days", 125, "初始拉取的次周期K线覆盖的交易日数")
	mainP := flag.String("main", "30", "主周期：5/15/30/60（分钟）或 day")
	subP := flag.Int("sub", 5, "次周期：1/5/15/30（分钟），须小于主周期")
	servers := flag.String("servers", market.DefaultServers, "通达信服务器")
	timeout := flag.Duration("timeout", 10*time.Second, "单次请求超时")
	from := flag.String("replay-from", "", "回放起始日期 YYYY-MM-DD；设置后进入回放模式")
	to := flag.String("replay-to", "", "回放结束日期（含），默认为最近交易日")
	jsonOut := flag.Bool("json", false, "事件以 JSON 行输出")
	once := flag.Bool("once", false, "实时模式只跑一轮")
	webhook := flag.String("webhook", "", "webhook 地址；默认读环境变量 CHANALERT_WEBHOOK，再读本目录 .webhook 文件")
	scope := flag.String("notify", "buy", "webhook 投递范围：buy=按默认规则只发买点，all=所有事件，none=不发")
	flag.Parse(args)
	var list []string
	for _, s := range strings.Split(*symbols, ",") {
		if s = normalize(s); s != "" {
			list = append(list, s)
		}
	}
	if len(list) == 0 {
		fmt.Fprintln(os.Stderr, "请用 -symbols 指定股票")
		os.Exit(2)
	}
	mainMin := watch.Day
	if *mainP != "day" {
		fmt.Sscan(*mainP, &mainMin)
	}
	if err := watch.CheckPeriods(mainMin, *subP); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *interval == 0 {
		*interval = time.Duration(*subP) * time.Minute
	}
	con := Console{JSON: *jsonOut}
	var hook *notify.Webhook
	if *from == "" && *scope != "none" { // 回放只打印，不发 webhook
		if url := webhookURL(*webhook); url != "" {
			hook = &notify.Webhook{URL: url}
			if *scope == "buy" {
				hook.Filter = notify.DefaultRules().Filter()
			}
			fmt.Fprintf(os.Stderr, "webhook 已启用（%s）\n", *scope)
		}
	}
	n := func(e signal.Event) {
		con.Notify(e)
		if hook != nil && hook.Wants(e) {
			if _, err := hook.Send(e); err != nil {
				fmt.Fprintln(os.Stderr, "通知失败：", err)
			}
		}
	}
	ws := map[string]*watch.Watcher{}
	for _, s := range list {
		w := watch.New(watch.Config{Symbol: s, Servers: strings.Split(*servers, ","), Timeout: *timeout, Rules: rules(*minBars, *unit), Main: mainMin, Sub: *subP, HistoryDays: *historyDays})
		t0 := time.Now()
		if err := w.Load(); err != nil {
			fmt.Fprintln(os.Stderr, s, "初始化失败：", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "%s 初始化完成（%s，%.1fs）\n", s, w.Server, time.Since(t0).Seconds())
		ws[s] = w
	}
	ctx := context.Background()
	if *from != "" {
		replay(ctx, list, ws, *from, *to, n)
		return
	}
	for {
		now := time.Now()
		for _, s := range list {
			w := ws[s]
			if err := w.Poll(now); err != nil {
				fmt.Fprintln(os.Stderr, s, "拉取失败：", err)
				continue
			}
			first := w.Baseline()
			t0 := time.Now()
			events, conf, err := w.Step(ctx, now)
			if err != nil {
				fmt.Fprintln(os.Stderr, s, "计算失败：", err)
				continue
			}
			if first {
				printBaseline(s, conf, w)
				fmt.Fprintf(os.Stderr, "  （计算耗时 %.2fs）\n", time.Since(t0).Seconds())
			}
			for _, e := range events {
				n(e)
			}
		}
		if *once {
			return
		}
		wait := time.Hour
		for _, s := range list {
			wait = min(wait, watch.NextPollFor(time.Now(), *interval, s))
		}
		time.Sleep(wait)
	}
}

func printBaseline(s string, a *watch.Analysis, w *watch.Watcher) {
	fmt.Printf("== %s 基线（%s主周期，%s次周期；最后一根主周期K线 %s）\n", s, watch.PeriodName(w.Main()), watch.PeriodName(w.Sub()), w.Display(a.Bar))
	if bg := w.BackgroundText(); bg != "" {
		fmt.Println("   " + bg)
	}
	fmt.Printf("   （下面只列处在待定/疑似/确认/观察窗口的买卖点）\n   主周期：%s；%s\n   主判断：%s —— %s\n", a.Result.Trend, a.Result.Position, w.Display(a.Result.Primary.Phase), w.Display(a.Result.Primary.Detail))
	for _, k := range signal.SortedKeys(a.State) {
		if k != "阶段" && signal.Alerting(k, a.State[k]) {
			fmt.Printf("   %s：%s（%s）\n", w.Display(k), w.Display(a.State[k]), w.Display(a.Desc[k]))
		}
	}
}

func replay(ctx context.Context, list []string, ws map[string]*watch.Watcher, from, to string, n func(signal.Event)) {
	for _, s := range list {
		t0 := time.Now()
		steps := 0
		conf, err := watch.Replay(ctx, ws[s], from, to, n, func(done, total int) { steps = total })
		if err != nil {
			fmt.Fprintln(os.Stderr, s, err)
			continue
		}
		_ = conf // 基线已在回放起点建立
		fmt.Fprintf(os.Stderr, "%s 回放 %d 个次周期时点，用时 %.1fs\n", s, steps, time.Since(t0).Seconds())
	}
}

func webhookURL(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if v := os.Getenv("CHANALERT_WEBHOOK"); v != "" {
		return v
	}
	if b, err := os.ReadFile(".webhook"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return ""
}

func normalize(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	v, err := watch.Normalize(s)
	if err != nil {
		fmt.Fprintln(os.Stderr, "跳过：", err)
	}
	return v
}

func rules(minBars int, unit string) chanlun.Config {
	c := chanlun.DefaultConfig()
	c.MinBars, c.Unit = minBars, unit
	return c
}
