// Package lobby provides generated, domain-specific services.
// A normal application obtains Queries and Actions from a majsoul.Client.
// BindQueries and BindActions allow testing with a caller's own transport.
package lobby

import (
	"context"
	"errors"

	"google.golang.org/protobuf/proto"
)

// Invoker is the adapter contract for a custom transport. It must populate
// response or return an error. The SDK does not export its session invoker.
type Invoker func(ctx context.Context, name string, request, response proto.Message) error

var (
	// ErrUnbound means the service does not have a transport.
	ErrUnbound = errors.New("lobby: unbound service")
	// ErrNilRequest means the caller omitted a required request message.
	ErrNilRequest = errors.New("lobby: nil request")
)

func invoke[T proto.Message](ctx context.Context, call Invoker, name string, req proto.Message, out T) (T, error) {
	var zero T
	if call == nil {
		return zero, ErrUnbound
	}
	if req == nil || !req.ProtoReflect().IsValid() {
		return zero, ErrNilRequest
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if err := call(ctx, name, req, out); err != nil {
		return zero, err
	}
	return out, nil
}

// Protected wraps a response that carries a short-lived access token. Its
// fields are private, so encoding/json yields {}. Regular formatting and
// Go-syntax formatting both suppress the contents. Do not log the revealed
// message or pass it to untrusted callers.
type Protected[T proto.Message] struct{ value T }

// Reveal returns the original response, including sensitive fields.
func (p Protected[T]) Reveal() T { return p.value }

// String suppresses private fields during ordinary formatting.
func (Protected[T]) String() string { return "lobby.Protected{redacted}" }

// GoString also suppresses the fields during Go-syntax formatting.
func (p Protected[T]) GoString() string { return p.String() }

func invokeProtected[T proto.Message](ctx context.Context, call Invoker, name string, req proto.Message, out T) (*Protected[T], error) {
	reply, err := invoke(ctx, call, name, req, out)
	if err != nil {
		return nil, err
	}
	return &Protected[T]{value: reply}, nil
}
