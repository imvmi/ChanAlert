package signal

import (
	"sort"
)

// Event 是一次状态变化。
type Event struct {
	Time    string `json:"time"`   // 产生事件的时刻（北京时间）
	Symbol  string `json:"symbol"` // 代码
	Level   string `json:"level"`  // 主级别名称（如 30分钟、日线）；日线背景为 daily
	Kind    string `json:"kind"`   // 信号 / 盘中预警 / 阶段 / 背景 / 异常 / 恢复
	Key     string `json:"key"`    // 例如 一买:L0 2026-11-20 10:30
	From    string `json:"from"`   // 之前的状态，空表示新出现；“补记”表示事后才出现的已结束信号
	To      string `json:"to"`     // 现在的状态
	Bar     string `json:"bar"`    // 依据的主级别K线
	Message string `json:"message"`
}

// Differ 保存上一次的状态，比较出变化。
type Differ struct {
	prev   map[string]string
	warned map[string]bool // 已报过的盘中预警（同一根未走完的K线上同一预警只报一次）
}

func NewDiffer() *Differ { return &Differ{warned: map[string]bool{}} }

// Baseline 报告下一次 Diff 是否只建立基线（不输出事件）。
func (d *Differ) Baseline() bool { return d.prev == nil }

// Diff 比较本次正式状态 conf（只含已走完的K线）与上一次，输出变化；preview 是含未走完K线的预览，
// 其中新进入待定、疑似、确认或观察窗口的买卖点作为“盘中预警”提前输出。第一次调用只建立基线。
// disp 把文字里的时间换成显示形式。
func (d *Differ) Diff(conf, preview *Analysis, stamp, symbol, level string, disp func(string) string) []Event {
	var events []Event
	if d.prev != nil {
		keys := make([]string, 0, len(conf.State))
		for k := range conf.State {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := conf.State[k]
			old, ok := d.prev[k]
			if ok && old == v {
				continue
			}
			from := disp(old)
			if !ok && k != "阶段" && !Alerting(k, v) {
				// 结构重算（或数据修正）后才出现、且已经结束的信号：记入信号记录但不推送
				from = "补记"
			}
			kind := "信号"
			if k == "阶段" {
				kind = "阶段"
			}
			events = append(events, Event{Time: stamp, Symbol: symbol, Level: level, Kind: kind, Key: disp(k), From: from, To: disp(v), Bar: disp(short(conf.Bar)), Message: disp(conf.Desc[k])})
		}
	}
	if preview != nil {
		for _, k := range SortedKeys(preview.State) {
			v := preview.State[k]
			if conf.State[k] == v || !Alerting(k, v) {
				continue
			}
			id := k + "|" + v + "|" + preview.Bar
			if d.warned[id] {
				continue
			}
			d.warned[id] = true
			events = append(events, Event{Time: stamp, Symbol: symbol, Level: level, Kind: "盘中预警", Key: disp(k), From: disp(conf.State[k]), To: disp(v), Bar: disp(short(preview.Bar)) + "（未走完）", Message: disp(preview.Desc[k]) + "；以该K线收盘确认为准"})
		}
	}
	d.prev = conf.State
	return events
}

// Clone 复制一份（回放时在副本上运行，成功后再取回）。
func (d *Differ) Clone() *Differ {
	c := &Differ{prev: d.prev, warned: make(map[string]bool, len(d.warned))}
	for k, v := range d.warned {
		c.warned[k] = v
	}
	return c
}
