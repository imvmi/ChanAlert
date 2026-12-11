package web

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// 访问密码：界面里设置的存为 PBKDF2 哈希；环境变量 CHANALERT_PASSWORD 优先（此时界面里不能改）。
// 登录后发一个 30 天有效的 Cookie（时间戳 + HMAC），改密码后旧 Cookie 全部失效。
// 也接受 HTTP Basic 认证（用户名任意），方便脚本调用接口。

const (
	cookieName = "chanalert_session"
	sessionTTL = 30 * 24 * time.Hour
	pbkdfIter  = 120000
)

type auth struct {
	store *Store
	env   string
}

func newAuth(st *Store, env string) *auth {
	a := &auth{store: st, env: env}
	if st.Settings().Secret == "" {
		b := make([]byte, 32)
		rand.Read(b)
		st.Update(func(s *Settings) error { s.Secret = hex.EncodeToString(b); return nil })
	}
	return a
}

func hashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	k, _ := pbkdf2.Key(sha256.New, pw, salt, pbkdfIter, 32)
	return hex.EncodeToString(salt) + "$" + hex.EncodeToString(k)
}

func checkHash(pw, stored string) bool {
	salt, want, ok := strings.Cut(stored, "$")
	if !ok {
		return false
	}
	sb, err1 := hex.DecodeString(salt)
	wb, err2 := hex.DecodeString(want)
	if err1 != nil || err2 != nil {
		return false
	}
	k, _ := pbkdf2.Key(sha256.New, pw, sb, pbkdfIter, len(wb))
	return subtle.ConstantTimeCompare(k, wb) == 1
}

// required 报告是否需要登录。
func (a *auth) required() bool { return a.env != "" || a.store.Settings().Password != "" }

func (a *auth) check(pw string) bool {
	if a.env != "" {
		return subtle.ConstantTimeCompare([]byte(pw), []byte(a.env)) == 1
	}
	h := a.store.Settings().Password
	return h != "" && checkHash(pw, h)
}

// sign 以密钥和当前密码（哈希）签名，改密码即令旧会话失效。
func (a *auth) sign(ts string) string {
	set := a.store.Settings()
	m := hmac.New(sha256.New, []byte(set.Secret))
	m.Write([]byte(ts + "|" + set.Password + "|" + a.env))
	return hex.EncodeToString(m.Sum(nil))
}

func (a *auth) session(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	ts, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || time.Since(time.Unix(t, 0)) > sessionTTL {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(a.sign(ts)))
}

func (a *auth) ok(r *http.Request) bool {
	if !a.required() || a.session(r) {
		return true
	}
	_, p, basic := r.BasicAuth()
	return basic && a.check(p)
}

func (a *auth) setCookie(w http.ResponseWriter, r *http.Request) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: ts + "." + a.sign(ts), Path: "/", MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
}

func (a *auth) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"required": a.required(), "loggedIn": a.ok(r), "env": a.env != ""})
	})
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Password string }
		if !readJSON(w, r, &req) {
			return
		}
		if !a.required() {
			writeJSON(w, map[string]any{"ok": true})
			return
		}
		if !a.check(req.Password) {
			time.Sleep(700 * time.Millisecond) // 拖慢暴力尝试
			httpError(w, fmt.Errorf("密码不对"), http.StatusUnauthorized)
			return
		}
		a.setCookie(w, r)
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1})
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("PUT /api/settings/password", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Old, New string }
		if !readJSON(w, r, &req) {
			return
		}
		if a.env != "" {
			httpError(w, fmt.Errorf("密码由环境变量 CHANALERT_PASSWORD 设置，界面里不能修改"), http.StatusBadRequest)
			return
		}
		if a.required() && !a.check(req.Old) {
			time.Sleep(700 * time.Millisecond)
			httpError(w, fmt.Errorf("当前密码不对"), http.StatusBadRequest)
			return
		}
		if req.New != "" && len([]rune(req.New)) < 6 {
			httpError(w, fmt.Errorf("新密码至少 6 位"), http.StatusBadRequest)
			return
		}
		h := ""
		if req.New != "" {
			h = hashPassword(req.New)
		}
		if _, err := a.store.Update(func(s *Settings) error { s.Password = h; return nil }); err != nil {
			httpError(w, err, http.StatusInternalServerError)
			return
		}
		if h != "" {
			a.setCookie(w, r) // 当前设备保持登录
		}
		writeJSON(w, map[string]any{"ok": true, "required": a.required()})
	})
}

// wrap 拦截未登录的 /api 请求（登录相关接口除外）；页面文件本身不拦，由前端显示登录页。
func (a *auth) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") && p != "/api/me" && p != "/api/login" && p != "/api/logout" && !a.ok(r) {
			httpError(w, fmt.Errorf("需要登录"), http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
