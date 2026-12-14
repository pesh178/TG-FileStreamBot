package bot

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"go.uber.org/zap"
)

func chain(middlewares []telegram.Middleware, next tg.Invoker) tg.Invoker {
	for i := len(middlewares) - 1; i >= 0; i-- {
		next = middlewares[i].Handle(next)
	}
	return next
}

func TestConnInitRetrySucceedsAfterTransient(t *testing.T) {
	var attempts atomic.Int32
	invoker := telegram.InvokeFunc(func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		if attempts.Add(1) < 3 {
			return tgerr.New(400, connNotInitedType)
		}
		return nil
	})

	mw := []telegram.Middleware{
		connInitRetry{log: zap.NewNop(), attempts: connInitAttempts, delay: time.Millisecond},
	}
	if err := chain(mw, invoker).Invoke(context.Background(), &tg.MessagesForwardMessagesRequest{}, nil); err != nil {
		t.Fatalf("invoke returned error: %v", err)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("attempts = %d, want 3", got)
	}
}

func TestConnInitRetryGivesUp(t *testing.T) {
	var attempts atomic.Int32
	invoker := telegram.InvokeFunc(func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		attempts.Add(1)
		return tgerr.New(400, connNotInitedType)
	})

	mw := []telegram.Middleware{
		connInitRetry{log: zap.NewNop(), attempts: connInitAttempts, delay: time.Millisecond},
	}
	err := chain(mw, invoker).Invoke(context.Background(), &tg.HelpGetConfigRequest{}, nil)
	if !tgerr.Is(err, connNotInitedType) {
		t.Fatalf("error = %v, want %s", err, connNotInitedType)
	}
	if got := attempts.Load(); got != connInitAttempts {
		t.Fatalf("attempts = %d, want %d", got, connInitAttempts)
	}
}

func TestConnInitRetryPassesThroughOtherErrors(t *testing.T) {
	var attempts atomic.Int32
	invoker := telegram.InvokeFunc(func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		attempts.Add(1)
		return tgerr.New(400, "CHAT_ID_INVALID")
	})

	mw := []telegram.Middleware{
		connInitRetry{log: zap.NewNop(), attempts: connInitAttempts, delay: time.Millisecond},
	}
	if err := chain(mw, invoker).Invoke(context.Background(), &tg.HelpGetConfigRequest{}, nil); !tgerr.Is(err, "CHAT_ID_INVALID") {
		t.Fatalf("error = %v, want CHAT_ID_INVALID", err)
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("attempts = %d, want 1", got)
	}
}

func TestConnInitRetryStopsOnCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	invoker := telegram.InvokeFunc(func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		cancel()
		return tgerr.New(400, connNotInitedType)
	})

	mw := []telegram.Middleware{
		connInitRetry{log: zap.NewNop(), attempts: connInitAttempts, delay: time.Second},
	}
	start := time.Now()
	if err := chain(mw, invoker).Invoke(ctx, &tg.HelpGetConfigRequest{}, nil); err == nil {
		t.Fatal("invoke returned nil, want error")
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("retry waited %v despite a canceled context", d)
	}
}

// The middleware chain handed to the clients must carry the retry.
func TestGetFloodMiddlewareRetriesConnNotInited(t *testing.T) {
	var attempts atomic.Int32
	invoker := telegram.InvokeFunc(func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		if attempts.Add(1) < 2 {
			return tgerr.New(400, connNotInitedType)
		}
		return nil
	})

	if err := chain(GetFloodMiddleware(zap.NewNop()), invoker).Invoke(context.Background(), &tg.HelpGetConfigRequest{}, nil); err != nil {
		t.Fatalf("invoke returned error: %v", err)
	}
	if got := attempts.Load(); got != 2 {
		t.Fatalf("attempts = %d, want 2", got)
	}
}
