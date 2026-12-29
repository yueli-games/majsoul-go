package majsoul

import "context"

// Wallet is a copy of the most recent copper balance on one connection.
// A known zero differs from a missing or invalidated balance. Revision also
// changes on a notification that returns the wallet to a previous amount.
// Wallets are comparable. Do not persist them or share them across sessions.
type Wallet struct {
	Copper   uint32
	Known    bool
	Revision uint64
	origin   *walletOrigin
}

// A comparable, non-zero-sized identity that cannot retain the connection.
type walletOrigin struct{ _ byte }

// Wallet returns the live balance without a network request. A closed
// connection cannot authorize a write, even with its last known balance.
func (c *Client) Wallet() Wallet {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.s.wallet
}

type expectedWalletKey struct{}

// WithExpectedWallet makes writes using the returned context conditional on
// an unchanged, known [Client.Wallet]. The check runs under the request gate
// immediately before dispatch. ErrWalletChanged guarantees no frame was sent.
// This local check cannot rule out changes on the server after dispatch.
// Read calls ignore the condition. Action permissions are still required.
func WithExpectedWallet(ctx context.Context, expected Wallet) context.Context {
	return context.WithValue(ctx, expectedWalletKey{}, expected)
}
