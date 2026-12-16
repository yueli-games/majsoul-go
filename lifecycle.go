package majsoul

import (
	"context"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
)

// HeartbeatStats carries the four protocol values for a single gateway
// heartbeat. The SDK does not measure or synthesize these values.
type HeartbeatStats struct {
	Delay              uint32
	NoOperationCounter uint32
	Platform           uint32
	NetworkQuality     uint32
}

// RouteHeartbeat sends one Route.heartbeat. It starts no background work.
func (c *Client) RouteHeartbeat(ctx context.Context, stats HeartbeatStats) error {
	req := &wire.ReqHeartbeat{
		Delay: stats.Delay, NoOperationCounter: stats.NoOperationCounter,
		Platform: stats.Platform, NetworkQuality: stats.NetworkQuality,
	}
	return c.s.call(ctx, catalog.RouteHeartbeat, req, &wire.ResHeartbeat{}, catalog.AccessSession)
}

// LobbyHeartbeat sends one Lobby.heatbeat using the caller's idle counter.
// The RPC name intentionally retains the spelling in the protocol.
func (c *Client) LobbyHeartbeat(ctx context.Context, noOperationCounter uint32) error {
	req := &wire.ReqHeatBeat{NoOperationCounter: noOperationCounter}
	return c.s.call(ctx, catalog.LobbyHeartbeat, req, &wire.ResCommon{}, catalog.AccessSession)
}

// LoginBeat sends one Lobby.loginBeat with the caller-supplied contract.
// It is separate from the gateway and lobby heartbeats.
func (c *Client) LoginBeat(ctx context.Context, contract string) error {
	return c.s.call(ctx, catalog.LoginBeat, &wire.ReqLoginBeat{Contract: contract}, &wire.ResCommon{}, catalog.AccessSession)
}

// ConfirmLogin sends the Lobby.loginSuccess acknowledgement explicitly.
// [Login] does not send this follow-up request.
func (c *Client) ConfirmLogin(ctx context.Context) error {
	return c.s.call(ctx, catalog.LoginSuccess, &wire.ReqCommon{}, &wire.ResCommon{}, catalog.AccessSession)
}

// Logout requests Lobby.logout. A successful reply closes the local session
// before another request can start. A server rejection is returned as an
// [RPCError]. [Client.Close] only closes the local connection.
func (c *Client) Logout(ctx context.Context) error {
	return c.s.call(ctx, catalog.Logout, &wire.ReqLogout{}, &wire.ResLogout{}, catalog.AccessSession)
}
