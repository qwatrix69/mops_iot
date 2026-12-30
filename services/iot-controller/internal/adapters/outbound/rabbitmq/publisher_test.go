package rabbitmq

import (
	"context"
	"errors"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestConfirm(t *testing.T) {
	for _, tc := range []struct{ ack, returned, success bool }{
		{true, false, true}, {true, true, false}, {false, false, false},
	} {
		a := make(chan amqp.Confirmation, 1)
		r := make(chan amqp.Return, 1)
		if tc.returned {
			r <- amqp.Return{ReplyText: "NO_ROUTE"}
		}
		a <- amqp.Confirmation{Ack: tc.ack}
		if err := waitForConfirm(t.Context(), a, r); (err == nil) != tc.success {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(waitForConfirm(ctx, nil, nil), context.Canceled) {
		t.Fatal("ignored cancellation")
	}
}
