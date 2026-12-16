package majsoul

import (
	"context"
	"encoding/binary"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
	"github.com/yueli-games/majsoul-go/lq"
	"google.golang.org/protobuf/encoding/protowire"
)

func TestDiscoveryRejectsInvalidRoutesBeforeLogin(t *testing.T) {
	for scenario, want := range map[string]error{
		"version": ErrVersion, "redirect": ErrGateway, "untrusted": ErrGateway, "port": ErrGateway,
		"path": ErrGateway, "user": ErrGateway, "maintenance": ErrMaintenance,
	} {
		t.Run(scenario, func(t *testing.T) {
			g := simulate(t, scenario, nil)
			client, err := g.connector.login(t.Context(), fixtureCredentials(t), LoginOptions{})
			if client != nil {
				client.Close()
				t.Fatal("unexpected login")
			}
			if !errors.Is(err, want) || len(g.calls()) != 0 {
				t.Fatalf("got %v, calls %v", err, g.calls())
			}
		})
	}
}

func TestRejectedLoginStopsAfterOneAttempt(t *testing.T) {
	g := simulate(t, "", func(r *request) bool {
		if r.method != catalog.Login {
			return false
		}
		r.reply(&wire.ResLogin{Error: &wire.Error{Code: 151}})
		return true
	})
	client, err := g.connector.login(t.Context(), fixtureCredentials(t), LoginOptions{})
	var rpc *RPCError
	if client != nil || !errors.As(err, &rpc) || rpc.Code != 151 || rpc.Method != catalog.Login {
		t.Fatalf("unexpected login result %v", err)
	}
	if !slices.Equal(g.calls(), []string{catalog.RequestConnection, catalog.Login}) {
		t.Fatal(g.calls())
	}
}

func TestConcurrentReadsAndRejection(t *testing.T) {
	g := simulate(t, "", func(r *request) bool {
		switch r.method {
		case catalog.Logout:
			r.reply(&wire.ResLogout{Error: &wire.Error{Code: 71}})
		case catalog.FetchInfo:
			r.reply(&lq.ResFetchInfo{
				BagInfo:         &lq.ResBagInfo{},
				ClientValue:     &lq.ResClientValue{Error: &lq.Error{Code: 42}},
				MaintenanceInfo: &lq.ResFetchServerMaintenanceInfo{},
			})
		case catalog.FetchGamingInfo:
			game := &lq.GameConnectInfo{GameUuid: "synthetic-42", Location: "synthetic"}
			game.ProtoReflect().SetUnknown(protowire.AppendString(protowire.AppendTag(nil, 2, protowire.BytesType), "private-fixture-token"))
			r.reply(&lq.ResFetchGamingInfo{GameInfo: game})
		case catalog.FetchMonthTicketInfo:
			r.reply(&wire.ResMonthTicketInfo{Error: &wire.Error{Code: 45}})
		case catalog.FetchServerTime:
			r.reply(&wire.ResServerTime{ServerTime: 123})
		case catalog.FetchDailyTask:
			r.reply(&wire.ResDailyTask{MaxDailyTaskCount: 3})
		default:
			return false
		}
		return true
	})
	c := g.login(t)
	_, err := c.MonthTicket(t.Context())
	var rpc *RPCError
	if !errors.As(err, &rpc) || rpc.Code != 45 || rpc.Method != catalog.FetchMonthTicketInfo {
		t.Fatalf("month error %v", err)
	}
	if err = c.Logout(t.Context()); !errors.As(err, &rpc) || rpc.Code != 71 || rpc.Method != catalog.Logout || c.Err() != nil {
		t.Fatalf("rejected logout: %v", err)
	}
	q := c.Queries()
	info, err := q.Account.FetchInfo(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sections := map[string]lq.InfoSection{}
	for _, section := range info.Sections() {
		sections[section.Name] = section
	}
	if len(sections) != info.ProtoReflect().Descriptor().Fields().Len()-1 ||
		!sections["bag_info"].OK() || !sections["maintenance_info"].OK() ||
		sections["shop_info"].Name == "" || sections["shop_info"].Present || sections["shop_info"].OK() ||
		!sections["client_value"].Present || sections["client_value"].Code != 42 || sections["client_value"].OK() {
		t.Fatal("lost partial results, missing entries or section errors")
	}
	game, err := q.Server.FetchGamingInfo(t.Context())
	if err != nil || game.GetGameInfo().GetGameUuid() != "synthetic-42" || game.GetGameInfo().GetLocation() != "synthetic" ||
		len(game.GetGameInfo().ProtoReflect().GetUnknown()) != 0 || game.GetGameInfo().ProtoReflect().Descriptor().Fields().ByNumber(2) != nil {
		t.Fatal("unexpected game status projection")
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				v, err := c.DailyTasks(t.Context())
				if err != nil || v.Limit != 3 {
					t.Errorf("tasks %v", err)
				}
			} else {
				v, err := c.ServerTime(t.Context())
				if err != nil || v.Unix() != 123 {
					t.Errorf("clock %v", err)
				}
			}
		}()
	}
	wg.Wait()
	if len(g.calls()) != 26 || c.Err() != nil {
		t.Fatal("incorrect call count or terminal state")
	}
	c.Close()
	c.Close()
	if _, err := c.Bag(t.Context()); !errors.Is(err, ErrClosed) {
		t.Fatalf("read after close: %v", err)
	}
}

