// Package store 是听缠的本地数据库（SQLite，单文件 <data>/chanalert.db）：
// 界面配置、监控品种、买卖点记录，以及行情K线缓存。
package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/imvmi/ChanAlert/internal/notify"
	"github.com/imvmi/ChanAlert/internal/signal"
)

// Item 是一只监控标的及其周期：Main 为主周期分钟数（1440 为日线），Sub 为次周期分钟数。
type Item struct {
	Symbol string `json:"symbol"`
	Main   int    `json:"main"`
	Sub    int    `json:"sub"`
}

// Longbridge 是长桥 OpenAPI 凭证（美股行情）。
type Longbridge struct {
	AppKey      string `json:"appKey"`
	AppSecret   string `json:"appSecret"`
	AccessToken string `json:"accessToken"`
}

func (l Longbridge) Set() bool { return l.AppKey != "" && l.AppSecret != "" && l.AccessToken != "" }

// Settings 是界面上可改的全部配置。每个字段在 settings 表里存一行（键 → JSON 值）。
type Settings struct {
	Watch      []Item       `json:"watch"`
	Webhook    string       `json:"webhook"`
	Notify     string       `json:"notify"` // none=暂停推送，其他值按 Rules 推送
	Rules      notify.Rules `json:"rules"`
	Cache      bool         `json:"cache"`   // 是否把行情K线缓存在本地数据库
	Servers    []string     `json:"servers"` // 通达信服务器，空表示用内置列表
	Longbridge Longbridge   `json:"longbridge"`
	LBRegion   string       `json:"lbRegion"` // 长桥接入点：cn=国内（.cn），其他=海外（.com）
	Password   string       `json:"password"` // 访问密码哈希（salt$sha256），空表示不需要密码
	Secret     string       `json:"secret"`   // 登录 Cookie 的签名密钥
}

func (s Settings) clone() Settings {
	s.Watch = append([]Item(nil), s.Watch...)
	s.Servers = append([]string(nil), s.Servers...)
	s.Rules.Points = append([]string(nil), s.Rules.Points...)
	s.Rules.States = append([]string(nil), s.Rules.States...)
	return s
}

// fields 列出 settings 表里的键和对应字段，读写都按这张表。
func (s *Settings) fields() map[string]any {
	return map[string]any{"watch": &s.Watch, "webhook": &s.Webhook, "notify": &s.Notify, "notifyRules": &s.Rules, "cache": &s.Cache,
		"servers": &s.Servers, "longbridge": &s.Longbridge, "longbridgeRegion": &s.LBRegion, "password": &s.Password, "secret": &s.Secret}
}

// Record 是持久化的一条事件。Source 为 live（实时监控）或 replay（历史回放）。
type Record struct {
	ID        int64  `json:"id"`
	Source    string `json:"source"`
	Point     string `json:"point"`  // 一买…三卖；非买卖点事件为空
	Side      string `json:"side"`   // buy / sell / ""
	Active    bool   `json:"active"` // 变化后的状态是否为待定/疑似/确认/观察窗口
	Recorded  string `json:"recorded"`
	Notify    string `json:"notify"`    // ""（不在推送规则内或未配置）/ sent / failed
	NotifyMsg string `json:"notifyMsg"` // 重试次数或失败原因
	signal.Event
}

type Store struct {
	db       *sql.DB
	mu       sync.Mutex // 保护 settings 缓存
	settings Settings
}

const schema = `
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	source TEXT NOT NULL, symbol TEXT NOT NULL, level TEXT NOT NULL, kind TEXT NOT NULL,
	key TEXT NOT NULL, point TEXT NOT NULL, side TEXT NOT NULL, active INTEGER NOT NULL,
	from_state TEXT NOT NULL, to_state TEXT NOT NULL, time TEXT NOT NULL, bar TEXT NOT NULL,
	message TEXT NOT NULL, recorded TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS events_time ON events(time DESC, id DESC);
CREATE INDEX IF NOT EXISTS events_symbol ON events(symbol, time DESC);
CREATE TABLE IF NOT EXISTS names (symbol TEXT PRIMARY KEY, name TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS bars (
	symbol TEXT NOT NULL, category INTEGER NOT NULL, t INTEGER NOT NULL,
	open REAL, high REAL, low REAL, close REAL, volume REAL, amount REAL, invalid INTEGER,
	PRIMARY KEY (symbol, category, t)) WITHOUT ROWID;
`

