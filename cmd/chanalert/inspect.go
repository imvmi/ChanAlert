package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/market"
	"github.com/imvmi/ChanAlert/internal/signal"
	"github.com/imvmi/ChanAlert/internal/watch"
)

// runInspect 打印某个品种当前主周期的笔端点、中枢、走势判断和买卖点，用于人工核对。
func runInspect(args []string) {
	fs := flag.NewFlagSet("inspect", flag.ExitOnError)
	sym := fs.String("symbol", "", "代码，如 M2705、sz002984")
	mainP := fs.String("main", "30", "主周期：5/15/30/60（分钟）或 day")
	sub := fs.Int("sub", 5, "次周期（分钟）")
	seg := fs.Bool("segments", false, "打印线段和线段中枢（默认打印笔和笔中枢）")
	unit := fs.String("unit", "pen", "构造中枢、判断买卖点的单位：pen（笔）或 seg（线段）")
	all := fs.Bool("all", false, "列出全部买卖点（默认只列正在进行的）")
	fs.Parse(args)
	if *sym == "" {
		fmt.Fprintln(os.Stderr, "用法：chanalert inspect -symbol M2705 [-main 30] [-sub 5]")
		os.Exit(2)
	}
	main := watch.Day
	if *mainP != "day" {
		fmt.Sscan(*mainP, &main)
	}
	symbol, err := watch.Normalize(*sym)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	w := watch.New(watch.Config{Symbol: symbol, Main: main, Sub: *sub, Servers: strings.Split(market.DefaultServers, ","), Timeout: 10 * time.Second, Rules: rules(120, *unit)})
	if err := w.Load(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	now := time.Now()
	w.Poll(now)
	a, err := w.Analyze(context.Background(), now)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	e := a.Engine
	at := func(i int) string { return w.Display(e.Time(i)) }
	piv, cs, notes := e.Structure(*seg)
	fmt.Printf("%s %s  最新K线 %s  收盘 %.3f  笔端点 %d\n", symbol, watch.PeriodName(main), w.Display(a.Bar), e.Bars[len(e.Bars)-1].Close, len(e.Pivots()))
	for i, p := range piv {
		kind := "底"
		if p.Top {
			kind = "顶"
		}
		fmt.Printf("  S%-3d %s %s %.3f\n", i, at(p.Bar), kind, p.Price)
	}
	for k, c := range cs {
		fmt.Printf("中枢 C%d 段%d-%d 核心 %.3f–%.3f 波动 %.3f–%.3f  %s ~ %s %s\n", k, c.First, c.Last, c.ZD, c.ZG, c.DD, c.GG, at(piv[c.First].Bar), at(piv[c.Last+1].Bar), notes[k])
	}
	fmt.Println("走势：", a.Result.Trend, "|", a.Result.Position)
	fmt.Println("判断：", w.Display(a.Result.Primary.Brief))
	for _, k := range signal.SortedKeys(a.State) {
		if signal.PointName(k) != "" && (*all || signal.Alerting(k, a.State[k])) {
			fmt.Printf("%s  %s  %s\n", w.Display(k), w.Display(a.State[k]), w.Display(a.Short[k]))
		}
	}
}
