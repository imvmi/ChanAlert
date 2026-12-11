// Package notify 是推送层：按用户勾选的规则过滤事件，经 webhook 投递（失败重试、后台排队），
// 以及数据拉取连续失败、恢复时生成提醒。
package notify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/imvmi/ChanAlert/internal/signal"
)

// Webhook 以 POST JSON {"title","description"} 投递事件。Filter 为 nil 时全部投递。
type Webhook struct {
	URL    string
	Client *http.Client
	Filter func(signal.Event) bool
}

// Wants 判断事件是否在推送规则内。
func (h Webhook) Wants(e signal.Event) bool { return h.Filter == nil || h.Filter(e) }

// RetryDelays 是失败后的重试间隔（共发 1+len 次）。网络错误、5xx 和 429 才重试，其余 4xx 直接算失败。
var RetryDelays = []time.Duration{3 * time.Second, 10 * time.Second, 30 * time.Second}

// Send 发送并在失败时重试，返回实际尝试的次数和最后一次的错误。
func (h Webhook) Send(e signal.Event) (attempts int, err error) {
	for {
		attempts++
		var retry bool
		retry, err = h.post(e)
		if err == nil || !retry || attempts > len(RetryDelays) {
			return attempts, err
		}
		time.Sleep(RetryDelays[attempts-1])
	}
}

func (h Webhook) post(e signal.Event) (retry bool, err error) {
	title, desc := Format(e)
	body, _ := json.Marshal(map[string]string{"title": title, "description": desc})
	c := h.Client
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := c.Post(h.URL, "application/json", bytes.NewReader(body))
	if err != nil {
		return true, err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return resp.StatusCode >= 500 || resp.StatusCode == 429, fmt.Errorf("webhook 返回 %s", resp.Status)
	}
	return false, nil
}

// Format 生成通知标题和正文。
func Format(e signal.Event) (string, string) {
	name := strings.SplitN(e.Key, ":", 2)[0]
	from := e.From
	if from == "" {
		from = "新出现"
	}
	title := fmt.Sprintf("[%s] %s %s：%s", e.Kind, e.Symbol, name, e.To)
	if e.Kind == "背景" {
		title = fmt.Sprintf("[背景] %s 日线阶段变化", e.Symbol)
	}
	desc := fmt.Sprintf("时间：%s\n级别：%s（K线 %s）\n%s：%s → %s\n%s", e.Time, e.Level, e.Bar, e.Key, from, e.To, e.Message)
	return title, desc
}

// Rules 是细化的推送规则（界面“设置 → 通知”里的勾选项）。
type Rules struct {
	Points     []string `json:"points"`     // 一买…三卖
	States     []string `json:"states"`     // 待定 / 疑似 / 确认 / 观察窗口 / 成立 / 失效 / 窗口关闭
	Intraday   bool     `json:"intraday"`   // 盘中预警（主周期K线未走完时的提前提示）
	Stage      bool     `json:"stage"`      // 走势阶段变化
	Background bool     `json:"background"` // 日线背景变化
	Health     *bool    `json:"health"`     // 数据拉取异常 / 恢复；未设置视为开启
}

// HealthOn 表示是否推送数据拉取异常 / 恢复（旧配置里没有这一项，默认开启）。
func (r Rules) HealthOn() bool { return r.Health == nil || *r.Health }

// DefaultRules 是默认的推送范围。
func DefaultRules() Rules {
	return Rules{Points: []string{"一买", "二买", "三买"}, States: []string{"疑似", "确认", "观察窗口"}, Intraday: true} // Health 为空即开启
}

// StateCategory 把买卖点状态文字归到推送规则里的一类。
func StateCategory(to string) string {
	switch {
	case strings.Contains(to, "失效") || strings.Contains(to, "撤销"):
		return "失效"
	case strings.Contains(to, "走强") || strings.Contains(to, "走弱"):
		return "成立"
	case strings.Contains(to, "窗口关闭") || strings.Contains(to, "关闭"):
		return "窗口关闭"
	}
	for _, s := range []string{"待定", "疑似", "确认", "观察窗口", "成立"} {
		if strings.Contains(to, s) {
			return s
		}
	}
	return ""
}

// Filter 返回按规则过滤事件的函数。
func (r Rules) Filter() func(signal.Event) bool {
	has := func(list []string, v string) bool {
		for _, x := range list {
			if x == v {
				return true
			}
		}
		return false
	}
	return func(e signal.Event) bool {
		switch {
		case e.From == "补记": // 事后才出现、已结束的信号只记录
			return false
		case strings.Contains(e.To, "撤销") && (strings.Contains(e.To, "未突破") || strings.Contains(e.To, "未跌破")): // 未确认过的三买被撤销：只记录不推送
			return false
		case e.Kind == "异常" || e.Kind == "恢复":
			return r.HealthOn()
		case e.Kind == "背景":
			return r.Background
		case e.Key == "阶段" || e.Kind == "阶段":
			return r.Stage
		case e.Kind == "盘中预警" && !r.Intraday:
			return false
		}
		return has(r.Points, signal.PointName(e.Key)) && has(r.States, StateCategory(e.To))
	}
}
