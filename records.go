package majsoul

import (
	"context"
	"math"
	"regexp"
	"time"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
)

// MaxRecordCount is the SDK's upper bound for a single records request.
const MaxRecordCount = 30

var recordID = regexp.MustCompile(`^[0-9a-zA-Z_-]{1,100}$`)

// Record identifies a game without revealing opponents or remarks.
type Record struct {
	UUID               string
	StartedAt, EndedAt time.Time
}

// Result is the authenticated player's settlement. Place starts at one and
// follows the server's final order, including ties. Scores can be negative.
type Result struct {
	Record
	Category, ModeID     uint32
	Players, Place       int
	Points, GradingScore int32
	Level                Level
	// Peak season and personal match rating, when included in the record.
	PeakSeasonID, PeakCategory uint32
	OriginMR, FinalMR          uint32
}

// Records is a page of results. Excluded counts entries with no usable
// personal settlement. Advance start by len(Results) + Excluded.
type Records struct {
	Total    uint32
	Results  []Result
	Excluded int
}

// Records requests Lobby.fetchGameRecordList with a zero-based start and
// count in [1, MaxRecordCount]. It never requests another player's records.
func (c *Client) Records(ctx context.Context, start, count uint32) (Records, error) {
	if count == 0 || count > MaxRecordCount || start > math.MaxUint32-count {
		return Records{}, ErrPage
	}
	req := &wire.ReqGameRecordList{Start: start, Count: count}
	var out wire.ResGameRecordList
	if err := c.s.rpc(ctx, catalog.FetchGameRecordList, req, &out); err != nil {
		return Records{}, err
	}
	if len(out.RecordList) > int(count) {
		return Records{}, ErrProtocol
	}
	ret := Records{Total: out.TotalCount}
	for _, game := range out.RecordList {
		row, ok, err := settlement(game, c.initial.AccountID)
		if err != nil {
			return Records{}, err
		}
		if !ok {
			ret.Excluded++
			continue
		}
		ret.Results = append(ret.Results, row)
	}
	return ret, nil
}

func settlement(game *wire.RecordGame, accountID uint32) (Result, bool, error) {
	players := game.Result.GetPlayers()
	n := len(players)
	if !recordID.MatchString(game.Uuid) || game.EndTime == 0 || game.EndTime < game.StartTime || n != 3 && n != 4 {
		return Result{}, false, nil
	}
	var own *wire.RecordGame_AccountInfo
	for _, player := range game.Accounts {
		if player.AccountId == accountID {
			if own != nil {
				return Result{}, false, ErrProtocol
			}
			own = player
		}
	}
	if own == nil {
		return Result{}, false, nil
	}
	if game.Config == nil || own.Seat >= uint32(n) {
		return Result{}, false, ErrProtocol
	}
	row := Result{
		Record:   Record{UUID: game.Uuid, StartedAt: timestamp(game.StartTime), EndedAt: timestamp(game.EndTime)},
		Category: game.Config.GetCategory(), ModeID: game.Config.GetMeta().GetModeId(), Players: n,
		Level: level(own.Level), PeakSeasonID: game.Config.GetMeta().GetPeakSeasonId(),
		PeakCategory: game.Config.GetMeta().GetPeakCategory(),
	}
	if n == 3 {
		row.Level = level(own.Level3)
	}
	var seen [4]bool
	for i, player := range players {
		if player.Seat >= uint32(n) || seen[player.Seat] {
			return Result{}, false, ErrProtocol
		}
		seen[player.Seat] = true
		if player.Seat == own.Seat {
			row.Place = i + 1
			row.Points = player.PartPoint_1
			row.GradingScore = player.GradingScore
			row.OriginMR = player.OriginMr
			row.FinalMR = player.FinalMr
		}
	}
	return row, true, nil
}

// Favorites contains saved game IDs and times. Private notes are not decoded.
type Favorites struct {
	Limit   uint32
	Records []Record
}

// Favorites reads Lobby.fetchCollectedGameRecordList.
func (c *Client) Favorites(ctx context.Context) (Favorites, error) {
	var out wire.ResCollectedGameRecordList
	if err := c.query(ctx, catalog.FetchCollectedGameRecordList, &out); err != nil {
		return Favorites{}, err
	}
	ret := Favorites{Limit: out.RecordCollectLimit}
	for _, game := range out.RecordList {
		if !recordID.MatchString(game.Uuid) || game.EndTime != 0 && game.EndTime < game.StartTime {
			return Favorites{}, ErrProtocol
		}
		ret.Records = append(ret.Records, Record{UUID: game.Uuid, StartedAt: timestamp(game.StartTime), EndedAt: timestamp(game.EndTime)})
	}
	return ret, nil
}

// ModeStats describes one ranked mode across all levels. Places contains
// counts ordered by finishing position, beginning with first place.
type ModeStats struct {
	Mode, Games, Rounds      uint32
	Places                   []uint32
	Calls, Riichi, MaxRepeat uint32
}

// RankStats provides independent lifetime and monthly aggregates.
type RankStats struct {
	Total, Month     []ModeStats
	MonthRefreshedAt time.Time
}

// RankStats reads Lobby.fetchAccountStatisticInfo for the signed-in account.
// Per-level breakdowns are excluded to avoid double counting the aggregates.
func (c *Client) RankStats(ctx context.Context) (RankStats, error) {
	var out wire.ResAccountStatisticInfo
	req := &wire.ReqAccountStatisticInfo{AccountId: c.initial.AccountID}
	if err := c.s.rpc(ctx, catalog.FetchAccountStatisticInfo, req, &out); err != nil {
		return RankStats{}, err
	}
	rank := out.DetailData.GetRankStatistic()
	total, err := modes(rank.GetTotalStatistic())
	if err != nil {
		return RankStats{}, err
	}
	month, err := modes(rank.GetMonthStatistic())
	if err != nil {
		return RankStats{}, err
	}
	return RankStats{Total: total, Month: month, MonthRefreshedAt: timestamp(rank.GetMonthRefreshTime())}, nil
}

func modes(data *wire.AccountDetailStatisticV2_RankStatistic_RankData) ([]ModeStats, error) {
	var rows []ModeStats
	for _, v := range data.GetAllLevelStatistic().GetGameMode() {
		if v.GameCountSum == 0 {
			continue
		}
		if len(v.GameFinalPosition) > 4 || v.MingCountSum > v.RoundCountSum || v.LiqiCountSum > v.RoundCountSum {
			return nil, ErrProtocol
		}
		rows = append(rows, ModeStats{Mode: v.Mode, Games: v.GameCountSum, Rounds: v.RoundCountSum, Places: v.GameFinalPosition,
			Calls: v.MingCountSum, Riichi: v.LiqiCountSum, MaxRepeat: v.HighestLianzhuang})
	}
	return rows, nil
}