func TestCancellationDuringQueueAndExchange(t *testing.T) {
	started := make(chan struct{})
	g := simulate(t, "", func(r *request) bool {
		if r.method != catalog.FetchServerTime {
			return false
		}
		close(started)
		return true // deliberately hold the response
	})
	c := g.login(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := c.ServerTime(ctx); result <- err }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request not received")
	}
	queue, release := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer release()
	if _, err := c.Bag(queue); !errors.Is(err, context.DeadlineExceeded) || c.Err() != nil {
		t.Fatalf("queued call: %v, session: %v", err, c.Err())
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) || !errors.Is(c.Err(), ErrDisconnected) {
			t.Fatalf("canceled request: %v, session: %v", err, c.Err())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("did not unblock")
	}
	if _, err := c.Bag(t.Context()); !errors.Is(err, ErrDisconnected) || len(g.calls()) != 3 {
		t.Fatal("reused interrupted session")
	}
}

func TestReplyIntegrityAndSignOut(t *testing.T) {
	for scenario, want := range map[string]error{
		"id": ErrProtocol, "name": ErrProtocol, "wire": ErrProtocol, "truncated": ErrProtocol, "duplicate": ErrProtocol,
		"account": ErrAccount, "logout": ErrSignedOut, "disconnect": ErrDisconnected,
	} {
		t.Run(scenario, func(t *testing.T) {
			g := simulate(t, "", func(r *request) bool {
				if r.method != catalog.FetchAccountInfo {
					return false
				}
				header := binary.LittleEndian.AppendUint16([]byte{3}, r.id)
				switch scenario {
				case "id":
					header[1]++
					r.send(header, "", nil)
				case "name":
					r.send(header, ".lq.Lobby.fetchBagInfo", nil)
				case "wire":
					r.send(header, "", []byte{8, 1}) // error must be length-delimited
				case "truncated":
					r.send(header, "", []byte{0x0a, 0x80})
				case "duplicate":
					r.send(header, "", []byte{18, 2, 8, 42, 18, 2, 8, 42})
				case "account":
					r.reply(&wire.ResAccountInfo{Account: &wire.Account{AccountId: 91}})
				case "logout":
					r.push("NotifyAnotherLogin", nil)
				case "disconnect":
					r.ws.Close()
				}
				return true
			})
			c := g.login(t)
			if _, err := c.Profile(t.Context()); !errors.Is(err, want) {
				t.Fatalf("read: %v", err)
			}
			select {
			case <-c.Done():
			case <-time.After(time.Second):
				t.Fatal("connection still open")
			}
			if _, err := c.Friends(t.Context()); !errors.Is(err, want) || len(g.calls()) != 3 {
				t.Fatalf("terminal state: %v", err)
			}
		})
	}
}

