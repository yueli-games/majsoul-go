package majsoul

import (
	"context"
	"errors"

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
		if err := c.checkProtocol(ctx); err != nil {
			return err
		}
		return c.s.call(ctx, name, req, res, catalog.AccessWrite)
	}), nil
}

// CheckWriteVersion checks a parked connection against the live fingerprint
// and verifies its protocol before the caller reserves any local budget.
func (c *Client) CheckWriteVersion(ctx context.Context) error {
	if err := c.s.source.sameRelease(ctx, c.s.gateway.BundleHash); err != nil {
		if errors.Is(err, ErrVersion) {
			c.s.stop(ErrVersion)
		}
		return err
	}
	return c.checkProtocol(ctx)
}

// A cache file can save a version lookup. It cannot grant write permission.
func (c *Client) checkProtocol(ctx context.Context) error {
	g := c.s.gateway
	if g.BundleHash == reviewedDXT && g.Resource == catalog.ResourceVersion {
		return nil
	}
	r, err := c.s.source.release(ctx, g.BundleHash)
	if err != nil {
		return err
	}
	ok, err := c.s.source.writesAllowed(ctx, r)
	if err != nil {
		return err
	}
	if !ok || r.version != g.Resource {
		return ErrWriteVersion
	}
	return nil
}
