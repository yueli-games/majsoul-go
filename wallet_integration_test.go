package majsoul

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
	"github.com/yueli-games/majsoul-go/lq"
	"google.golang.org/protobuf/proto"
)

func TestWalletGuardRechecksAfterWaitingForAnotherRPC(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	waiting, release := make(chan struct{}), make(chan struct{})
	g := simulate(t, "", func(r *request) bool {
		switch r.method {
		case catalog.Login:
			r.reply(&wire.ResLogin{AccountId: 42, Account: &wire.Account{AccountId: 42, Gold: proto.Uint32(44000)}})
		case catalog.FetchServerTime:
			close(waiting)
			select {
			case <-release:
			case <-ctx.Done():
				return false
			}
			r.push("NotifyAccountUpdate", &wire.NotifyAccountUpdate{Update: &wire.AccountUpdate{
				Numerical: []*wire.AccountUpdate_NumericalUpdate{{Id: copperID, Final: 180000}},
			}})
			r.reply(&wire.ResServerTime{ServerTime: 162000})
		case catalog.BuyFromZHP:
			r.reply(&lq.ResCommon{})
		default:
			return false
		}
		return true
	})
	c := g.login(t)
	actions, err := c.Actions(catalog.BuyFromZHP)
	if err != nil {
		t.Fatal(err)
	}
	planned := WithExpectedWallet(ctx, c.Wallet())
	readDone := make(chan error, 1)
	go func() { _, err := c.ServerTime(ctx); readDone <- err }()
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-waiting:
	}
	writeDone := make(chan error, 1)
	go func() {
		_, err := actions.Inventory.BuyFromZHP(planned, &lq.ReqBuyFromZHP{GoodsId: 4, Count: 1})
		writeDone <- err
	}()
	close(release)
	if err := <-readDone; err != nil {
		t.Fatal(err)
	}
	if err := <-writeDone; !errors.Is(err, ErrWalletChanged) || c.Wallet().Copper != 180000 ||
		slices.Contains(g.calls(), catalog.BuyFromZHP) {
		t.Fatal("stale queued purchase", err)
	}
	// A subsequent write can use the new snapshot with the same grants.
	_, err = actions.Inventory.BuyFromZHP(WithExpectedWallet(ctx, c.Wallet()), &lq.ReqBuyFromZHP{GoodsId: 4, Count: 1})
	if err != nil || !slices.Equal(g.calls(), []string{catalog.RequestConnection, catalog.Login, catalog.FetchServerTime, catalog.BuyFromZHP}) {
		t.Fatal("correctly guarded write was lost or duplicated", err)
	}
}

func TestLateRejectionKeepsNewerNotification(t *testing.T) {
	s := &session{wallet: Wallet{Known: true, Copper: 180000, Revision: 3}}
	before := s.wallet
	s.invalidateCopper(2)
	if s.wallet != before {
		t.Fatal("earlier rejection erased newer copper")
	}
}

func TestConditionalWalletWrites(t *testing.T) {
	reads := 0
	g := simulate(t, "", func(r *request) bool {
		switch r.method {
		case catalog.Login:
			r.reply(&wire.ResLogin{AccountId: 42, Account: &wire.Account{AccountId: 42, Level: &wire.AccountLevel{}}})
		case catalog.FetchAccountInfo:
			reads++
			a := &wire.Account{AccountId: 42}
			switch reads {
			case 2, 5:
				a.Gold = proto.Uint32(0)
			case 3:
				for _, n := range []uint32{180000, 0} {
					r.push("NotifyAccountUpdate", &wire.NotifyAccountUpdate{Update: &wire.AccountUpdate{
						Numerical: []*wire.AccountUpdate_NumericalUpdate{{Id: copperID, Final: n}},
					}})
				}
			}
			r.reply(&wire.ResAccountInfo{Account: a})
		case catalog.GainReviveCoin:
			r.reply(&lq.ResCommon{Error: &lq.Error{Code: 2002}})
		case catalog.BuyFromZHP:
			r.reply(&lq.ResCommon{})
		default:
			return false
		}
		return true
	})
	c := g.login(t)
	if p := c.InitialProfile(); p.CopperKnown || !p.FourPlayerPresent || p.ThreePlayerPresent {
		t.Fatal("lost missing values or an explicitly empty level")
	}
	ctx := t.Context()
	act, err := c.Actions(catalog.GainReviveCoin, catalog.BuyFromZHP)
	if err != nil {
		t.Fatal(err)
	}
	profile := func(known bool) Wallet {
		t.Helper()
		p, err := c.Profile(ctx)
		w := c.Wallet()
		if err != nil || p.CopperKnown != known || w.Known != known || w.Copper != 0 || p.Copper != w.Copper {
			t.Fatalf("expected known=%v: %v", known, err)
		}
		return w
	}
	blocked := func(w Wallet) {
		t.Helper()
		before := g.calls()
		guard := WithExpectedWallet(ctx, w)
		_, claim := act.Rewards.GainReviveCoin(guard)
		_, order := act.Inventory.BuyFromZHP(guard, &lq.ReqBuyFromZHP{GoodsId: 4, Count: 1})
		if !errors.Is(claim, ErrWalletChanged) || !errors.Is(order, ErrWalletChanged) ||
			!slices.Equal(before, g.calls()) || c.Err() != nil {
			t.Fatal("stale condition reached transport or retired a usable session", claim, order)
		}
	}
	blocked(profile(false))
	zero := profile(true)
	next := profile(true)
	if next.Revision <= zero.Revision {
		t.Fatal("returning to the prior amount must invalidate the first plan")
	}
	blocked(zero)
	foreign := next
	foreign.origin = &walletOrigin{}
	blocked(foreign)
	_, err = act.Rewards.GainReviveCoin(WithExpectedWallet(ctx, next))
	var rpc *RPCError
	if !errors.As(err, &rpc) || rpc.Code != 2002 || c.Wallet().Known {
		t.Fatal("a rejection must revoke eligibility", err)
	}
	blocked(next)
	profile(false)
	profile(true)
	if c.InitialProfile().CopperKnown {
		t.Fatal("login snapshot mutated")
	}
}

func TestGameStateMatchesLogin(t *testing.T) {
	for _, tc := range []struct {
		name string
		info *lq.GameConnectInfo
		want GameState
	}{
		{"idle", nil, GameIdle},
		{"empty", &lq.GameConnectInfo{}, GameUncertain},
		{"location", &lq.GameConnectInfo{Location: "local"}, GameUncertain},
		{"playing", &lq.GameConnectInfo{GameUuid: "game"}, GamePlaying},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := simulate(t, "", func(r *request) bool {
				if r.method != catalog.Login {
					return false
				}
				var game *wire.GameConnectInfo
				if tc.info != nil {
					game = &wire.GameConnectInfo{GameUuid: tc.info.GameUuid}
				}
				r.reply(&wire.ResLogin{AccountId: 42, Account: &wire.Account{AccountId: 42}, GameInfo: game})
				return true
			})
			c := g.login(t)
			if c.GameAtLogin() != tc.want || GameStateOf(tc.info) != tc.want || c.PlayingAtLogin() != (tc.want != GameIdle) {
				t.Fatal("inconsistent login and query status")
			}
		})
	}
}
