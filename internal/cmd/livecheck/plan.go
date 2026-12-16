package main

import (
	"context"
	"errors"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
)

type step struct {
	name  string
	check func(context.Context, *majsoul.Client) error
}

func discard[T any](_ T, err error) error { return err }

// Reviewed, fixed read-only operations. Never populate this from a result of
// catalog.List: a newly generated method must not enter a live run implicitly.
var standard = []step{
	{catalog.FetchDailySignInInfo, func(ctx context.Context, c *majsoul.Client) error { return discard(c.SignInDays(ctx)) }},
	{catalog.FetchTitleList, func(ctx context.Context, c *majsoul.Client) error { return discard(c.Titles(ctx)) }},
	{catalog.FetchRandomCharacter, func(ctx context.Context, c *majsoul.Client) error { return discard(c.RandomCharacters(ctx)) }},
	{catalog.FetchVIPReward, func(ctx context.Context, c *majsoul.Client) error { return discard(c.VIPRewards(ctx)) }},
	{catalog.FetchAccountCharacterInfo, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Account.FetchAccountCharacterInfo(ctx))
	}},
	{catalog.FetchCommonView, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Characters.FetchCommonView(ctx))
	}},
	{catalog.FetchAllCommonViews, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Characters.FetchAllCommonViews(ctx))
	}},
	{catalog.FetchActivityList, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Activity.FetchActivityList(ctx))
	}},
	{catalog.FetchActivityInterval, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Activity.FetchActivityInterval(ctx))
	}},
	{catalog.FetchActivityBuff, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Activity.FetchActivityBuff(ctx))
	}},
	{catalog.FetchAccountActivityData, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Activity.FetchAccountActivityData(ctx))
	}},
	{catalog.FetchChallengeInfo, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Challenge.FetchChallengeInfo(ctx))
	}},
	{catalog.FetchChallengeSeason, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Challenge.FetchChallengeSeason(ctx))
	}},
	{catalog.FetchAchievementRate, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Rankings.FetchAchievementRate(ctx))
	}},
	{catalog.FetchShopInterval, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Inventory.FetchShopInterval(ctx))
	}},
	{catalog.FetchMaintainNotice, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Mailbox.FetchMaintainNotice(ctx))
	}},
	{catalog.FetchServerMaintenanceInfo, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Server.FetchServerMaintenanceInfo(ctx))
	}},
}

var (
	errNoSections = errors.New("no valid snapshot sections")
	errActiveGame = errors.New("active game")
)

// This separate plan is never appended to the standard one. Its first
// query checks game state again before any further reads. No per-account
// content, section names, counts, or credentials enter the report.
var overview = []step{
	{catalog.FetchGamingInfo, func(ctx context.Context, c *majsoul.Client) error {
		state, err := c.Queries().Server.FetchGamingInfo(ctx)
		if err != nil {
			return err
		}
		if state.GetGameInfo().GetGameUuid() != "" {
			return errActiveGame
		}
		return nil
	}},
	{catalog.FetchAnnualReportInfo, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Reports.FetchAnnualReportInfo(ctx))
	}},
	{catalog.FetchSeerInfo, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Reports.FetchSeerInfo(ctx))
	}},
	{catalog.FetchSeerReportList, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Reports.FetchSeerReportList(ctx))
	}},
	{catalog.FetchAccountSettings, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Account.FetchAccountSettings(ctx))
	}},
	{catalog.FetchCommentSetting, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Account.FetchCommentSetting(ctx))
	}},
	{catalog.FetchModNicknameTime, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Account.FetchModNicknameTime(ctx))
	}},
	{catalog.FetchServerSettings, func(ctx context.Context, c *majsoul.Client) error {
		return discard(c.Queries().Server.FetchServerSettings(ctx))
	}},
	{catalog.FetchInfo, func(ctx context.Context, c *majsoul.Client) error {
		info, err := c.Queries().Account.FetchInfo(ctx)
		if err != nil {
			return err
		}
		for _, section := range info.Sections() {
			if section.OK() {
				return nil
			}
		}
		return errNoSections
	}},
}
