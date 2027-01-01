package majsoul

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
	"github.com/yueli-games/majsoul-go/lq"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func syntheticQueries(r *request) bool {
	if r.method == catalog.RequestConnection || r.method == catalog.Login {
		return false
	}
	switch r.method {
	case catalog.RouteHeartbeat:
		if !slices.Equal(r.body, []byte{8, 23, 16, 6, 24, 1, 32, 2}) {
			r.t.Error("wrong gateway heartbeat fields")
		}
		r.reply(&wire.ResHeartbeat{})
		return true
	case catalog.LobbyHeartbeat:
		if !slices.Equal(r.body, []byte{8, 7}) {
			r.t.Error("wrong lobby heartbeat")
		}
		r.reply(&wire.ResCommon{})
		return true
	case catalog.LoginBeat:
		var req wire.ReqLoginBeat
		if proto.Unmarshal(r.body, &req) != nil || req.Contract != "synthetic" {
			r.t.Error("wrong login heartbeat")
		}
		r.reply(&wire.ResCommon{})
		return true
	case catalog.FetchAccountInfo, catalog.FetchAccountStatisticInfo:
		if !slices.Equal(r.body, []byte{8, 42}) {
			r.t.Error("query is not scoped to the authenticated account")
		}
	case catalog.FetchGameRecordList:
		var req wire.ReqGameRecordList
		if proto.Unmarshal(r.body, &req) != nil || req.Start != 8 || req.Count != 2 {
			r.t.Error("incorrect pagination")
		}
	default:
		if len(r.body) != 0 {
			r.t.Error("expected ReqCommon")
		}
	}
	switch r.method {
	case catalog.LoginSuccess:
		r.reply(&wire.ResCommon{})
	case catalog.Logout:
		r.reply(&wire.ResLogout{})
	case catalog.FetchAccountInfo:
		event := &wire.NotifyAccountUpdate{Update: &wire.AccountUpdate{Numerical: []*wire.AccountUpdate_NumericalUpdate{{Id: 100002, Final: 1234}}}}
		r.push("NotifyAccountUpdate", event)
		r.push("NotifyAccountUpdate", event)
		r.reply(&wire.ResAccountInfo{Account: &wire.Account{AccountId: 42, Gold: proto.Uint32(121), AvatarId: 5, Level: &wire.AccountLevel{Id: 10301, Score: 22}, Faith: 15, RankDisplayPreference: 2}})
	case catalog.FetchAccountStatisticInfo:
		data := &wire.AccountDetailStatisticV2_RankStatistic_RankData{
			AllLevelStatistic: &wire.AccountDetailStatistic{GameMode: []*wire.AccountStatisticByGameMode{{
				Mode: 2, GameCountSum: 4, GameFinalPosition: []uint32{1, 2, 0, 1}, RoundCountSum: 23, LiqiCountSum: 9,
			}}},
		}
		r.reply(&wire.ResAccountStatisticInfo{DetailData: &wire.AccountDetailStatisticV2{RankStatistic: &wire.AccountDetailStatisticV2_RankStatistic{
			TotalStatistic: data, MonthStatistic: data, MonthRefreshTime: 99,
		}}})
	case catalog.FetchGameRecordList:
		r.reply(&wire.ResGameRecordList{TotalCount: 11, RecordList: []*wire.RecordGame{
			{Uuid: "synthetic-1", StartTime: 10, EndTime: 60, Config: &wire.GameConfig{Meta: &wire.GameMetaData{ModeId: 9, PeakSeasonId: 81, PeakCategory: 3}},
				Accounts: []*wire.RecordGame_AccountInfo{{AccountId: 5, Seat: 1}, {AccountId: 42, Seat: 0, Level3: &wire.AccountLevel{Id: 20201}}},
				Result:   &wire.GameEndResult{Players: []*wire.GameEndResult_PlayerItem{{Seat: 1, OriginMr: 44}, {Seat: 2}, {Seat: 0, PartPoint_1: -500, GradingScore: -33, OriginMr: 1251, FinalMr: 1232}}}},
			{Uuid: "unfinished"},
		}})
	case catalog.FetchCollectedGameRecordList:
		game := &wire.RecordCollectedData{Uuid: "synthetic-2", StartTime: 1, EndTime: 3}
		game.ProtoReflect().SetUnknown(protowire.AppendString(protowire.AppendTag(nil, 2, protowire.BytesType), "private-fixture-note"))
		r.reply(&wire.ResCollectedGameRecordList{RecordCollectLimit: 10, RecordList: []*wire.RecordCollectedData{game}})
	case catalog.FetchDailyTask:
		r.reply(&wire.ResDailyTask{RefreshCount: 2, MaxDailyTaskCount: 3, Progresses: []*wire.TaskProgress{{Id: 10, Counter: 4, Achieved: true}, {Id: 11, Failed: true}}})
	case catalog.FetchAchievement:
		r.reply(&wire.ResAchievement{Progresses: []*wire.AchievementProgress{{Id: 30, Achieved: true, AchievedTime: 77}}, RewardedGroup: []uint32{3, 4}})
	case catalog.FetchCharacterInfo:
		r.reply(&wire.ResCharacterInfo{Characters: []*wire.Character{{Charid: 7, Skin: 11, IsUpgraded: true}}, Skins: []uint32{11, 12}, MainCharacterId: 7, SendGiftCount: 2, SendGiftLimit: 4})
	case catalog.FetchBagInfo:
		r.reply(&wire.ResBagInfo{Bag: &wire.Bag{Items: []*wire.Item{{ItemId: 21, Stack: 3}, {ItemId: 22}}}})
	case catalog.FetchShopInfo:
		r.reply(&wire.ResShopInfo{ShopInfo: &wire.ShopInfo{Zhp: &wire.ZHPShop{
			Goods: []uint32{44, 45}, BuyRecords: []*wire.BuyRecord{{Id: 45, Count: 2}}, FreeRefresh: &wire.ZHPShop_RefreshCount{Limit: 4},
		}}})
	case catalog.FetchFriendList:
		r.reply(&wire.ResFriendList{FriendMaxCount: 20, FriendCount: 2, Friends: []*wire.Friend{
			{State: &wire.AccountActiveState{IsOnline: true, Playing: &wire.AccountPlayingGame{}}}, {},
		}})
	case catalog.FetchMailInfo:
		m := &wire.Mail{MailId: 1, Attachments: []*wire.RewardSlot{{}}, CreateTime: 12, ExpireTime: 24}
		m.ProtoReflect().SetUnknown(protowire.AppendString(protowire.AppendTag(nil, 5, protowire.BytesType), "private-fixture-content"))
		r.reply(&wire.ResMailInfo{Mails: []*wire.Mail{m, {MailId: 2, TakeAttachment: true, Attachments: []*wire.RewardSlot{{}}}}})
	case catalog.FetchReviveCoinInfo:
		r.reply(&wire.ResReviveCoinInfo{HasGained: true})
	case catalog.FetchMonthTicketInfo:
		r.reply(&wire.ResMonthTicketInfo{MonthTicketInfo: &wire.MonthTicketInfo{Id: 31, EndTime: 250000, LastPayTime: 162000 - 1}})
	case catalog.FetchServerTime:
		r.reply(&wire.ResServerTime{ServerTime: 162000})
	case catalog.FetchDailySignInInfo:
		r.reply(&wire.ResDailySignInInfo{SignInDays: 4})
	case catalog.FetchTitleList:
		r.reply(&wire.ResTitleList{TitleList: []uint32{33, 34}})
	case catalog.FetchRandomCharacter:
		r.reply(&wire.ResRandomCharacter{Enabled: true, Pool: []*wire.RandomCharacter{{CharacterId: 7, SkinId: 11}}})
	case catalog.FetchVIPReward:
		r.reply(&wire.ResVipReward{GainedVipLevels: []uint32{1, 2}})
	default:
		return false
	}
	return true
}

