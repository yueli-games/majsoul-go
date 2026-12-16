package majsoul

import (
	"context"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
)

// Item is an inventory stack, using the game's item ID.
type Item struct {
	ID, Count uint32
}

// Bag reads nonempty inventory stacks via Lobby.fetchBagInfo.
func (c *Client) Bag(ctx context.Context) ([]Item, error) {
	var out wire.ResBagInfo
	if err := c.query(ctx, catalog.FetchBagInfo, &out); err != nil {
		return nil, err
	}
	if out.Bag == nil {
		return nil, ErrProtocol
	}
	items := make([]Item, 0, len(out.Bag.GetItems()))
	for _, row := range out.Bag.GetItems() {
		if row.ItemId == 0 {
			return nil, ErrProtocol
		}
		if row.Stack > 0 {
			items = append(items, Item{ID: row.ItemId, Count: row.Stack})
		}
	}
	return items, nil
}

// Good is a shop listing. The listing ID is distinct from the inventory item
// ID. Purchase limits and prices belong to the game's separate item database.
type Good struct {
	ID, Bought uint32
}

// RefreshCount represents the shop's refresh counter and its limit.
type RefreshCount struct{ Count, Limit uint32 }

// Shop holds the displayed general-store shelf in server order.
type Shop struct {
	Goods                    []Good
	FreeRefresh, PaidRefresh RefreshCount
}

// Shop reads Lobby.fetchShopInfo without refreshing the shelf or buying items.
func (c *Client) Shop(ctx context.Context) (Shop, error) {
	var out wire.ResShopInfo
	if err := c.query(ctx, catalog.FetchShopInfo, &out); err != nil {
		return Shop{}, err
	}
	shelf := out.ShopInfo.GetZhp()
	if shelf == nil {
		return Shop{}, ErrProtocol
	}
	bought := make(map[uint32]uint32, len(shelf.BuyRecords))
	for _, row := range shelf.BuyRecords {
		if _, ok := bought[row.Id]; ok || row.Id == 0 {
			return Shop{}, ErrProtocol
		}
		bought[row.Id] = row.Count
	}
	ret := Shop{
		FreeRefresh: RefreshCount{Count: shelf.FreeRefresh.GetCount(), Limit: shelf.FreeRefresh.GetLimit()},
		PaidRefresh: RefreshCount{Count: shelf.CostRefresh.GetCount(), Limit: shelf.CostRefresh.GetLimit()},
	}
	seen := make(map[uint32]bool, len(shelf.Goods))
	for _, id := range shelf.Goods {
		if id == 0 || seen[id] {
			return Shop{}, ErrProtocol
		}
		seen[id] = true
		ret.Goods = append(ret.Goods, Good{ID: id, Bought: bought[id]})
	}
	return ret, nil
}

// Character is one owned character and its currently selected outfit.
type Character struct {
	ID, SkinID, Bond, Experience uint32
	Contract                     bool
}

// Characters describes the roster, owned outfits and gift counters.
type Characters struct {
	MainID               uint32
	Roster               []Character
	Skins                []uint32
	GiftsSent, GiftLimit uint32
}

// Characters reads Lobby.fetchCharacterInfo.
func (c *Client) Characters(ctx context.Context) (Characters, error) {
	var out wire.ResCharacterInfo
	if err := c.query(ctx, catalog.FetchCharacterInfo, &out); err != nil {
		return Characters{}, err
	}
	ret := Characters{MainID: out.MainCharacterId, Skins: out.Skins, GiftsSent: out.SendGiftCount, GiftLimit: out.SendGiftLimit}
	for _, row := range out.Characters {
		if row.Charid == 0 {
			return Characters{}, ErrProtocol
		}
		ret.Roster = append(ret.Roster, Character{ID: row.Charid, SkinID: row.Skin, Bond: row.Level, Experience: row.Exp, Contract: row.IsUpgraded})
	}
	return ret, nil
}

// Outfit identifies an entry in a random character selection pool.
type Outfit struct{ CharacterID, SkinID uint32 }

// RandomCharacters is the user's current random selection setting.
type RandomCharacters struct {
	Enabled bool
	Pool    []Outfit
}

// RandomCharacters reads Lobby.fetchRandomCharacter.
func (c *Client) RandomCharacters(ctx context.Context) (RandomCharacters, error) {
	var out wire.ResRandomCharacter
	if err := c.query(ctx, catalog.FetchRandomCharacter, &out); err != nil {
		return RandomCharacters{}, err
	}
	ret := RandomCharacters{Enabled: out.Enabled}
	for _, row := range out.Pool {
		ret.Pool = append(ret.Pool, Outfit{CharacterID: row.CharacterId, SkinID: row.SkinId})
	}
	return ret, nil
}

// Titles returns the account's title IDs from Lobby.fetchTitleList.
func (c *Client) Titles(ctx context.Context) ([]uint32, error) {
	var out wire.ResTitleList
	if err := c.query(ctx, catalog.FetchTitleList, &out); err != nil {
		return nil, err
	}
	return out.TitleList, nil
}
