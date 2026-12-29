package majsoul

import (
	"context"
	"encoding/binary"
	"fmt"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
	"google.golang.org/protobuf/proto"
)

const (
	frameNotification = 1
	frameRequest      = 2
	frameReply        = 3
	maxFrame          = 4 << 20
	callTimeout       = 15 * time.Second
	copperID          = 100002
)

type response interface {
	proto.Message
	GetError() *wire.Error
}

type pendingCall struct {
	id        uint16
	name      string
	result    chan []byte
	copperSeq uint64 // captured in wire order before handing off the reply
	expected  *Wallet
}

// A single reader owns all incoming frames. The gate allows one outstanding
// request. The mutex guards the active request, wallet and terminal error,
// never I/O.
type session struct {
	gateway  Gateway
	source   connector
	ws       *websocket.Conn
	gate     chan struct{}
	done     chan struct{}
	balance  chan struct{}
	nextID   uint16
	mu       sync.Mutex
	active   *pendingCall
	terminal error
	wallet   Wallet
}

func start(ws *websocket.Conn) *session {
	ws.SetReadLimit(maxFrame)
	s := &session{ws: ws, gate: make(chan struct{}, 1), done: make(chan struct{}), balance: make(chan struct{}, 1)}
	s.wallet.origin = &walletOrigin{}
	go s.read()
	return s
}

func (s *session) stop(cause error) {
	s.mu.Lock()
	if s.terminal != nil {
		s.mu.Unlock()
		return
	}
	s.terminal = cause
	if s.active != nil {
		// Resolve a pending call exactly once. If deliver already accepted a
		// response, a later disconnect must not race that queued response.
		close(s.active.result)
		s.active = nil
	}
	close(s.done)
	s.mu.Unlock()
	_ = s.ws.Close()
}

func (s *session) err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.terminal
}

func (s *session) notify(msg *wire.Wrapper) error {
	switch msg.Name {
	case ".lq.NotifyAccountLogout", ".lq.NotifyAnotherLogin":
		return ErrSignedOut
	case ".lq.NotifyConnectionShutdown":
		return ErrDisconnected
	case ".lq.NotifyAccountUpdate":
		var event wire.NotifyAccountUpdate
		if err := decode(msg.Data, &event); err != nil {
			return err
		}
		var final *wire.AccountUpdate_NumericalUpdate
		for _, change := range event.GetUpdate().GetNumerical() {
			if change.GetId() == copperID {
				final = change
			}
		}
		if final != nil {
			s.mu.Lock()
			s.wallet.Copper, s.wallet.Known = final.GetFinal(), true
			s.wallet.Revision++
			s.mu.Unlock()
			select {
			case s.balance <- struct{}{}:
			default:
			}
		}
	}
	return nil
}

func (s *session) deliver(id uint16, msg *wire.Wrapper) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	call := s.active
	// Replies normally omit the name. A supplied name must match exactly.
	if call == nil || id != call.id || (msg.Name != "" && msg.Name != call.name) {
		return ErrProtocol
	}
	s.active = nil
	call.copperSeq = s.wallet.Revision
	call.result <- msg.Data
	return nil
}

// The reader can process a newer notification while the caller decodes a
// reply. Only apply an explicit balance if no later push superseded it.
// Login and profile RPCs run under the same request gate.
func (s *session) accountCopper(seq uint64, gold *uint32) *uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gold != nil && seq == s.wallet.Revision && (!s.wallet.Known || s.wallet.Copper != *gold) {
		s.wallet.Copper, s.wallet.Known = *gold, true
		s.wallet.Revision++
	}
	if !s.wallet.Known {
		return nil
	}
	return proto.Uint32(s.wallet.Copper)
}

// A rejected low-balance claim contradicts the cached value. Never erase a
// newer notification that arrived while decoding the rejection.
func (s *session) invalidateCopper(seq uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq == s.wallet.Revision {
		s.wallet.Known, s.wallet.Copper = false, 0
		s.wallet.Revision++
	}
}

func (s *session) read() {
	defer close(s.balance)
	for {
		kind, b, err := s.ws.ReadMessage()
		if err != nil {
			s.stop(ErrDisconnected)
			return
		}
		if kind != websocket.BinaryMessage || len(b) == 0 {
			s.stop(ErrProtocol)
			return
		}
		var msg wire.Wrapper
		switch {
		case b[0] == frameNotification:
			err = decode(b[1:], &msg)
			if err == nil {
				err = s.notify(&msg)
			}
			clear(msg.Data)
		case b[0] == frameReply && len(b) >= 3:
			err = decode(b[3:], &msg)
			if err == nil {
				err = s.deliver(binary.LittleEndian.Uint16(b[1:3]), &msg)
			}
		default:
			err = ErrProtocol
		}
		clear(b)
		if err != nil {
			s.stop(err)
			return
		}
	}
}