func TestProfileKeepsSessionCopper(t *testing.T) {
	type change = wire.AccountUpdate_NumericalUpdate
	steps := []struct {
		changes []*change
		gold    *uint32
		want    uint32
	}{
		{want: 44000}, // fetchAccountInfo omitted gold
		{changes: []*change{{Id: copperID, Final: 29000}}, want: 29000},
		{changes: []*change{{Id: copperID, Final: 14000}, {Id: 100001, Final: 9}}, want: 14000},
		{changes: []*change{{Id: 100001, Final: 10}}, want: 14000},
		{changes: []*change{{Id: copperID, Final: 32000}}, want: 32000},
		{gold: proto.Uint32(0), want: 0}, // explicit zero is authoritative
		{gold: proto.Uint32(30000), want: 30000},
		{want: 30000},
		{changes: []*change{{Id: copperID, Final: 15000}, {Id: copperID, Final: 0}}, want: 0},
	}
	n := 0
	g := simulate(t, "", func(r *request) bool {
		switch r.method {
		case catalog.Login:
			r.reply(&wire.ResLogin{AccountId: 42, Account: &wire.Account{AccountId: 42, Gold: proto.Uint32(44000)}})
		case catalog.FetchAccountInfo:
			if n >= len(steps) {
				return false
			}
			step := steps[n]
			n++
			if len(step.changes) != 0 {
				r.push("NotifyAccountUpdate", &wire.NotifyAccountUpdate{Update: &wire.AccountUpdate{Numerical: step.changes}})
			}
			r.reply(&wire.ResAccountInfo{Account: &wire.Account{AccountId: 42, Gold: step.gold, Faith: int32(n)}})
		default:
			return false
		}
		return true
	})
	c := g.login(t)
	// Leave the change signal unread throughout. Coalescing it must not drop values.
	for i, step := range steps {
		p, err := c.Profile(t.Context())
		if err != nil || p.Copper != step.want || p.Faith != int32(i+1) {
			t.Fatalf("profile %d: copper %d, want %d, faith %d, err %v", i, p.Copper, step.want, p.Faith, err)
		}
	}
	if c.InitialProfile().Copper != 44000 || len(g.calls()) != len(steps)+2 {
		t.Fatal("login snapshot changed or extra RPC sent")
	}
}

