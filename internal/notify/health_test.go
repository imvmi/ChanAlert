package notify

import (
	"errors"
	"testing"
	"time"
)

func TestHealth(t *testing.T) {
	h := NewHealth()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	fail := errors.New("拉取失败：timeout")
	var kinds []string
	report := func(min int, err error) {
		if ev := h.Report("M2705", now.Add(time.Duration(min)*time.Minute), err); ev != nil {
			kinds = append(kinds, ev.Kind+"/"+ev.To)
		}
	}
	for i := 0; i < 5; i++ { // 5 次失败只报一次
		report(i, fail)
	}
	report(6, nil)
	report(7, nil) // 正常时不再报
	report(8, fail)
	report(9, nil) // 只失败 1 次：不报
	if len(kinds) != 2 || kinds[0] != "异常/连续 3 次拉取失败" || kinds[1] != "恢复/已恢复" {
		t.Fatalf("got %v", kinds)
	}
}
