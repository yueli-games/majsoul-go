package majsoul

import (
	"context"
	"time"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
)

// Server timestamps are Unix seconds. Missing timestamps stay at Go's zero time.
func timestamp(seconds uint32) time.Time {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(int64(seconds), 0).UTC()
}

// ServerTime reads the current UTC time through Lobby.fetchServerTime.
func (c *Client) ServerTime(ctx context.Context) (time.Time, error) {
	var out wire.ResServerTime
	if err := c.query(ctx, catalog.FetchServerTime, &out); err != nil {
		return time.Time{}, err
	}
	if out.ServerTime == 0 {
		return time.Time{}, ErrProtocol
	}
	return timestamp(out.ServerTime), nil
}

// MonthTicket describes the current blessing pass. Zero timestamps indicate
// missing values. Queries never collect rewards.
type MonthTicket struct {
	ID            uint32
	ExpiresAt     time.Time
	LastClaimedAt time.Time
}

// ActiveAt checks the expiry against a timestamp from [Client.ServerTime].
func (t MonthTicket) ActiveAt(now time.Time) bool {
	return !now.IsZero() && t.ExpiresAt.After(now)
}

// ClaimedOn reports whether the last claim falls on the same game day as
// now. This service resets daily at 05:00 UTC+8 (21:00 UTC).
func (t MonthTicket) ClaimedOn(now time.Time) bool {
	return !t.LastClaimedAt.After(now) && SameGameDay(t.LastClaimedAt, now)
}

// SameGameDay reports whether two nonzero timestamps fall in the same
// reward day (05:00 UTC+8 to the next 05:00, end exclusive).
func SameGameDay(a, b time.Time) bool {
	if a.IsZero() || b.IsZero() {
		return false
	}
	day := func(t time.Time) time.Time { return t.UTC().Add(3 * time.Hour).Truncate(24 * time.Hour) }
	return day(a).Equal(day(b))
}

// MonthTicket calls Lobby.fetchMonthTicketInfo once. A zero ticket means
// the server returned no pass. Fetch the server clock separately if needed.
func (c *Client) MonthTicket(ctx context.Context) (MonthTicket, error) {
	var out wire.ResMonthTicketInfo
	if err := c.query(ctx, catalog.FetchMonthTicketInfo, &out); err != nil {
		return MonthTicket{}, err
	}
	m := out.MonthTicketInfo
	if m.GetLastPayTime() != 0 && m.GetEndTime() == 0 {
		return MonthTicket{}, ErrProtocol
	}
	return MonthTicket{ID: m.GetId(), ExpiresAt: timestamp(m.GetEndTime()), LastClaimedAt: timestamp(m.GetLastPayTime())}, nil
}

// ReviveCoin reports whether today's revival coins were already collected.
type ReviveCoin struct{ Claimed bool }

// ReviveCoin reads Lobby.fetchReviveCoinInfo without claiming coins.
func (c *Client) ReviveCoin(ctx context.Context) (ReviveCoin, error) {
	var out wire.ResReviveCoinInfo
	if err := c.query(ctx, catalog.FetchReviveCoinInfo, &out); err != nil {
		return ReviveCoin{}, err
	}
	return ReviveCoin{Claimed: out.HasGained}, nil
}

// Task is a daily task's progress, including separate completion and reward flags.
type Task struct {
	ID, Counter                uint32
	Achieved, Rewarded, Failed bool
	RewardedAt                 time.Time
}

// DailyTasks groups the task list and refresh counters provided by the server.
type DailyTasks struct {
	Tasks               []Task
	Limit, RefreshCount uint32
	HasRefreshCount     bool
}

// DailyTasks reads Lobby.fetchDailyTask. It does not refresh or replace tasks.
func (c *Client) DailyTasks(ctx context.Context) (DailyTasks, error) {
	var out wire.ResDailyTask
	if err := c.query(ctx, catalog.FetchDailyTask, &out); err != nil {
		return DailyTasks{}, err
	}
	ret := DailyTasks{Limit: out.MaxDailyTaskCount, RefreshCount: out.RefreshCount, HasRefreshCount: out.HasRefreshCount}
	for _, p := range out.Progresses {
		if p.Id == 0 {
			return DailyTasks{}, ErrProtocol
		}
		ret.Tasks = append(ret.Tasks, Task{
			ID: p.Id, Counter: p.Counter, Achieved: p.Achieved,
			Rewarded: p.Rewarded, Failed: p.Failed, RewardedAt: timestamp(p.RewardedTime),
		})
	}
	return ret, nil
}

// Achievement includes progress on both completed and unfinished achievements.
type Achievement struct {
	ID, Counter        uint32
	Achieved, Rewarded bool
	AchievedAt         time.Time
}

// Achievements holds individual progress and rewarded group IDs.
type Achievements struct {
	Progress       []Achievement
	RewardedGroups []uint32
}

// Achievements reads Lobby.fetchAchievement.
func (c *Client) Achievements(ctx context.Context) (Achievements, error) {
	var out wire.ResAchievement
	if err := c.query(ctx, catalog.FetchAchievement, &out); err != nil {
		return Achievements{}, err
	}
	ret := Achievements{RewardedGroups: out.RewardedGroup}
	for _, p := range out.Progresses {
		if p.Id == 0 {
			return Achievements{}, ErrProtocol
		}
		ret.Progress = append(ret.Progress, Achievement{
			ID: p.Id, Counter: p.Counter, Achieved: p.Achieved,
			Rewarded: p.Rewarded, AchievedAt: timestamp(p.AchievedTime),
		})
	}
	return ret, nil
}

// SignInDays reads Lobby.fetchDailySignInInfo. It never signs in for rewards.
func (c *Client) SignInDays(ctx context.Context) (uint32, error) {
	var out wire.ResDailySignInInfo
	if err := c.query(ctx, catalog.FetchDailySignInInfo, &out); err != nil {
		return 0, err
	}
	return out.SignInDays, nil
}

// VIPRewards returns the VIP levels already rewarded by Lobby.fetchVipReward.
func (c *Client) VIPRewards(ctx context.Context) ([]uint32, error) {
	var out wire.ResVipReward
	if err := c.query(ctx, catalog.FetchVIPReward, &out); err != nil {
		return nil, err
	}
	return out.GainedVipLevels, nil
}