func TestLaterCopperPushSupersedesPendingReply(t *testing.T) {
	call := &pendingCall{id: 1, result: make(chan []byte, 1)}
	s := &session{balance: make(chan struct{}, 1), active: call}
	if err := s.deliver(1, &wire.Wrapper{}); err != nil {
		t.Fatal(err)
	}
	// The reader sees a newer balance before the caller has decoded its reply.
	data, err := proto.Marshal(&wire.NotifyAccountUpdate{Update: &wire.AccountUpdate{
		Numerical: []*wire.AccountUpdate_NumericalUpdate{{Id: copperID, Final: 14000}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.notify(&wire.Wrapper{Name: ".lq.NotifyAccountUpdate", Data: data}); err != nil {
		t.Fatal(err)
	}
	if got := s.accountCopper(call.copperSeq, proto.Uint32(29000)); got == nil || *got != 14000 {
		t.Fatal("stale reply overwrote push or discarded its known balance")
	}
}

func TestAllBindingsAndPublicCatalog(t *testing.T) {
	cases := serviceFixtures(t)
	g := simulate(t, "", func(r *request) bool {
		if f, ok := cases[r.method]; ok {
			return f.serve(r, false)
		}
		return syntheticQueries(r)
	})
	ctx := t.Context()
	cred := fixtureCredentials(t)
	saved, err := NewCredentialsFromDigest("user@example.test", []byte(cred.digest))
	if err != nil {
		t.Fatal(err)
	}
	record := cred.ExportLoginRecord()
	restored, err := ParseLoginRecord(record)
	clear(record)
	if err != nil || saved != restored {
		t.Fatal("saved credential did not round trip")
	}
	raw, _ := json.Marshal(saved)
	if string(raw) != "{}" || strings.Contains(fmt.Sprintf("%v %#v", &saved, saved), cred.digest) ||
		strings.Contains(fmt.Sprintf("%+v", saved), cred.email) {
		t.Fatal("credentials exposed in diagnostics")
	}
	c, err := g.connector.login(ctx, restored, LoginOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.InitialProfile().Copper != 120 || c.PlayingAtLogin() || c.Version().Web != "1.2.3.w" {
		t.Fatal("invalid login snapshot")
	}
	if len(g.calls()) != 2 {
		t.Fatal("session sent unrequested follow-up calls")
	}
	if err := c.ConfirmLogin(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.RouteHeartbeat(ctx, HeartbeatStats{Delay: 23, NoOperationCounter: 6, Platform: 1, NetworkQuality: 2}); err != nil {
		t.Fatal(err)
	}
	if err := c.LobbyHeartbeat(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if err := c.LoginBeat(ctx, "synthetic"); err != nil {
		t.Fatal(err)
	}
	p, err := c.Profile(ctx)
	if err != nil || p.Copper != 121 || p.FourPlayer.Score != 22 || p.Faith != 15 || p.RankDisplayPreference != 2 || c.InitialProfile().Copper != 120 {
		t.Fatalf("profile: %v", err)
	}
	select {
	case <-c.BalanceChanges():
	default:
		t.Fatal("no balance signal")
	}
	select {
	case <-c.BalanceChanges():
		t.Fatal("signals not coalesced")
	default:
	}

	if _, err := c.Records(ctx, 0, MaxRecordCount+1); !errors.Is(err, ErrPage) {
		t.Fatal("accepted invalid page")
	}
	page, err := c.Records(ctx, 8, 2)
	if err != nil || page.Total != 11 || page.Excluded != 1 || len(page.Results) != 1 {
		t.Fatalf("records: %v", err)
	}
	row := page.Results[0]
	if row.Place != 3 || row.Points != -500 || row.GradingScore != -33 || row.Level.ID != 20201 || row.ModeID != 9 {
		t.Fatal("incorrect personal result")
	}
	if row.PeakSeasonID != 81 || row.PeakCategory != 3 || row.OriginMR != 1251 || row.FinalMR != 1232 {
		t.Fatal("incorrect personal peak season result")
	}
	stats, err := c.RankStats(ctx)
	if err != nil || len(stats.Total) != 1 || len(stats.Month) != 1 || stats.Total[0].Games != 4 || stats.Month[0].Riichi != 9 ||
		!slices.Equal(stats.Total[0].Places, []uint32{1, 2, 0, 1}) {
		t.Fatalf("rank stats: %v", err)
	}
	fav, err := c.Favorites(ctx)
	if err != nil || fav.Limit != 10 || len(fav.Records) != 1 || fav.Records[0].UUID != "synthetic-2" {
		t.Fatalf("favorites: %v", err)
	}
	tasks, err := c.DailyTasks(ctx)
	if err != nil || len(tasks.Tasks) != 2 || !tasks.Tasks[0].Achieved || tasks.Tasks[0].Rewarded || !tasks.Tasks[1].Failed {
		t.Fatalf("tasks: %v", err)
	}
	ach, err := c.Achievements(ctx)
	if err != nil || len(ach.Progress) != 1 || ach.Progress[0].AchievedAt.Unix() != 77 || len(ach.RewardedGroups) != 2 {
		t.Fatalf("achievements: %v", err)
	}
	roster, err := c.Characters(ctx)
	if err != nil || roster.MainID != 7 || len(roster.Roster) != 1 || !roster.Roster[0].Contract || len(roster.Skins) != 2 || roster.GiftLimit != 4 {
		t.Fatalf("characters: %v", err)
	}
	bag, err := c.Bag(ctx)
	if err != nil || len(bag) != 1 || bag[0].Count != 3 {
		t.Fatalf("bag: %v", err)
	}
	shop, err := c.Shop(ctx)
	if err != nil || len(shop.Goods) != 2 || shop.Goods[1].Bought != 2 || shop.FreeRefresh.Limit != 4 {
		t.Fatalf("shop: %v", err)
	}
	friends, err := c.Friends(ctx)
	if err != nil || friends.Total != 2 || friends.Known != 1 || friends.Playing != 1 || friends.Online != 1 {
		t.Fatalf("friends: %v", err)
	}
	box, err := c.Mailbox(ctx)
	if err != nil || box.Total != 2 || len(box.Pending) != 1 || !box.AttachmentTaken(2) || box.AttachmentTaken(1) || box.Pending[0].ID != 1 || box.Pending[0].Slots != 1 || box.Pending[0].ExpiresAt.Unix() != 24 {
		t.Fatalf("mail: %v", err)
	}
	data, err := json.Marshal([]any{box, friends, fav})
	if err != nil || strings.Contains(string(data), "private-fixture") {
		t.Fatal("unexpected private fields")
	}

	revive, err := c.ReviveCoin(ctx)
	if err != nil || !revive.Claimed {
		t.Fatalf("revive: %v", err)
	}
	pass, err := c.MonthTicket(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now, err := c.ServerTime(ctx)
	if err != nil || !pass.ActiveAt(now) || pass.ClaimedOn(now) || !pass.ClaimedOn(now.Add(-time.Second)) || pass.ActiveAt(pass.ExpiresAt) {
		t.Fatalf("game day: %v", err)
	}
	days, err := c.SignInDays(ctx)
	if err != nil || days != 4 {
		t.Fatalf("sign in: %v", err)
	}
	titles, err := c.Titles(ctx)
	if err != nil || !slices.Equal(titles, []uint32{33, 34}) {
		t.Fatalf("titles: %v", err)
	}
	pool, err := c.RandomCharacters(ctx)
	if err != nil || !pool.Enabled || len(pool.Pool) != 1 || pool.Pool[0].SkinID != 11 {
		t.Fatalf("pool: %v", err)
	}
	vip, err := c.VIPRewards(ctx)
	if err != nil || !slices.Equal(vip, []uint32{1, 2}) {
		t.Fatalf("VIP: %v", err)
	}

	reads, writes := c.Queries(), fixtureActions(t, c)
	var checked int
	var want []string
	all := catalog.List()
	for i, m := range all {
		found, ok := catalog.Lookup(m.Name)
		if !ok || found != m || i > 0 && all[i-1].Name >= m.Name || m.Request == "" || m.Response == "" {
			t.Fatalf("inconsistent catalog entry %q", m.Name)
		}
		if (m.Status == catalog.StatusVerified) != (m.VerifiedOn != "") {
			t.Fatalf("inconsistent evidence for %s", m.Name)
		}
		current := false
		for _, obs := range m.History() {
			if _, err := time.Parse(time.DateOnly, obs.Date); err != nil || obs.Name != m.Name || obs.Package == "" || obs.Resource == "" ||
				(obs.Status == catalog.StatusRejected) != (obs.Code > 0) {
				t.Fatalf("invalid live observation for %s", m.Name)
			}
			if obs.Current() {
				date := m.VerifiedOn
				if m.Status == catalog.StatusRejected {
					date = m.RejectedOn
				}
				if current || m.Status != obs.Status || obs.Date != date || m.RejectionCode != obs.Code {
					t.Fatalf("incorrect version-specific evidence for %s", m.Name)
				}
				current = true
			}
		}
		if current != (m.Status == catalog.StatusRejected || m.Status == catalog.StatusVerified) {
			t.Fatalf("observation leaked across builds for %s", m.Name)
		}
		if m.VerifiedOn != "" {
			if _, err := time.Parse(time.DateOnly, m.VerifiedOn); err != nil {
				t.Fatal(err)
			}
		}
		if (m.Status == catalog.StatusRejected) != (m.RejectedOn != "" && m.RejectionCode != 0) {
			t.Fatalf("inconsistent rejection for %s", m.Name)
		}
		if m.RejectedOn != "" {
			if _, err := time.Parse(time.DateOnly, m.RejectedOn); err != nil {
				t.Fatal(err)
			}
		}
		if (m.Status == catalog.StatusListed) != (m.Reason != "") ||
			(m.Status == catalog.StatusListed && (m.Reason.Description() == "" || m.Summary == "" || (m.Reason == catalog.ReasonSchema) != !m.HasSchema)) {
			t.Fatalf("missing or inconsistent reason for %s", m.Name)
		}
		if !m.Implemented() {
			if m.ProtectedResponse || m.Access != "" || m.Module != "" {
				t.Fatalf("unexpected access for %s", m.Name)
			}
			if _, err := c.Actions(m.Name); !errors.Is(err, ErrActionDenied) {
				t.Fatalf("unbound method granted: %s", m.Name)
			}
			if m.Status != catalog.StatusArchived && m.Status != catalog.StatusListed {
				t.Fatal(m)
			}
			continue
		}
		if !m.HasSchema || m.Status != catalog.StatusVerified && m.Status != catalog.StatusPending && m.Status != catalog.StatusRejected {
			t.Fatal(m)
		}
		if m.Access != catalog.AccessWrite {
			if _, err := c.Actions(m.Name); !errors.Is(err, ErrActionDenied) {
				t.Fatalf("non-action granted: %s", m.Name)
			}
		}
		if f, ok := cases[m.Name]; ok {
			got, err := f.invoke(t, ctx, reads, writes)
			if err != nil || !proto.Equal(got, f.out) {
				t.Fatalf("round trip %s: %v", m.Name, err)
			}
			checked++
		} else if m.GoName != "Login" && m.GoName != "Probe" {
			if _, ok := reflect.TypeOf(c).MethodByName(strings.TrimPrefix(m.GoName, "Client.")); !ok {
				t.Fatal(m.GoName)
			}
		}
		want = append(want, m.Name)
	}
	if err := c.Logout(ctx); err != nil || !errors.Is(c.Err(), ErrSignedOut) {
		t.Fatalf("logout: %v, state: %v", err, c.Err())
	}
	if err := c.Logout(ctx); !errors.Is(err, ErrSignedOut) {
		t.Fatal("reused signed-out session")
	}
	observed := g.calls()
	slices.Sort(observed)
	if len(want) < 200 || checked != len(cases) {
		t.Fatal("incomplete integration coverage")
	}
	t.Logf("%d distinct public RPCs exercised, including %d generated services", len(want), checked)
	if !slices.Equal(observed, want) || len(catalog.List(catalog.StatusPending, catalog.StatusVerified, catalog.StatusRejected)) != len(want) {
		t.Fatalf("calls %v do not cover bindings %v", observed, want)
	}
	if len(catalog.List(catalog.StatusArchived)) == 0 {
		t.Fatal("no archived methods")
	}
	all[0].Name = "edited"
	if catalog.List()[0].Name == "edited" {
		t.Fatal("mutable catalog data")
	}
}

func TestMailboxClaimAndCheck(t *testing.T) {
	const id = 314159
	taken := false
	g := simulate(t, "", func(r *request) bool {
		switch r.method {
		case catalog.FetchMailInfo:
			row := &wire.Mail{MailId: id, TakeAttachment: taken, CreateTime: 20, ExpireTime: 40}
			if !taken {
				row.Attachments = []*wire.RewardSlot{{}}
			}
			r.reply(&wire.ResMailInfo{Mails: []*wire.Mail{row, {MailId: 2}}})
		case catalog.TakeAttachmentFromMail:
			var req lq.ReqTakeAttachment
			if proto.Unmarshal(r.body, &req) != nil || req.MailId != id || taken {
				r.t.Error("unexpected mail claim")
			}
			taken = true
			r.reply(&lq.ResCommon{})
		default:
			return false
		}
		return true
	})
	c := g.login(t)
	ctx := t.Context()
	box, err := c.Mailbox(ctx)
	if err != nil || len(box.Pending) != 1 || box.AttachmentTaken(id) {
		t.Fatal("pending", err)
	}
	m := box.Pending[0]
	if m.ClaimableAt(time.Time{}) || m.ClaimableAt(timestamp(19)) || !m.ClaimableAt(timestamp(20)) || m.ClaimableAt(timestamp(40)) {
		t.Fatal("invalid claim window")
	}
	m.ExpiresAt = time.Time{}
	if !m.ClaimableAt(timestamp(41)) {
		t.Fatal("no deadline")
	}
	actions, err := c.Actions(catalog.TakeAttachmentFromMail)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = actions.Mailbox.TakeAttachmentFromMail(ctx, &lq.ReqTakeAttachment{MailId: m.ID}); err != nil {
		t.Fatal(err)
	}
	after, err := c.Mailbox(ctx)
	if err != nil || len(after.Pending) != 0 || !after.AttachmentTaken(id) || after.AttachmentTaken(2) {
		t.Fatal("confirmation", err)
	}
	body, err := json.Marshal([]Mailbox{box, after})
	if err != nil || strings.Contains(string(body), "314159") {
		t.Fatal("mail ID in JSON")
	}
}

func TestMailboxRejectsAmbiguousIdentity(t *testing.T) {
	for _, id := range []uint32{0, 1} {
		g := simulate(t, "", func(r *request) bool {
			if r.method != catalog.FetchMailInfo {
				return false
			}
			r.reply(&wire.ResMailInfo{Mails: []*wire.Mail{{MailId: 1, TakeAttachment: true}, {MailId: id, Attachments: []*wire.RewardSlot{{}}}}})
			return true
		})
		if _, err := g.login(t).Mailbox(t.Context()); !errors.Is(err, ErrProtocol) {
			t.Fatal("ambiguous mail", err)
		}
	}
}
