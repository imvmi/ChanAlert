package chanlun

// Event 是一买记录的一次阶段变化。
type Event struct {
	Time  string `json:"time"`
	Stage string `json:"stage"`
	Note  string `json:"note"`
}

// Record 跟踪一个一买（Sell 为 true 时是一卖）从待定到成立、走强或失效的过程。
// L0 是引擎坐标（卖方向为镜像值），Extreme 是真实价格。
type Record struct {
	Sell     bool    `json:"sell"`
	L0       float64 `json:"-"`
	L0Index  int     `json:"-"`
	Extreme  float64 `json:"extreme"` // 一买为 L0 低点，一卖为 H0 高点
	L0Date   string  `json:"extreme_date"`
	Detected string  `json:"detected_date"`
	Stage    string  `json:"stage"`
	Ended    bool    `json:"ended"`
	Covered  bool    `json:"covered_by_sub"` // 识别时次级别数据已就绪
	Suspect  string  `json:"suspect_kind,omitempty"`
	History  []Event `json:"history"`
	Shape    *Shape  `json:"shape"`
}

// Set 记下一次阶段变化。
func (r *Record) Set(t, stage, note string) {
	r.Stage = stage
	r.History = append(r.History, Event{t, stage, note})
}

// Is 判断当前阶段，s 为 待定 / 疑似 / 确认 / 成立 / 走强 / 走弱。
func (r *Record) Is(s string) bool { return r.Stage == StageName(r.Sell, s) }

// Point 返回 "买" 或 "卖"。
func Point(sell bool) string {
	if sell {
		return "卖"
	}
	return "买"
}

func point(sell bool) string { return Point(sell) }

// Strong 是一买过了三笔仍没有二买、但直接走出反转时的阶段名：一买为“走强”，一卖为“走弱”。
func Strong(sell bool) string { return map[bool]string{false: "走强", true: "走弱"}[sell] }

// StageName 生成 第一买点（待定）、第一卖点（确认）这样的名称。
func StageName(sell bool, s string) string { return "第一" + point(sell) + "点（" + s + "）" }

func price(sell bool, v float64) float64 {
	if sell {
		return -v
	}
	return v
}
