// chanalert：听缠，缠论买卖点监控。带网页界面：监控品种、买卖点记录、历史回放、设置。
//
//	./bin/chanalert                         # 打开 http://127.0.0.1:9966
//	./bin/chanalert -addr 0.0.0.0:9966      # 允许局域网访问（建议在“设置 → 账户”里设访问密码）
//	./bin/chanalert monitor -symbols ...    # 命令行版监控 / 回放（不带网页），见 chanalert monitor -h
//	./bin/chanalert inspect -symbol M2705   # 打印某个品种当前的笔、中枢、买卖点，用于核对
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/imvmi/ChanAlert/internal/market"
	"github.com/imvmi/ChanAlert/internal/store"
	"github.com/imvmi/ChanAlert/internal/update"
	"github.com/imvmi/ChanAlert/internal/watch"
	"github.com/imvmi/ChanAlert/internal/web"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "monitor":
			runMonitor(os.Args[2:])
			return
		case "inspect":
			runInspect(os.Args[2:])
			return
		case "version", "-version", "--version":
			fmt.Println(update.Current())
			return
		}
	}
	addr := flag.String("addr", "127.0.0.1:9966", "监听地址")
	dataDir := flag.String("data", "data", "数据目录（数据库 chanalert.db 放在这里）")
	minBars := flag.Int("min-bars", 120, "每个级别的最少有效K线")
	unit := flag.String("unit", "pen", "构造中枢、判断买卖点的单位：pen（笔）或 seg（线段，级别高一级、信号更少）")
	historyDays := flag.Int("history-days", 125, "实时监控初始拉取的次周期K线覆盖的交易日数")
	servers := flag.String("servers", market.DefaultServers, "通达信服务器")
	timeout := flag.Duration("timeout", 10*time.Second, "单次请求超时")
	flag.Parse()

	update.Cleanup()
	store, err := store.Open(*dataDir)
	if err != nil {
		log.Fatal("打开数据库失败：", err)
	}
	market.Cache = store
	market.CacheEnabled = func() bool { return store.Settings().Cache }
	market.LongbridgeCreds = func() (string, string, string) {
		l := store.Settings().Longbridge
		return l.AppKey, l.AppSecret, l.AccessToken
	}
	market.LongbridgeRegion = func() string { return store.Settings().LBRegion }
	svc := watch.NewService(watch.Options{Servers: strings.Split(*servers, ","), Timeout: *timeout, MinBars: *minBars, HistoryDays: *historyDays, Unit: *unit}, store)
	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// 设置里“更新”装好新版本后请求重启：和收到退出信号一样先停监控、关端口和数据库，再 exec 新程序
	ctx, cancel := context.WithCancel(sigCtx)
	restart := make(chan struct{}, 1)
	svcDone := make(chan struct{})
	go func() { svc.Run(ctx); close(svcDone) }()

	password := os.Getenv("CHANALERT_PASSWORD")
	requestRestart := func() {
		select {
		case restart <- struct{}{}:
			cancel()
		default:
		}
	}
	srv := &http.Server{Addr: *addr, Handler: web.Handler(svc, store, password, requestRestart), ReadHeaderTimeout: 10 * time.Second}
	srvDone := make(chan struct{})
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
		close(srvDone)
	}()
	log.Printf("听缠 ChanAlert %s：http://%s （数据库 %s）", update.Current(), *addr, filepath.Join(*dataDir, "chanalert.db"))
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		store.Close()
		log.Fatal(err)
	}
	cancel()
	<-srvDone
	select {
	case <-svcDone:
	case <-time.After(10 * time.Second):
	}
	store.Close()
	select {
	case <-restart:
		log.Printf("已更新，正在重启")
		if err := update.Restart(); err != nil {
			log.Fatal(err)
		}
	default:
	}
}
