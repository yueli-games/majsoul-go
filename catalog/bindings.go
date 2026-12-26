package catalog

// PackageVersion and ResourceVersion identify the reviewed schema and
// evidence baseline. Client.Version reports the runtime WebGL build.
const (
	PackageVersion  = "4.0.52"
	ResourceVersion = "0.16.306"
)

// Access indicates what an implemented method is allowed to do.
type Access string

const (
	// AccessSession identifies explicit connection and login lifecycle calls.
	AccessSession Access = "session"
	// AccessRead marks queries without an explicit account change.
	AccessRead Access = "read"
	// AccessWrite requires an explicit grant to the requested method.
	AccessWrite Access = "write"
)

type binding struct {
	name, module string
	access       Access
	summary      string
	protected    bool
}

type build struct {
	pkg, resource string
}

type observation struct {
	date      string
	rejection uint32
}

// Each build needs its own real observations. Keep older observations
// for History, never carry a success or rejection into a later release.
var evidence = map[build]map[string]observation{
	{"4.0.52", "0.16.306"}: {
		Login:             {"2026-12-26", 0},
		RequestConnection: {"2026-12-26", 0},
	},
	{"4.0.52", "0.16.304"}: {
		FetchAccountInfo:     {"2026-12-16", 0},
		FetchBagInfo:         {"2026-12-16", 0},
		FetchGamingInfo:      {"2026-12-16", 0},
		FetchMonthTicketInfo: {"2026-12-16", 0},
		FetchReviveCoinInfo:  {"2026-12-16", 0},
		Login:                {"2026-12-16", 0},
		RequestConnection:    {"2026-12-16", 0},
	},
	{"4.0.52", "0.16.303"}: {
		FetchAccountSettings:  {"2026-12-16", 0},
		FetchAnnualReportInfo: {"2026-12-16", 0},
		FetchCommentSetting:   {"2026-12-16", 0},
		FetchGamingInfo:       {"2026-12-16", 0},
		FetchInfo:             {"2026-12-16", 0},
		FetchModNicknameTime:  {"2026-12-16", 0},
		FetchSeerInfo:         {"2026-12-16", 0},
		FetchSeerReportList:   {"2026-12-16", 0},
		FetchServerSettings:   {"2026-12-16", 0},
		Login:                 {"2026-12-16", 0},
		RequestConnection:     {"2026-12-16", 0},
	},
	{"4.0.51", "0.16.299"}: {
		FetchAccountActivityData:     {"2026-12-15", 0},
		FetchAccountCharacterInfo:    {"2026-12-15", 6},
		FetchAccountInfo:             {"2026-12-15", 0},
		FetchAccountStatisticInfo:    {"2026-12-15", 0},
		FetchAchievement:             {"2026-12-15", 0},
		FetchAchievementRate:         {"2026-12-15", 0},
		FetchActivityBuff:            {"2026-12-15", 0},
		FetchActivityInterval:        {"2026-12-15", 0},
		FetchActivityList:            {"2026-12-15", 0},
		FetchAllCommonViews:          {"2026-12-15", 0},
		FetchBagInfo:                 {"2026-12-15", 0},
		FetchChallengeInfo:           {"2026-12-15", 0},
		FetchChallengeSeason:         {"2026-12-15", 0},
		FetchCharacterInfo:           {"2026-12-15", 0},
		FetchCollectedGameRecordList: {"2026-12-15", 0},
		FetchCommonView:              {"2026-12-15", 0},
		FetchDailySignInInfo:         {"2026-12-15", 2},
		FetchDailyTask:               {"2026-12-15", 0},
		FetchFriendList:              {"2026-12-15", 0},
		FetchGameRecordList:          {"2026-12-15", 0},
		FetchMailInfo:                {"2026-12-15", 0},
		FetchMaintainNotice:          {"2026-12-15", 0},
		FetchMonthTicketInfo:         {"2026-12-15", 0},
		FetchRandomCharacter:         {"2026-12-15", 0},
		FetchReviveCoinInfo:          {"2026-12-15", 0},
		FetchServerMaintenanceInfo:   {"2026-12-15", 0},
		FetchServerTime:              {"2026-12-15", 0},
		FetchShopInfo:                {"2026-12-15", 0},
		FetchShopInterval:            {"2026-12-15", 0},
		FetchTitleList:               {"2026-12-15", 0},
		FetchVIPReward:               {"2026-12-15", 0},
		Login:                        {"2026-12-15", 0},
		RequestConnection:            {"2026-12-15", 0},
	},
}
