package majsoul

import (
	"context"
	"time"

	"github.com/yueli-games/majsoul-go/catalog"
	"github.com/yueli-games/majsoul-go/internal/wire"
)

// Friends holds aggregate counts without player identities or remarks.
type Friends struct {
	Total                  int // entries in this reply
	ReportedCount, Limit   uint32
	Known, Online, Playing int
}

// Friends summarizes Lobby.fetchFriendList. Known is the number of entries
// carrying status information, which can be smaller than Total.
func (c *Client) Friends(ctx context.Context) (Friends, error) {
	var out wire.ResFriendList
	if err := c.query(ctx, catalog.FetchFriendList, &out); err != nil {
		return Friends{}, err
	}
	ret := Friends{Total: len(out.Friends), ReportedCount: out.FriendCount, Limit: out.FriendMaxCount}
	for _, entry := range out.Friends {
		if entry.State == nil {
			continue
		}
		ret.Known++
		if entry.State.IsOnline {
			ret.Online++
		}
		if entry.State.Playing != nil {
			ret.Playing++
		}
	}
	return ret, nil
}

// PendingMail describes the timing and size of an uncollected attachment.
type PendingMail struct {
	Slots                int
	CreatedAt, ExpiresAt time.Time
}

// Mailbox contains counts and pending attachments only.
type Mailbox struct {
	Total   int
	Pending []PendingMail
}

// Mailbox summarizes Lobby.fetchMailInfo, discarding titles, bodies and contents.
func (c *Client) Mailbox(ctx context.Context) (Mailbox, error) {
	var out wire.ResMailInfo
	if err := c.query(ctx, catalog.FetchMailInfo, &out); err != nil {
		return Mailbox{}, err
	}
	ret := Mailbox{Total: len(out.Mails)}
	for _, row := range out.Mails {
		if row.MailId == 0 {
			return Mailbox{}, ErrProtocol
		}
		if !row.TakeAttachment && len(row.Attachments) > 0 {
			ret.Pending = append(ret.Pending, PendingMail{Slots: len(row.Attachments), CreatedAt: timestamp(row.CreateTime), ExpiresAt: timestamp(row.ExpireTime)})
		}
	}
	return ret, nil
}
