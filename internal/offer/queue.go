package offer

import (
	"context"
	"fmt"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/settings"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// QueueSource puts wanted offers in the queue. An offer is wanted when it is
// starred or its merchant is on the watchlist; the QueueAllAdded setting
// widens that to every added offer.
//
//	added, wanted                      offer:<id>              use it
//	available, wanted, adding is off   offer:<id>              add it, then use it
//	held, wanted                       offer_pick:<group key>  pick a card
//
// An available offer at an issuer with automatic adding on is left out: it is
// added the next time its card's offers page is open.
type QueueSource struct {
	DB sqlite.Storage
	// Points values points offers. Nil leaves them without a dollar figure.
	Points func(st sqlite.Storage) (PointValuer, error)
}

var _ queue.Source = QueueSource{}

func (s QueueSource) valuer() (PointValuer, error) {
	if s.Points == nil {
		return nil, nil
	}
	return s.Points(s.DB)
}

// Items returns the open offer items as of today.
func (s QueueSource) Items(_ context.Context, today date.Date) ([]queue.Item, error) {
	cfg, err := settings.Load(s.DB)
	if err != nil {
		return nil, err
	}
	points, err := s.valuer()
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(`SELECT o.*, m.name AS m_name, m.watch AS m_watch, i.auto_add AS i_auto_add
		FROM offers o
		JOIN merchants m ON m.id = o.merchant_id
		JOIN cards c ON c.id = o.card_id
		JOIN issuers i ON i.id = c.issuer_id
		WHERE o.status IN ('available', 'added') AND o.expires_on >= ? AND o.archived = 0
		  AND (c.closed_on IS NULL OR c.closed_on > ?)
		ORDER BY o.id`, today.String(), today.String())
	if err != nil {
		return nil, err
	}
	var items []queue.Item
	picks := map[string]bool{}
	for _, r := range rows {
		o := fromRow(r)
		wanted := o.Starred || r.Bool("m_watch") || (cfg.QueueAllAdded && o.Status == StatusAdded)
		if !wanted {
			continue
		}
		it := queue.Item{
			Ref:      "offer:" + string(o.ID),
			Kind:     queue.KindOffer,
			Title:    r.Str("m_name") + ": " + o.Title,
			Card:     o.Card,
			Merchant: o.Merchant,
			Deadline: o.Expires,
			SafeBy:   safeBy(o.Expires, cfg.OfferMarginDays, today),
		}
		if !o.HasEnd() {
			// No end date is known, so none is promised: the item does not lapse.
			it.Deadline, it.SafeBy = date.Date{}, date.Date{}
		}
		it.AtRisk, it.Valued = o.Reward.AtRisk(points)
		switch {
		case o.Status == StatusAdded:
			it.Action = "Use it"
		case o.Hold != HoldNone:
			if picks[o.GroupKey] {
				continue // one pick item per offer, however many cards show it
			}
			picks[o.GroupKey] = true
			it.Ref, it.Kind, it.Card = "offer_pick:"+o.GroupKey, queue.KindOfferPick, ""
			it.Action = "Pick a card"
		case !r.Bool("i_auto_add"):
			it.Action = "Add it, then use it"
		default:
			continue
		}
		items = append(items, it)
	}
	return items, nil
}

// safeBy takes a margin off a deadline, without going before today.
func safeBy(deadline date.Date, margin int, today date.Date) date.Date {
	by := deadline.AddDays(-margin)
	if by.Before(today) {
		by = today
	}
	if by.After(deadline) {
		by = deadline
	}
	return by
}

// Outside counts the added offers that expire within days of today and are
// not wanted, with the total of those whose value is known. The weekly digest
// reports them in one line.
func (s QueueSource) Outside(today date.Date, days int) (count int, total money.Cents, err error) {
	cfg, err := settings.Load(s.DB)
	if err != nil || cfg.QueueAllAdded {
		return 0, 0, err
	}
	points, err := s.valuer()
	if err != nil {
		return 0, 0, err
	}
	rows, err := s.DB.Query(`SELECT o.* FROM offers o JOIN merchants m ON m.id = o.merchant_id
		WHERE o.status = 'added' AND o.starred = 0 AND o.archived = 0 AND m.watch = 0
		  AND o.expires_on >= ? AND o.expires_on <= ?`,
		today.String(), today.AddDays(days).String())
	for _, o := range fromRows(rows) {
		count++
		if v, ok := o.Reward.AtRisk(points); ok {
			total += v
		}
	}
	return count, total, err
}

// StaleSource reminds the owner to open a card's offers page when its last
// capture is older than the issuer's StaleAfterDays (O10). A partial capture
// counts: some issuers' pages are never read whole, and the reminder is
// about opening the page, which a partial reading shows was done. A card at
// an issuer with no adapter never goes stale.
type StaleSource struct {
	DB sqlite.Storage
}

var _ queue.Source = StaleSource{}

// Items returns one item per stale card. The items carry no value and no
// deadline.
func (s StaleSource) Items(_ context.Context, today date.Date) ([]queue.Item, error) {
	rows, err := s.DB.Query(`SELECT c.id, c.nickname, c.last4, i.name AS issuer, i.stale_after_days,
			(SELECT MAX(k.taken_at) FROM captures k WHERE k.card_id = c.id) AS last_at
		FROM cards c JOIN issuers i ON i.id = c.issuer_id
		WHERE i.captures = 1 AND (c.closed_on IS NULL OR c.closed_on > ?)
		ORDER BY c.id`, today.String())
	if err != nil {
		return nil, err
	}
	var items []queue.Item
	for _, r := range rows {
		last := r.Time("last_at")
		title := fmt.Sprintf("%s ···%s: offers never read", r.Str("nickname"), r.Str("last4"))
		if !last.IsZero() {
			age := today.DaysSince(date.Of(last))
			if age < int(r.Int("stale_after_days")) {
				continue
			}
			title = fmt.Sprintf("%s ···%s: offers last read %d days ago", r.Str("nickname"), r.Str("last4"), age)
		}
		items = append(items, queue.Item{
			Ref:    "capture_stale:" + r.Str("id"),
			Kind:   queue.KindCaptureStale,
			Title:  title,
			Action: "Open its " + r.Str("issuer") + " offers page on a computer",
			Card:   card.ID(r.Str("id")),
		})
	}
	return items, nil
}
