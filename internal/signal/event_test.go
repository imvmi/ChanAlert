package signal

import "testing"

func TestDiffer(t *testing.T) {
	id := func(s string) string { return s }
	d := NewDiffer()
	a := &Analysis{Bar: "2026-12-01T10:00", State: map[string]string{"阶段": "下跌"}}
	if ev := d.Diff(a, nil, "t1", "M2705", "5分钟", id); len(ev) != 0 {
		t.Fatalf("第一次只建立基线，得到 %v", ev)
	}
	b := &Analysis{Bar: "2026-12-01T10:05", State: map[string]string{"阶段": "下跌", "一买:L0 2026-12-01 10:00": "待定", "三买:2026-11-30 21:00": "失效"}}
	ev := d.Diff(b, nil, "t2", "M2705", "5分钟", id)
	if len(ev) != 2 {
		t.Fatalf("得到 %v", ev)
	}
	for _, e := range ev {
		switch e.Key {
		case "一买:L0 2026-12-01 10:00":
			if e.From != "" || e.To != "待定" {
				t.Fatalf("新出现的一买：%+v", e)
			}
		case "三买:2026-11-30 21:00":
			if e.From != "补记" {
				t.Fatalf("事后才出现的已结束信号应为补记：%+v", e)
			}
		}
	}
	// 盘中预警：同一根未走完的K线上只报一次
	p := &Analysis{Bar: "2026-12-01T10:10", State: map[string]string{"阶段": "下跌", "一买:L0 2026-12-01 10:00": "疑似", "三买:2026-11-30 21:00": "失效"}}
	if ev := d.Diff(b, p, "t3", "M2705", "5分钟", id); len(ev) != 1 || ev[0].Kind != "盘中预警" {
		t.Fatalf("盘中预警：%v", ev)
	}
	if ev := d.Diff(b, p, "t4", "M2705", "5分钟", id); len(ev) != 0 {
		t.Fatalf("重复的盘中预警：%v", ev)
	}
}
