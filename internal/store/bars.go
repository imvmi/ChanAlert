package store

import (
	"sort"
	"time"

	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

func sortStrings(v []string) { sort.Strings(v) }

// 下面实现 source.BarStore：行情K线缓存放在 bars 表（代码、周期类别、Unix 秒为主键）。

const barsMax = 100000 // 每个品种每个周期最多保留的K线数

// LoadBars 返回缓存的K线（按时间升序）；since>0 时只返回该 Unix 秒及之后的。
func (s *Store) LoadBars(symbol string, category uint16, since int64) ([]tdx.Bar, error) {
	rows, err := s.db.Query(`SELECT t, open, high, low, close, volume, amount, invalid FROM bars WHERE symbol = ? AND category = ? AND t >= ? ORDER BY t`, symbol, category, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tdx.Bar
	for rows.Next() {
		var t int64
		b := tdx.Bar{Symbol: symbol}
		if err := rows.Scan(&t, &b.Open, &b.High, &b.Low, &b.Close, &b.Volume, &b.Amount, &b.Invalid); err != nil {
			return nil, err
		}
		b.Time = time.Unix(t, 0).In(beijing)
		out = append(out, b)
	}
	return out, rows.Err()
}

// LastBars 返回缓存里最后 n 根K线的时间（升序）和总根数，用来判断能否衔接。
func (s *Store) LastBars(symbol string, category uint16, n int) ([]tdx.Bar, int, error) {
	var total int
	if err := s.db.QueryRow(`SELECT count(*) FROM bars WHERE symbol = ? AND category = ?`, symbol, category).Scan(&total); err != nil {
		return nil, 0, err
	}
	var since int64
	err := s.db.QueryRow(`SELECT coalesce(min(t), 0) FROM (SELECT t FROM bars WHERE symbol = ? AND category = ? ORDER BY t DESC LIMIT ?)`, symbol, category, n).Scan(&since)
	if err != nil {
		return nil, 0, err
	}
	bars, err := s.LoadBars(symbol, category, since)
	return bars, total, err
}

// PutBars 写入K线：replace 时先清空该品种该周期；否则用 bars 覆盖 bars[0] 及之后的部分。
func (s *Store) PutBars(symbol string, category uint16, bars []tdx.Bar, replace bool) error {
	if len(bars) > barsMax {
		bars = bars[len(bars)-barsMax:]
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	switch {
	case replace:
		_, err = tx.Exec(`DELETE FROM bars WHERE symbol = ? AND category = ?`, symbol, category)
	case len(bars) > 0:
		_, err = tx.Exec(`DELETE FROM bars WHERE symbol = ? AND category = ? AND t >= ?`, symbol, category, bars[0].Time.Unix())
	}
	if err != nil {
		return err
	}
	st, err := tx.Prepare(`INSERT OR REPLACE INTO bars(symbol, category, t, open, high, low, close, volume, amount, invalid) VALUES(?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, b := range bars {
		if _, err := st.Exec(symbol, category, b.Time.Unix(), b.Open, b.High, b.Low, b.Close, b.Volume, b.Amount, b.Invalid); err != nil {
			return err
		}
	}
	if !replace {
		// 超出上限的最早部分删掉
		_, err = tx.Exec(`DELETE FROM bars WHERE symbol = ? AND category = ? AND t < (SELECT coalesce(min(t), 0) FROM (SELECT t FROM bars WHERE symbol = ? AND category = ? ORDER BY t DESC LIMIT ?))`, symbol, category, symbol, category, barsMax)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DropBars 删除某品种某周期的缓存；symbol 为空时清空全部缓存。
func (s *Store) DropBars(symbol string, category uint16) error {
	var err error
	if symbol == "" {
		_, err = s.db.Exec(`DELETE FROM bars`)
	} else {
		_, err = s.db.Exec(`DELETE FROM bars WHERE symbol = ? AND category = ?`, symbol, category)
	}
	return err
}

// CacheInfo 是缓存概况（设置页显示）。
type CacheInfo struct {
	Symbols int   `json:"symbols"`
	Bars    int   `json:"bars"`
	Bytes   int64 `json:"bytes"` // 整个数据库文件大小
}

func (s *Store) CacheInfo() (ci CacheInfo, err error) {
	err = s.db.QueryRow(`SELECT count(DISTINCT symbol), count(*) FROM bars`).Scan(&ci.Symbols, &ci.Bars)
	var pages, size int64
	s.db.QueryRow(`PRAGMA page_count`).Scan(&pages)
	s.db.QueryRow(`PRAGMA page_size`).Scan(&size)
	ci.Bytes = pages * size
	return
}