// Open 打开（或新建）<dir>/chanalert.db。
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, "chanalert.db")
	db, err := sql.Open("sqlite", "file:"+p+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite 单写者；串行化最省事
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("初始化数据库：%w", err)
	}
	// 旧库补列：推送结果
	for _, col := range []string{"notify", "notify_msg"} {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('events') WHERE name = ?`, col).Scan(&n)
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE events ADD COLUMN ` + col + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				db.Close()
				return nil, fmt.Errorf("升级数据库：%w", err)
			}
		}
	}
	os.Chmod(p, 0o600)
	s := &Store{db: db, settings: Settings{Notify: "on", Cache: true, Rules: notify.DefaultRules()}}
	rows, err := db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	f := s.settings.fields()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil && f[k] != nil {
			json.Unmarshal([]byte(v), f[k])
		}
	}
	rows.Close()
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.clone()
}

// Update 修改配置并只写回有变化的键。
func (s *Store) Update(fn func(*Settings) error) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.settings.clone()
	if err := fn(&c); err != nil {
		return s.settings.clone(), err
	}
	oldF, newF := s.settings.fields(), c.fields()
	tx, err := s.db.Begin()
	if err != nil {
		return s.settings.clone(), err
	}
	defer tx.Rollback()
	for k, v := range newF {
		nb, _ := json.Marshal(v)
		ob, _ := json.Marshal(oldF[k])
		if string(nb) == string(ob) {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, string(nb)); err != nil {
			return s.settings.clone(), err
		}
	}
	if err := tx.Commit(); err != nil {
		return s.settings.clone(), err
	}
	s.settings = c
	return c.clone(), nil
}

func newRecord(source string, e signal.Event) Record {
	r := Record{Source: source, Event: e, Point: signal.PointName(e.Key), Recorded: time.Now().In(beijing).Format("2006-01-02 15:04:05")}
	switch {
	case strings.HasSuffix(r.Point, "买"):
		r.Side = "buy"
	case strings.HasSuffix(r.Point, "卖"):
		r.Side = "sell"
	}
	r.Active = signal.Alerting(e.Key, e.To)
	return r
}

// Append 追加事件。
func (s *Store) Append(source string, events []signal.Event) error {
	_, err := s.AppendIDs(source, events)
	return err
}

// SetNotify 记下某条事件的推送结果。
func (s *Store) SetNotify(id int64, status, msg string) error {
	_, err := s.db.Exec(`UPDATE events SET notify = ?, notify_msg = ? WHERE id = ?`, status, msg, id)
	return err
}