// A response and an immediate close can arrive in one scheduling quantum.
func TestCompletedReplyAndQueuedReadOnTermination(t *testing.T) {
	for _, name := range []string{"reply-and-close", "identity-mismatch", "logout"} {
		t.Run(name, func(t *testing.T) {
			mismatch, logout := name == "identity-mismatch", name == "logout"
			started := make(chan struct{})
			release := make(chan struct{})
			g := simulate(t, "", func(r *request) bool {
				if logout && r.method != catalog.Logout || !logout && r.method != catalog.FetchAccountInfo {
					return false
				}
				close(started)
				select {
				case <-release:
				case <-time.After(3 * time.Second):
					return false
				}
				if logout {
					r.reply(&wire.ResLogout{})
					return true
				}
				id := uint32(42)
				if mismatch {
					id = 91
				}
				r.reply(&wire.ResAccountInfo{Account: &wire.Account{AccountId: id}})
				if !mismatch {
					r.ws.Close()
				}
				return true
			})
			c := g.login(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			first := make(chan error, 1)
			go func() {
				if logout {
					first <- c.Logout(ctx)
					return
				}
				_, err := c.Profile(ctx)
				first <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			queued := make(chan error, 1)
			if mismatch || logout {
				go func() { _, err := c.Bag(ctx); queued <- err }()
			}
			close(release)
			err := <-first
			if logout {
				if err != nil || !errors.Is(<-queued, ErrSignedOut) || !errors.Is(c.Err(), ErrSignedOut) {
					t.Fatal("queued query escaped logout")
				}
			} else if mismatch {
				if !errors.Is(err, ErrAccount) || !errors.Is(<-queued, ErrAccount) {
					t.Fatal("identity check lost priority")
				}
			} else {
				if err != nil {
					t.Fatalf("lost completed reply: %v", err)
				}
				select {
				case <-c.Done():
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if _, err = c.Bag(ctx); !errors.Is(err, ErrDisconnected) {
					t.Fatalf("unexpected error: %v", err)
				}
			}
			if len(g.calls()) != 3 {
				t.Fatal("request sent after termination")
			}
		})
	}
}

// A cache can avoid discovery. It cannot bypass the route or authorize login.
func TestPublicGatewayAndLoginBoundary(t *testing.T) {
	ctx := t.Context()
	g := simulate(t, "", nil)
	cfg, err := g.connector.discover(ctx)
	if err != nil || cfg.Validate() != nil || cfg.Web != "1.2.3.w" || cfg.Package != catalog.PackageVersion || len(g.calls()) != 0 {
		t.Fatal("invalid public configuration", err)
	}
	if h, err := g.connector.dxtBundleHash(ctx); err != nil || h != "abababababababababababababababababababab" {
		t.Fatal("bundle check", err)
	}
	bad := simulate(t, "bad-hash", nil)
	if _, err := bad.connector.dxtBundleHash(ctx); !errors.Is(err, ErrProtocol) {
		t.Fatal("invalid hash accepted")
	}
	// This fixture would reject a fresh package check. Using cfg must still
	// contact the route service and perform exactly one handshake per socket.
	cached := simulate(t, "version", nil)
	if v, err := cached.connector.probe(ctx, &cfg); err != nil || v.Web != cfg.Web || !slices.Equal(cached.calls(), []string{catalog.RequestConnection}) {
		t.Fatal("cached probe", err)
	}
	paused := errors.New("paused")
	count := 0
	hook := func() error {
		count++
		if !slices.Equal(g.calls(), []string{catalog.RequestConnection}) {
			t.Error("check must be between handshake and login")
		}
		return paused
	}
	cl, err := g.connector.login(ctx, fixtureCredentials(t), LoginOptions{Gateway: &cfg, BeforeLogin: hook})
	if cl != nil || !errors.Is(err, paused) || count != 1 || !slices.Equal(g.calls(), []string{catalog.RequestConnection}) {
		t.Fatal("paused login was submitted")
	}
	callCount := 0
	client, err := cached.connector.login(ctx, fixtureCredentials(t), LoginOptions{Gateway: &cfg, BeforeLogin: func() error { callCount++; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
	if callCount != 1 || !slices.Equal(cached.calls(), []string{catalog.RequestConnection, catalog.RequestConnection, catalog.Login}) {
		t.Fatal("unexpected cached session sequence")
	}
	for _, scenario := range []string{"missing", "gone", "limited", "maintenance", "user", "port", "path"} {
		t.Run(scenario, func(t *testing.T) {
			s := simulate(t, scenario, nil)
			_, err := s.connector.login(t.Context(), fixtureCredentials(t), LoginOptions{Gateway: &cfg, BeforeLogin: func() error { t.Error("reached login"); return paused }})
			if err == nil || len(s.calls()) != 0 || errors.Is(err, ErrRouteRetired) != (scenario == "missing" || scenario == "gone") || errors.Is(err, ErrMaintenance) != (scenario == "maintenance") {
				t.Fatalf("wrong preflight status: %v", err)
			}
		})
	}
	for _, mutate := range []func(*Gateway){
		func(v *Gateway) { v.Package = "0.0.1" },
		func(v *Gateway) { v.Web = "not-a-version" },
		func(v *Gateway) { v.URL = "https://maj-soul.com.example.test" },
		func(v *Gateway) { v.URL = "https://user@game.maj-soul.com" },
		func(v *Gateway) { v.URL = "http://game.maj-soul.com" },
		func(v *Gateway) { v.URL = "https://game.maj-soul.com:8080" },
	} {
		v := cfg
		mutate(&v)
		if v.Validate() == nil {
			t.Fatal("invalid gateway accepted")
		}
		if _, err := g.connector.probe(ctx, &v); err == nil {
			t.Fatal("probe trusted invalid gateway")
		}
	}
}

func TestInventoryAndTicketReplyValidation(t *testing.T) {
	g := simulate(t, "", func(r *request) bool {
		switch r.method {
		case catalog.FetchBagInfo:
			r.reply(&wire.ResBagInfo{})
		case catalog.FetchShopInfo:
			r.reply(&wire.ResShopInfo{ShopInfo: &wire.ShopInfo{Zhp: &wire.ZHPShop{Goods: []uint32{2, 2}}}})
		case catalog.FetchMonthTicketInfo:
			r.reply(&wire.ResMonthTicketInfo{MonthTicketInfo: &wire.MonthTicketInfo{Id: 2010}, Error: &wire.Error{Code: 42}})
		case catalog.FetchServerTime:
			r.reply(&wire.ResServerTime{ServerTime: 2010, Error: &wire.Error{Code: 42}})
		default:
			return false
		}
		return true
	})
	c := g.login(t)
	if _, err := c.Bag(t.Context()); !errors.Is(err, ErrProtocol) {
		t.Fatal("missing bag accepted")
	}
	if _, err := c.Shop(t.Context()); !errors.Is(err, ErrProtocol) {
		t.Fatal("duplicate shelf items accepted")
	}
	_, ticketErr := c.MonthTicket(t.Context())
	_, clockErr := c.ServerTime(t.Context())
	for m, err := range map[string]error{catalog.FetchMonthTicketInfo: ticketErr, catalog.FetchServerTime: clockErr} {
		var rpc *RPCError
		if !errors.As(err, &rpc) || rpc.Method != m || rpc.Code != 42 {
			t.Fatalf("incorrect field for %s: %v", m, err)
		}
	}
}
