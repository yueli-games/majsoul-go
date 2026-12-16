package majsoul

import (
	"context"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/lobby"
	"google.golang.org/protobuf/proto"
)

// Queries returns the typed, read-only Lobby services for this session.
// For example, c.Queries().Activity.FetchActivityList(ctx) reads active events.
func (c *Client) Queries() lobby.Queries {
	return lobby.BindQueries(func(ctx context.Context, name string, req, res proto.Message) error {
		return c.s.call(ctx, name, req, res, catalog.AccessRead)
	})
}

// Actions creates a separate handle limited to the exact supplied write RPCs.
// Creating the handle is local. For example, c.Actions(catalog.DoDailySignIn)
// permits only actions.Rewards.DoDailySignIn. Empty, unknown, read-only or
// duplicate grants are rejected. Other handles and the client are unchanged.
//
// Calling an action may irreversibly change server state or spend game items.
// A transport error does not prove that a write failed. Never retry blindly.
func (c *Client) Actions(names ...string) (lobby.Actions, error) {
	if len(names) == 0 {
		return lobby.Actions{}, ErrActionDenied
	}
	allowed := make(map[string]bool, len(names))
	for _, name := range names {
		m, ok := catalog.Lookup(name)
		if !ok || m.Access != catalog.AccessWrite || !m.Implemented() || allowed[name] {
			return lobby.Actions{}, ErrActionDenied
		}
		allowed[name] = true
	}
	return lobby.BindActions(func(ctx context.Context, name string, req, res proto.Message) error {
		if !allowed[name] {
			return ErrActionDenied
		}
		return c.s.call(ctx, name, req, res, catalog.AccessWrite)
	}), nil
}
