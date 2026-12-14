package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/market"
	"github.com/imvmi/ChanAlert/internal/market/tdx"
	"github.com/imvmi/ChanAlert/internal/notify"
	"github.com/imvmi/ChanAlert/internal/store"
	"github.com/imvmi/ChanAlert/internal/update"
	"github.com/imvmi/ChanAlert/internal/watch"
)

type store_Longbridge = store.Longbridge

//go:embed static
var static embed.FS

func init() { mime.AddExtensionType(".webmanifest", "application/manifest+json") }

// Handler 返回网页和 /api 接口。设置了访问密码（界面“设置 → 账户”，或环境变量
// CHANALERT_PASSWORD）时，除登录接口和静态页面外都要先登录。restart 在“设置 → 更新”
// 装好新版本后调用，由调用方关闭服务并重启进程。
func Handler(svc *watch.Service, store *Store, envPassword string, restart func()) http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(static, "static")
	files := http.FileServer(http.FS(sub))
	etags := map[string]string{} // 内嵌文件没有修改时间，用内容哈希做 ETag，更新程序后浏览器即取新文件
	fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(sub, p)
			sum := sha256.Sum256(b)
			etags["/"+p] = `"` + hex.EncodeToString(sum[:8]) + `"`
		}
		return nil
	})
	etags["/"] = etags["/index.html"]
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		if e, ok := etags[r.URL.Path]; ok {
			w.Header().Set("ETag", e)
		}
		files.ServeHTTP(w, r)
	}))
	auth := newAuth(store, envPassword)
	auth.routes(mux)

	mux.HandleFunc("GET /api/chart", func(w http.ResponseWriter, r *http.Request) {
		c := svc.Chart(r.URL.Query().Get("symbol"), r.URL.Query().Get("level"))
		if c == nil {
			http.Error(w, "还没有这个级别的数据（新加的品种要等第一轮计算完成）", http.StatusNotFound)
			return
		}
		writeJSON(w, c)
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		st, next := svc.Statuses()
		now := time.Now().In(watch.Beijing)
		stats, _ := store.Stats(now.Format("2006-01-02"))
		var active, errs int
		for _, x := range st {
			active += len(x.Alerts)
			if x.State == "出错" {
				errs++
			}
		}
		writeJSON(w, map[string]any{"symbols": st, "nextPoll": next, "now": now.Format("2006-01-02 15:04:05"),
			"stats":        map[string]int{"watching": len(st), "active": active, "today": stats.TodayPoints, "errors": errs, "records": stats.Records},
			"longbridgeOK": market.LongbridgeConfigured(), "names": store.Names()})
	})
	mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
		svc.Wake()
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/symbols", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Symbol string
			Main   int
			Sub    int
		}
		if !readJSON(w, r, &req) {
			return
		}
		if req.Main == 0 {
			req.Main, req.Sub = 30, 5
		}
		if err := watch.CheckPeriods(req.Main, req.Sub); err != nil {
			httpError(w, err, http.StatusBadRequest)
			return
		}
		var added, updated []string
		lbOK := market.LongbridgeConfigured() // 须在 Update 外取：它会读设置
		_, err := store.Update(func(s *Settings) error {
			for _, raw := range strings.FieldsFunc(req.Symbol, func(c rune) bool { return c == ',' || c == ' ' || c == '，' }) {
				sym, err := watch.Normalize(raw)
				if err != nil {
					return err
				}
				if tdx.IsUS(sym) && !lbOK {
					return fmt.Errorf("美股行情需要长桥凭证，请先在“设置 → 数据源”里填写")
				}
				it, found := Item{Symbol: sym, Main: req.Main, Sub: req.Sub}, false
				for i, v := range s.Watch {
					if v.Symbol == sym {
						found = true
						if v != it {
							s.Watch[i] = it
							updated = append(updated, sym)
						}
					}
				}
				if !found {
					s.Watch = append(s.Watch, it)
					added = append(added, sym)
				}
			}
			return nil
		})
		if err != nil {
			httpError(w, err, http.StatusBadRequest)
			return
		}
		svc.Wake()
		writeJSON(w, map[string]any{"added": added, "updated": updated})
	})
	mux.HandleFunc("DELETE /api/symbols/{symbol}", func(w http.ResponseWriter, r *http.Request) {
		sym := r.PathValue("symbol")
		_, err := store.Update(func(s *Settings) error {
			out := s.Watch[:0]
			for _, v := range s.Watch {
				if v.Symbol != sym {
					out = append(out, v)
				}
			}
			s.Watch = out
			return nil
		})
		if err != nil {
			httpError(w, err, http.StatusInternalServerError)
			return
		}
		svc.Wake()
		writeJSON(w, map[string]any{"ok": true})
	})

	notifyView := func(set Settings) map[string]any {
		return map[string]any{"webhook": set.Webhook, "paused": set.Notify == "none", "rules": set.Rules}
	}
	mux.HandleFunc("GET /api/settings/notify", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, notifyView(store.Settings())) })
	mux.HandleFunc("PUT /api/settings/notify", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Webhook string       `json:"webhook"`
			Paused  bool         `json:"paused"`
			Rules   notify.Rules `json:"rules"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		req.Webhook = strings.TrimSpace(req.Webhook)
		if req.Webhook != "" {
			if u, err := url.Parse(req.Webhook); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				httpError(w, fmt.Errorf("webhook 地址必须是 http(s) 网址"), http.StatusBadRequest)
				return
			}
		}
		valid := map[string]bool{"一买": true, "二买": true, "三买": true, "一卖": true, "二卖": true, "三卖": true,
			"待定": true, "疑似": true, "确认": true, "观察窗口": true, "成立": true, "失效": true, "窗口关闭": true}
		for _, v := range append(append([]string{}, req.Rules.Points...), req.Rules.States...) {
			if !valid[v] {
				httpError(w, fmt.Errorf("未知的推送项 %q", v), http.StatusBadRequest)
				return
			}
		}
		notify := "on"
		if req.Paused {
			notify = "none"
		}
		set, err := store.Update(func(s *Settings) error { s.Webhook, s.Notify, s.Rules = req.Webhook, notify, req.Rules; return nil })
		if err != nil {
			httpError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, notifyView(set))
	})

	sourceView := func() map[string]any {
		set := store.Settings()
		ci, _ := store.CacheInfo()
		mask := func(v string) string {
			if len(v) <= 8 {
				return strings.Repeat("•", len(v))
			}
			return v[:4] + strings.Repeat("•", 6) + v[len(v)-4:]
		}
		exp, days, expOK := market.LongbridgeExpiry()
		cnH, usH := tdx.UpcomingHolidays(time.Now(), 4)
		return map[string]any{"tokenExpires": exp, "tokenDays": days, "tokenKnown": expOK, "sessions": tdx.Sessions(), "cnHolidays": cnH, "usHolidays": usH, "calendarUntil": tdx.CNCalendarUntil, "servers": set.Servers, "defaultServers": strings.Split(market.DefaultServers, ","), "cache": set.Cache, "cacheInfo": ci,
			"longbridge": map[string]any{"appKey": set.Longbridge.AppKey, "appSecret": mask(set.Longbridge.AppSecret), "accessToken": mask(set.Longbridge.AccessToken)},
			"lbRegion":   set.LBRegion, "longbridgeOK": market.LongbridgeConfigured(), "longbridgeEnv": !set.Longbridge.Set() && market.LongbridgeConfigured()}
	}
	mux.HandleFunc("GET /api/settings/source", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, sourceView()) })
	mux.HandleFunc("PUT /api/settings/source", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Servers    *[]string `json:"servers"`
			Cache      *bool     `json:"cache"`
			LBRegion   *string   `json:"lbRegion"`
			Longbridge *struct {
				AppKey, AppSecret, AccessToken string
				Clear                          bool
			} `json:"longbridge"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		reload := false
		_, err := store.Update(func(s *Settings) error {
			if req.Servers != nil {
				var list []string
				for _, v := range *req.Servers {
					if v = strings.TrimSpace(v); v == "" {
						continue
					}
					if _, port, err := net.SplitHostPort(v); err != nil || port == "" {
						return fmt.Errorf("服务器地址 %q 应为 IP:端口，如 110.41.147.114:7709", v)
					}
					list = append(list, v)
				}
				s.Servers, reload = list, true
			}
			if req.Cache != nil {
				s.Cache = *req.Cache
			}
			if v := req.LBRegion; v != nil && *v != s.LBRegion {
				if *v != "" && *v != "cn" {
					return fmt.Errorf("接入点只能是 cn 或留空")
				}
				s.LBRegion, reload = *v, true
			}
			if l := req.Longbridge; l != nil {
				if l.Clear {
					s.Longbridge = store_Longbridge{}
				} else {
					// 掩码原样提交表示不改
					keep := func(v, old string) string {
						if v = strings.TrimSpace(v); strings.Contains(v, "•") {
							return old
						}
						return v
					}
					s.Longbridge = store_Longbridge{AppKey: strings.TrimSpace(l.AppKey), AppSecret: keep(l.AppSecret, s.Longbridge.AppSecret), AccessToken: keep(l.AccessToken, s.Longbridge.AccessToken)}
					if !s.Longbridge.Set() {
						return fmt.Errorf("长桥凭证三项都要填写")
					}
				}
				reload = true
			}
			return nil
		})
		if err != nil {
			httpError(w, err, http.StatusBadRequest)
			return
		}
		if req.Longbridge != nil || req.LBRegion != nil {
			market.ResetLongbridge()
		}
		if reload {
			svc.Reload()
		}
		writeJSON(w, sourceView())
	})
	mux.HandleFunc("POST /api/settings/longbridge/test", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, market.TestLongbridge(r.Context()))
	})
	mux.HandleFunc("POST /api/cache/clear", func(w http.ResponseWriter, r *http.Request) {
		if err := store.DropBars("", 0); err != nil {
			httpError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, sourceView())
	})
	mux.HandleFunc("POST /api/webhook/test", func(w http.ResponseWriter, r *http.Request) {
		set := store.Settings()
		if set.Webhook == "" {
			httpError(w, fmt.Errorf("还没有设置 webhook 地址"), http.StatusBadRequest)
			return
		}
		body, _ := json.Marshal(map[string]string{"title": "[测试] 听缠通知", "description": "这是一条从监控界面手动发送的测试消息，时间 " + time.Now().In(watch.Beijing).Format("2006-01-02 15:04:05")})
		resp, err := (&http.Client{Timeout: 10 * time.Second}).Post(set.Webhook, "application/json", bytes.NewReader(body))
		if err != nil {
			httpError(w, fmt.Errorf("发送失败：%w", err), http.StatusBadGateway)
			return
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			httpError(w, fmt.Errorf("webhook 返回 %s", resp.Status), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "status": resp.Status})
	})

	mux.HandleFunc("GET /api/events", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		limit, _ := strconv.Atoi(v.Get("limit"))
		if limit <= 0 || limit > 2000 {
			limit = 500
		}
		offset, _ := strconv.Atoi(v.Get("offset"))
		recs, total, err := store.Query(Query{Symbol: v.Get("symbol"), Point: v.Get("point"), Kind: v.Get("kind"), Source: v.Get("source"),
			From: v.Get("from"), To: v.Get("to"), Text: v.Get("q"), Active: v.Get("active") == "1", Limit: limit, Offset: offset})
		if err != nil {
			httpError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"events": recs, "total": total, "symbols": store.Symbols(), "names": store.Names()})
	})

	mux.HandleFunc("POST /api/replays/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		if err := svc.CancelReplay(id); err != nil {
			httpError(w, err, http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /api/replays", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, svc.Jobs()) })
	mux.HandleFunc("POST /api/replays", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Symbol, From, To string
			Main, Sub        int
		}
		if !readJSON(w, r, &req) {
			return
		}
		sym, err := watch.Normalize(req.Symbol)
		if err != nil {
			httpError(w, err, http.StatusBadRequest)
			return
		}
		if req.Main == 0 {
			req.Main, req.Sub = 30, 5
		}
		j, err := svc.StartReplay(sym, req.Main, req.Sub, req.From, req.To)
		if err != nil {
			httpError(w, err, http.StatusBadRequest)
			return
		}
		writeJSON(w, j)
	})

	updateView := func() map[string]any {
		return map[string]any{"version": update.Current(), "os": runtime.GOOS, "arch": runtime.GOARCH, "asset": update.AssetName(), "samePID": update.SamePID, "pid": os.Getpid()}
	}
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, updateView()) })
	mux.HandleFunc("POST /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		rel, err := update.Latest(ctx)
		if err != nil {
			httpError(w, err, http.StatusBadGateway)
			return
		}
		writeJSON(w, rel)
	})
	mux.HandleFunc("POST /api/update/apply", func(w http.ResponseWriter, r *http.Request) {
		// 普通表单不能带这个 Content-Type，防止别的网站诱导浏览器跨站提交
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			httpError(w, fmt.Errorf("请求格式错误"), http.StatusUnsupportedMediaType)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
		defer cancel()
		v, err := update.Apply(ctx)
		if err != nil {
			httpError(w, err, http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "version": v})
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		go func() { time.Sleep(500 * time.Millisecond); restart() }()
	})

	return auth.wrap(mux)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		httpError(w, fmt.Errorf("请求格式错误：%w", err), http.StatusBadRequest)
		return false
	}
	return true
}

func httpError(w http.ResponseWriter, err error, code int) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
