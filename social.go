package majsoul

import (
	"context"
	"slices"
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
	// ID is the argument to TakeAttachmentFromMail. Do not log it.
	ID                   uint32 `json:"-"`
	Slots                int
	CreatedAt, ExpiresAt time.Time
}

// ClaimableAt reports whether the attachment is available at server time now.
// A zero expiry means that the server supplied no deadline.
func (m PendingMail) ClaimableAt(now time.Time) bool {
	return m.ID != 0 && m.Slots > 0 && !now.IsZero() && !m.CreatedAt.After(now) &&
		(m.ExpiresAt.IsZero() || now.Before(m.ExpiresAt))
}

// Mailbox contains no subjects, message bodies or reward contents.
type Mailbox struct {
	Total    int
	Pending  []PendingMail
	TakenIDs []uint32 `json:"-"`
}

// PendingByExpiry returns a copy ordered by the earliest deadline first.
// Letters with no deadline come last. Check ClaimableAt before sending.
func (b Mailbox) PendingByExpiry() []PendingMail {
	queue := slices.Clone(b.Pending)
	slices.SortStableFunc(queue, func(a, b PendingMail) int {
		if a.ExpiresAt.IsZero() != b.ExpiresAt.IsZero() {
			if a.ExpiresAt.IsZero() {
				return 1
			}
			return -1
		}
		return a.ExpiresAt.Compare(b.ExpiresAt)
	})
	return queue
}

// AttachmentTaken requires an explicit server flag. A missing letter or
// an empty attachment list is insufficient to confirm a claim.
func (b Mailbox) AttachmentTaken(id uint32) bool {
	return id != 0 && slices.Contains(b.TakenIDs, id)
}

// Mailbox summarizes Lobby.fetchMailInfo, discarding titles, bodies and contents.
func (c *Client) Mailbox(ctx context.Context) (Mailbox, error) {
	var out wire.ResMailInfo
	if err := c.query(ctx, catalog.FetchMailInfo, &out); err != nil {
		return Mailbox{}, err
	}
	ret := Mailbox{Total: len(out.Mails)}
	seen := make(map[uint32]bool, len(out.Mails))
	for _, row := range out.Mails {
		if row == nil || row.MailId == 0 || seen[row.MailId] {
			return Mailbox{}, ErrProtocol
		}
		seen[row.MailId] = true
		if row.TakeAttachment {
			ret.TakenIDs = append(ret.TakenIDs, row.MailId)
		} else if len(row.Attachments) > 0 {
			ret.Pending = append(ret.Pending, PendingMail{ID: row.MailId, Slots: len(row.Attachments), CreatedAt: timestamp(row.CreateTime), ExpiresAt: timestamp(row.ExpireTime)})
		}
	}
	return ret, nil
}
