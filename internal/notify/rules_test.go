package notify

import (
	"testing"

	"github.com/imvmi/ChanAlert/internal/signal"
)

func TestRules(t *testing.T) {
	f := DefaultRules().Filter()
	cases := []struct {
		e    signal.Event
		want bool
	}{
		{signal.Event{Kind: "信号", Key: "一买:L0 2026-11-04 10:45", To: "待定"}, false}, // 默认不推待定
		{signal.Event{Kind: "信号", Key: "一买:L0 2026-11-04 10:45", To: "疑似"}, true},
		{signal.Event{Kind: "信号", Key: "一买:L0 2026-11-04 10:45", To: "失效（触及L0）"}, false},
		{signal.Event{Kind: "信号", Key: "三卖:2026-11-24 10:00", To: "观察窗口"}, false},
		{signal.Event{Kind: "信号", Key: "二买:L2 2026-12-08 11:30", To: "窗口关闭（上涨笔成立）"}, false},
		{signal.Event{Kind: "盘中预警", Key: "三买:2026-12-08 23:00", To: "观察窗口"}, true},
		{signal.Event{Kind: "背景", Key: "背景", To: "x"}, false},
		{signal.Event{Kind: "阶段", Key: "阶段", To: "x"}, false},
	}
	for _, c := range cases {
		if got := f(c.e); got != c.want {
			t.Errorf("%+v: got %v", c.e, got)
		}
	}
	if StateCategory("窗口关闭（上涨笔成立）") != "窗口关闭" || StateCategory("已走出上涨笔，窗口关闭") != "窗口关闭" {
		t.Error("category")
	}
}
