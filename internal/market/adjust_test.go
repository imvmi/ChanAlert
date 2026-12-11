package market

import (
	"math"
	"testing"
	"time"

	"github.com/imvmi/ChanAlert/internal/market/tdx"
)

func TestAdjuster(t *testing.T) {
	day := func(d string, c float64) tdx.Bar {
		tm, _ := time.ParseInLocation("2006-01-02", d, Beijing)
		return tdx.Bar{Time: tm, Open: c, High: c, Low: c, Close: c, Volume: 100}
	}
	daily := []tdx.Bar{day("2026-06-01", 10), day("2026-06-02", 10), day("2026-06-03", 6)}
	ex, _ := time.ParseInLocation("2006-01-02", "2026-06-03", Beijing)
	// 每 10 股派 2 元、送 5 股：参考价 = (10×10 − 2) ÷ 15 = 6.5333…
	actions := []tdx.XDXR{{Date: ex, Category: 1, Fenhong: 2, Songzhuangu: 5}}
	a, err := NewAdjuster(daily, actions, "2026-06-03")
	if err != nil {
		t.Fatal(err)
	}
	k, ok := a.Scale("2026-06-02")
	if want := 98.0 / 15 / 10; !ok || math.Abs(k-want) > 1e-12 {
		t.Fatalf("前复权比例 %v（期望 %v）", k, want)
	}
	if k, ok := a.Scale("2026-06-03"); !ok || k != 1 {
		t.Fatalf("锚点当天应为 1，得到 %v", k)
	}
	// 截至除权前一天：价格不变
	b, _ := NewAdjuster(daily, actions, "2026-06-02")
	if k, ok := b.Scale("2026-06-01"); !ok || k != 1 {
		t.Fatalf("除权前不应调整，得到 %v", k)
	}
	if _, ok := b.Scale("2026-06-03"); ok {
		t.Fatal("asOf 之后不应有因子")
	}
}
