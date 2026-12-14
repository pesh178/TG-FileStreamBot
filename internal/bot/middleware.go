package bot

import (
	"context"
	"fmt"
	"time"

	"github.com/gotd/contrib/middleware/floodwait"
	"github.com/gotd/contrib/middleware/ratelimit"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"go.uber.org/zap"
	"golang.org/x/time/rate"
)

// Telegram answers CONNECTION_NOT_INITED when a request lands on a connection
// that has not finished registering itself with initConnection yet. gotd opens
// such a connection on every reconnect and when its pool grows, so the error is
// transient: the request never reached the method, and the very same request
// succeeds once the registration is acked.
//
// See telegram/internal/e2etest/retry.go in gotd, which retries the same type.
const (
	connNotInitedType = "CONNECTION_NOT_INITED"
	connInitAttempts  = 4
	connInitBaseDelay = 100 * time.Millisecond
)

// connInitRetry retries the request while Telegram reports that the connection
// is not initialized.
//
// Because the request is rejected before execution, retrying is safe for
// non-idempotent methods too (messages.forwardMessages, messages.sendMessage),
// no message is duplicated. It sits innermost, directly around the network, so
// a retry does not consume another rate limiter slot.
type connInitRetry struct {
	log      *zap.Logger
	attempts int
	delay    time.Duration
}

func (m connInitRetry) Handle(next tg.Invoker) telegram.InvokeFunc {
	return func(ctx context.Context, input bin.Encoder, output bin.Decoder) error {
		delay := m.delay
		for attempt := 1; ; attempt++ {
			err := next.Invoke(ctx, input, output)
			if err == nil {
				return nil
			}
			if !tgerr.Is(err, connNotInitedType) || attempt >= m.attempts {
				return err
			}

			m.log.Debug("Connection not initialized yet, retrying",
				zap.String("method", fmt.Sprintf("%T", input)),
				zap.Int("attempt", attempt),
				zap.Duration("delay", delay),
			)

			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return err
			}
			delay *= 2
		}
	}
}

func GetFloodMiddleware(log *zap.Logger) []telegram.Middleware {
	waiter := floodwait.NewSimpleWaiter().WithMaxRetries(10)
	ratelimiter := ratelimit.New(rate.Every(time.Millisecond*100), 5)
	return []telegram.Middleware{
		waiter,
		ratelimiter,
		connInitRetry{
			log:      log.Named("ConnInit"),
			attempts: connInitAttempts,
			delay:    connInitBaseDelay,
		},
	}
}
