package notify

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/imvmi/ChanAlert/internal/signal"
)

func TestWebhookRetry(t *testing.T) {
	old := RetryDelays
	RetryDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	defer func() { RetryDelays = old }()
	var n atomic.Int32
	codes := []int{500, 502, 200}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(codes[min(int(n.Add(1))-1, len(codes)-1)])
	}))
	defer srv.Close()
	h := Webhook{URL: srv.URL}
	if a, err := h.Send(signal.Event{Key: "一买"}); err != nil || a != 3 {
		t.Fatalf("attempts=%d err=%v", a, err)
	}
	codes = []int{500}
	n.Store(0)
	if a, err := h.Send(signal.Event{Key: "一买"}); err == nil || a != 4 {
		t.Fatalf("always 500: attempts=%d err=%v", a, err)
	}
	codes = []int{400}
	n.Store(0)
	if a, err := h.Send(signal.Event{Key: "一买"}); err == nil || a != 1 {
		t.Fatalf("400 不重试: attempts=%d err=%v", a, err)
	}
}
