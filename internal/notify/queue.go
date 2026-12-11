package notify

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/imvmi/ChanAlert/internal/signal"
)

// Outbox 把要推送的事件放进后台队列按顺序发送；失败会重试，结果通过 Done 回报（记在信号记录上）。
type Outbox struct {
	queue chan delivery
	// Done 收到每条事件的推送结果：status 为 sent / failed，msg 为说明。id 是事件在信号记录里的编号。
	Done func(id int64, status, msg string)
}

type delivery struct {
	h  Webhook
	e  signal.Event
	id int64
}

// NewOutbox 创建一个最多排队 size 条的发送队列。
func NewOutbox(size int, done func(id int64, status, msg string)) *Outbox {
	return &Outbox{queue: make(chan delivery, size), Done: done}
}

// Put 把规则范围内的事件放进队列；ids 与 events 一一对应（可以短于 events）。
func (o *Outbox) Put(h *Webhook, events []signal.Event, ids []int64) {
	if h == nil {
		return
	}
	for i, e := range events {
		if !h.Wants(e) {
			continue
		}
		var id int64
		if i < len(ids) {
			id = ids[i]
		}
		select {
		case o.queue <- delivery{h: *h, e: e, id: id}:
		default:
			log.Println("推送队列已满，丢弃：", e.Symbol, e.Key)
			o.done(id, "failed", "推送队列已满")
		}
	}
}

func (o *Outbox) done(id int64, status, msg string) {
	if id > 0 && o.Done != nil {
		o.Done(id, status, msg)
	}
}

// Run 逐条发送队列里的事件，直到 ctx 结束。
func (o *Outbox) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case d := <-o.queue:
			n, err := d.h.Send(d.e)
			status, msg := "sent", ""
			if n > 1 {
				msg = fmt.Sprintf("重试 %d 次后成功", n-1)
			}
			if err != nil {
				status, msg = "failed", fmt.Sprintf("尝试 %d 次均失败：%v", n, err)
				log.Printf("推送失败 %s %s：%s", d.e.Symbol, d.e.Key, msg)
			}
			o.done(d.id, status, msg)
		}
	}
}

// FailAlertAfter：同一品种连续这么多次拉取（或初始化、计算）失败后提醒一次“异常”，恢复后再提醒“恢复”。
const FailAlertAfter = 3

// Health 统计每个品种连续失败的次数。
type Health struct {
	mu      sync.Mutex
	fails   map[string]int
	since   map[string]time.Time
	alerted map[string]bool
}

func NewHealth() *Health {
	return &Health{fails: map[string]int{}, since: map[string]time.Time{}, alerted: map[string]bool{}}
}

// Report 记下一次拉取结果（err 为 nil 表示成功），需要提醒时返回事件（只填了 Kind、Key、From、To、Message）。
// 中断期间只提醒一次；只失败一两次就恢复的不提醒。
func (h *Health) Report(sym string, now time.Time, err error) *signal.Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		if h.fails[sym] == 0 {
			h.since[sym] = now
		}
		h.fails[sym]++
		if h.fails[sym] >= FailAlertAfter && !h.alerted[sym] {
			h.alerted[sym] = true
			return &signal.Event{Kind: "异常", Key: "数据拉取", To: fmt.Sprintf("连续 %d 次拉取失败", h.fails[sym]), Message: err.Error() + "；恢复后会再通知"}
		}
		return nil
	}
	var ev *signal.Event
	if h.alerted[sym] {
		mins := int(now.Sub(h.since[sym]).Round(time.Minute) / time.Minute)
		ev = &signal.Event{Kind: "恢复", Key: "数据拉取", From: "异常", To: "已恢复", Message: fmt.Sprintf("连续失败 %d 次后恢复，中断约 %d 分钟（从 %s 起）；期间的K线已在恢复后补算", h.fails[sym], max(1, mins), h.since[sym].In(beijing).Format("01-02 15:04"))}
	}
	delete(h.fails, sym)
	delete(h.since, sym)
	delete(h.alerted, sym)
	return ev
}

var beijing = time.FixedZone("Asia/Shanghai", 8*3600)
