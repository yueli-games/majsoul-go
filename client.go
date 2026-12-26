package majsoul

import (
	"context"
	"errors"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
)

// Client is one authenticated connection. Queries are read-only by default. Obtain it with [Login].
// It is safe to use concurrently. The client does not store login credentials.
type Client struct {
	s       *session
	initial Profile
	playing bool
	version Version
}

// Login performs a handshake and exactly one Lobby.login attempt on success.
// Signing in can disconnect other devices. The context applies to connection
// setup and authentication only. Call [Client.Close] to release the session.
func Login(ctx context.Context, credentials Credentials) (*Client, error) {
	return LoginWithOptions(ctx, credentials, LoginOptions{})
}

// LoginOptions controls setup for one login. Its zero value matches [Login].
type LoginOptions struct {
	// Gateway reuses public configuration from [DiscoverGateway]. A fresh
	// maintenance and route check is always required.
	Gateway *Gateway
	// BeforeLogin runs once after a successful handshake, immediately before
	// submitting credentials. An error cancels login and closes the socket.
	BeforeLogin func() error
}

// LoginWithOptions is [Login] with optional public gateway reuse and an
// application check before login. It does not retry failed exchanges.
func LoginWithOptions(ctx context.Context, credentials Credentials, opts LoginOptions) (*Client, error) {
	return official().login(ctx, credentials, opts)
}

func (d connector) login(ctx context.Context, credentials Credentials, opts LoginOptions) (*Client, error) {
	if credentials.email == "" || credentials.digest == "" {
		return nil, ErrCredentials
	}
	s, v, err := d.open(ctx, opts.Gateway)
	if err != nil {
		return nil, err
	}
	if opts.BeforeLogin != nil {
		if err := ctx.Err(); err != nil {
			s.stop(ErrClosed)
			return nil, err
		}
		if err := opts.BeforeLogin(); err != nil {
			s.stop(ErrClosed)
			return nil, err
		}
	}
	var reply wire.ResLogin
	req := credentials.request(v)
	defer req.Reset()
	if err := s.call(ctx, catalog.Login, req, &reply, catalog.AccessSession); err != nil {
		var rpc *RPCError
		if errors.As(err, &rpc) && rpc.Method == catalog.Login && rpc.Code == 151 {
			d.bundles.forget(s.gateway.BundleHash)
		}
		s.stop(ErrClosed)
		return nil, err
	}
	if reply.AccountId == 0 || reply.Account == nil || reply.Account.AccountId != 0 && reply.Account.AccountId != reply.AccountId {
		s.stop(ErrAccount)
		return nil, ErrAccount
	}
	return &Client{s: s, initial: profile(reply.AccountId, reply.Account), playing: reply.GameInfo != nil, version: v}, nil
}

// String hides account details when the client is logged.
func (Client) String() string { return "majsoul.Client{redacted}" }

// GoString also hides details in Go-syntax formatting.
func (c Client) GoString() string { return c.String() }

// Close closes the socket, interrupting pending calls. It is idempotent and
// does not send a logout request. Use [Client.Logout] to sign out remotely.
func (c *Client) Close() error {
	c.s.stop(ErrClosed)
	return nil
}

// Done is closed when the session ends. Use [Client.Err] for its reason.
func (c *Client) Done() <-chan struct{} { return c.s.done }

// Err returns the terminal session error, or nil while the client is open.
func (c *Client) Err() error { return c.s.err() }

// BalanceChanges signals that the server pushed a copper update. Signals are
// coalesced, but the most recent value is retained for [Client.Profile].
// The channel closes on shutdown.
func (c *Client) BalanceChanges() <-chan struct{} { return c.s.balance }

// Version returns the public version information checked before login.
func (c *Client) Version() Version { return c.version }

// Gateway returns the public configuration actually used, including any
// refresh made before login. It contains no credentials or private route.
func (c *Client) Gateway() Gateway { return c.s.gateway }

// InitialProfile returns a copy of the login snapshot without making a request.
func (c *Client) InitialProfile() Profile { return c.initial }

// PlayingAtLogin reports whether a game was associated with the login response.
func (c *Client) PlayingAtLogin() bool { return c.playing }

// Level is the game's rank identifier and accumulated rank score.
type Level struct {
	ID    uint32
	Score uint32
}

func level(v *wire.AccountLevel) Level { return Level{ID: v.GetId(), Score: v.GetScore()} }

// Profile is the signed-in player's account summary. Treat it as private.
type Profile struct {
	AccountID             uint32
	Nickname              string
	AvatarID              uint32
	AvatarFrame           uint32
	Copper                uint32
	Faith                 int32
	RankDisplayPreference uint32
	FourPlayer            Level
	ThreePlayer           Level
}

func profile(id uint32, a *wire.Account) Profile {
	return Profile{AccountID: id, Nickname: a.Nickname, AvatarID: a.AvatarId, AvatarFrame: a.AvatarFrame,
		Copper: a.GetGold(), Faith: a.Faith, RankDisplayPreference: a.RankDisplayPreference,
		FourPlayer: level(a.Level), ThreePlayer: level(a.Level3)}
}

// Profile fetches Lobby.fetchAccountInfo for the authenticated account.
// Copper is the latest balance reported on this connection, including login
// and account updates. A profile without gold does not reset the balance.
// An identity mismatch terminates the connection.
func (c *Client) Profile(ctx context.Context) (Profile, error) {
	id := c.initial.AccountID
	var out wire.ResAccountInfo
	if err := c.s.rpc(ctx, catalog.FetchAccountInfo, &wire.ReqAccountInfo{AccountId: id}, &out); err != nil {
		return Profile{}, err
	}
	return profile(id, out.Account), nil
}

func (c *Client) query(ctx context.Context, name string, out response) error {
	return c.s.rpc(ctx, name, &wire.ReqCommon{}, out)
}