// rpc is restricted to the hand-written queries. Connection management
// calls explicitly name AccessSession, just as actions name AccessWrite.
func (s *session) rpc(ctx context.Context, method string, req proto.Message, out response) error {
	return s.call(ctx, method, req, out, catalog.AccessRead)
}

// Only the registered request and response pair can reach the socket. An
// invocation cannot change its read/write classification through a name.
func (s *session) call(ctx context.Context, method string, req, out proto.Message, access catalog.Access) error {
	m, ok := catalog.Lookup(method)
	if !ok || !m.Implemented() || !m.HasSchema || m.Access != access ||
		m.Request != string(req.ProtoReflect().Descriptor().Name()) ||
		m.Response != string(out.ProtoReflect().Descriptor().Name()) {
		return fmt.Errorf("%s: %w", method, ErrProtocol)
	}
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return s.err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.err(); err != nil {
		return err
	}
	data, err := proto.Marshal(req)
	if err != nil {
		return ErrProtocol
	}
	defer clear(data)
	if len(data) > maxFrame {
		return ErrProtocol
	}
	call := &pendingCall{id: s.nextID + 1, name: ".lq." + method, result: make(chan []byte, 1)}
	if access == catalog.AccessWrite {
		if expected, ok := ctx.Value(expectedWalletKey{}).(Wallet); ok {
			call.expected = &expected
		}
	}
	header := binary.LittleEndian.AppendUint16([]byte{frameRequest}, call.id)
	frame, err := proto.MarshalOptions{}.MarshalAppend(header, &wire.Wrapper{Name: call.name, Data: data})
	if err != nil {
		return ErrProtocol
	}
	defer clear(frame)
	result, err := s.exchange(ctx, call, frame)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	defer clear(result)
	if err := decode(result, out); err != nil {
		s.stop(err)
		return fmt.Errorf("%s: %w", method, err)
	}
	// The tag for the optional error message varies between responses.
	msg := out.ProtoReflect()
	if field := msg.Descriptor().Fields().ByName("error"); field != nil && msg.Has(field) {
		detail := msg.Get(field).Message()
		code := detail.Get(detail.Descriptor().Fields().ByName("code")).Uint()
		if code != 0 {
			if method == catalog.GainReviveCoin && code == 2002 {
				s.invalidateCopper(call.copperSeq)
			}
			return &RPCError{Method: method, Code: uint32(code)}
		}
	}
	// Retire the session before releasing the gate. A rejected logout above
	// leaves the current connection available to its owner.
	if method == catalog.Logout {
		s.stop(ErrSignedOut)
		return nil
	}
	// Finish identity verification before releasing the request gate. No
	// waiting query can slip through on a mismatched account.
	if account, ok := req.(*wire.ReqAccountInfo); ok {
		reply, ok := out.(*wire.ResAccountInfo)
		if !ok || account.AccountId == 0 || reply.GetAccount().GetAccountId() != account.AccountId {
			s.stop(ErrAccount)
			return ErrAccount
		}
		reply.Account.Gold = s.accountCopper(call.copperSeq, reply.Account.Gold)
	}
	if login, ok := out.(*wire.ResLogin); ok && login.Account != nil {
		// Keep the original login snapshot immutable, even if a push has
		// already arrived. Only the session's live balance advances.
		s.accountCopper(call.copperSeq, login.Account.Gold)
	}
	return nil
}

func (s *session) exchange(parent context.Context, call *pendingCall, frame []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, callTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if err := s.terminal; err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if w := call.expected; w != nil && (!w.Known || w.origin == nil || *w != s.wallet) {
		s.mu.Unlock()
		return nil, ErrWalletChanged
	}
	// A locally refused request must not consume an on-wire request ID.
	s.nextID = call.id
	s.active = call
	s.mu.Unlock()

	// Interrupt a blocked write on cancellation. Once a frame might have
	// reached the server, cancellation must also retire its reply stream.
	interrupt := context.AfterFunc(ctx, func() { s.stop(ErrDisconnected) })
	deadline, _ := ctx.Deadline()
	err := s.ws.SetWriteDeadline(deadline)
	if err == nil {
		err = s.ws.WriteMessage(websocket.BinaryMessage, frame)
	}
	interrupt()
	if ctx.Err() != nil {
		s.stop(ErrDisconnected)
		return nil, ctx.Err()
	}
	if err != nil {
		s.stop(ErrDisconnected)
		return nil, s.err()
	}

	select {
	case b, ok := <-call.result:
		if !ok {
			return nil, s.err()
		}
		return b, nil
	case <-ctx.Done():
		s.stop(ErrDisconnected)
		return nil, ctx.Err()
	}
}