// AppendIDs 追加事件并返回各自的 id。
func (s *Store) AppendIDs(source string, events []signal.Event) ([]int64, error) {
	if len(events) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(events))
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	st, err := tx.Prepare(`INSERT INTO events(source, symbol, level, kind, key, point, side, active, from_state, to_state, time, bar, message, recorded) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	for _, e := range events {
		r := newRecord(source, e)
		res, err := st.Exec(r.Source, r.Symbol, r.Level, r.Kind, r.Key, r.Point, r.Side, r.Active, r.From, r.To, r.Time, r.Bar, r.Message, r.Recorded)
		if err != nil {
			return nil, err
		}
		id, _ := res.LastInsertId()
		ids = append(ids, id)
	}
	return ids, tx.Commit()
}

// DropReplay 删除某只股票某主周期（及日线背景）在 [from, to] 日期内的回放记录（重新回放同一区间前调用）。
func (s *Store) DropReplay(symbol, level, from, to string) error {
	_, err := s.db.Exec(`DELETE FROM events WHERE source = 'replay' AND symbol = ? AND (level = ? OR level = 'daily') AND substr(time, 1, 10) BETWEEN ? AND ?`, symbol, level, from, to)
	return err
}

// Query 是记录查询条件，空值表示不限。
type Query struct {
	Symbol string // 精确匹配
	Point  string // 一买…三卖，或 buy / sell / points（所有买卖点）
	Kind   string // 信号 / 盘中预警 / 阶段 / 背景
	Source string // live / replay
	From   string // YYYY-MM-DD
	To     string
	Text   string // 在代码、买卖点、状态和说明里搜索
	Active bool   // 只看进入待定/疑似/确认/观察窗口的事件
	Limit  int
	Offset int
}

func (s *Store) Query(q Query) (out []Record, total int, err error) {
	var where []string
	var args []any
	add := func(cond string, a ...any) { where = append(where, cond); args = append(args, a...) }
	if q.Symbol != "" {
		add("symbol = ?", q.Symbol)
	}
	if q.Kind == "异常" { // 数据异常：包括异常和恢复
		add("kind IN (?, ?)", "异常", "恢复")
	} else if q.Kind != "" {
		add("kind = ?", q.Kind)
	}
	if q.Source != "" {
		add("source = ?", q.Source)
	}
	if q.From != "" {
		add("substr(time, 1, 10) >= ?", q.From)
	}
	if q.To != "" {
		add("substr(time, 1, 10) <= ?", q.To)
	}
	if q.Active {
		add("active = 1")
	}
	switch q.Point {
	case "":
	case "points":
		add("point <> ''")
	case "buy", "sell":
		add("side = ?", q.Point)
	default:
		add("point = ?", q.Point)
	}
	if t := strings.TrimSpace(q.Text); t != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(t) + "%"
		add(`(symbol LIKE ? ESCAPE '\' OR key LIKE ? ESCAPE '\' OR to_state LIKE ? ESCAPE '\' OR message LIKE ? ESCAPE '\' OR symbol IN (SELECT symbol FROM names WHERE name LIKE ? ESCAPE '\'))`, like, like, like, like, like)
	}
	w := ""
	if len(where) > 0 {
		w = " WHERE " + strings.Join(where, " AND ")
	}
	if err = s.db.QueryRow(`SELECT count(*) FROM events`+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if q.Limit <= 0 {
		q.Limit = 500
	}
	rows, err := s.db.Query(`SELECT id, source, symbol, level, kind, key, point, side, active, from_state, to_state, time, bar, message, recorded, notify, notify_msg FROM events`+w+
		` ORDER BY time DESC, id DESC LIMIT ? OFFSET ?`, append(args, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out = []Record{}
	for rows.Next() {
		var r Record
		if err := rows.Scan(&r.ID, &r.Source, &r.Symbol, &r.Level, &r.Kind, &r.Key, &r.Point, &r.Side, &r.Active, &r.From, &r.To, &r.Time, &r.Bar, &r.Message, &r.Recorded, &r.Notify, &r.NotifyMsg); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// Stats 是首页统计：今日（北京时间）新出现的有效买卖点数、全部记录数。
type Stats struct {
	TodayPoints int `json:"todayPoints"`
	Records     int `json:"records"`
}

func (s *Store) Stats(today string) (st Stats, err error) {
	err = s.db.QueryRow(`SELECT count(*), coalesce(sum(source = 'live' AND active = 1 AND point <> '' AND substr(time, 1, 10) = ?), 0) FROM events`, today).Scan(&st.Records, &st.TodayPoints)
	return
}

// Symbols 返回记录里出现过的代码和监控中的代码（供筛选下拉框）。
func (s *Store) Symbols() []string {
	seen := map[string]bool{}
	var out []string
	if rows, err := s.db.Query(`SELECT DISTINCT symbol FROM events`); err == nil {
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil && !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
		rows.Close()
	}
	for _, v := range s.Settings().Watch {
		if !seen[v.Symbol] {
			seen[v.Symbol] = true
			out = append(out, v.Symbol)
		}
	}
	sortStrings(out)
	return out
}

// Names 返回已保存的品种名称（代码 → 名称）。
func (s *Store) Names() map[string]string {
	out := map[string]string{}
	rows, err := s.db.Query(`SELECT symbol, name FROM names`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	return out
}

// SetName 保存品种名称。
func (s *Store) SetName(symbol, name string) error {
	_, err := s.db.Exec(`INSERT INTO names(symbol, name) VALUES(?, ?) ON CONFLICT(symbol) DO UPDATE SET name = excluded.name`, symbol, name)
	return err
}

var beijing = time.FixedZone("Asia/Shanghai", 8*3600)
