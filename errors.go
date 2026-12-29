package majsoul

import (
	"errors"
	"fmt"
)

// Sentinel errors are suitable for errors.Is. Operations may wrap them.
var (
	ErrCredentials  = errors.New("majsoul: invalid credentials format")
	ErrVersion      = errors.New("majsoul: unsupported client version")
	ErrWriteVersion = errors.New("majsoul: unreviewed write protocol")
	ErrShop         = errors.New("majsoul: unverified shop table")
	ErrGateway      = errors.New("majsoul: invalid or unavailable gateway")
	// ErrRouteRetired means the route lookup returned HTTP 404 or 410
	// before any handshake or login. It also matches ErrGateway.
	ErrRouteRetired = fmt.Errorf("%w: route endpoint retired", ErrGateway)
	ErrMaintenance  = errors.New("majsoul: service under maintenance")
	ErrClosed       = errors.New("majsoul: session closed")
	ErrDisconnected = errors.New("majsoul: connection lost")
	ErrSignedOut    = errors.New("majsoul: session signed out or replaced")
	ErrProtocol     = errors.New("majsoul: invalid protocol message")
	ErrAccount      = errors.New("majsoul: unable to verify account identity")
	// ErrWalletChanged means a conditional action was rejected locally before sending.
	ErrWalletChanged = errors.New("majsoul: expected wallet unavailable or changed")
	ErrActionDenied  = errors.New("majsoul: action not allowed for this handle")
	ErrPage          = errors.New("majsoul: invalid record page")
)

// RPCError is a server rejection. The response body and error parameters are
// deliberately omitted because they can contain private data.
type RPCError struct {
	Method string
	Code   uint32
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("majsoul: %s rejected (code %d)", e.Method, e.Code)
}
