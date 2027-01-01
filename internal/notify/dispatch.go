package notify

import (
	"context"
	"fmt"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Dispatcher turns the queue into pushes: an alert for each item that
// crosses a lead, and the weekly digest.
type Dispatcher struct {
	Queue    queue.Source
	Sent     Sent
	Notifier Notifier
	// Policy returns the owner's current alert settings.
	Policy func() (Policy, error)
	// Outside, when set, counts the added offers expiring within days that
	// are not in the queue, for the digest's one-line summary.
	Outside func(today date.Date, days int) (int, money.Cents, error)
	// Link is the dashboard address the pushes open.
	Link string
}

// DigestSlot returns the most recent instant at or before now at which a
// digest was scheduled.
func DigestSlot(p Policy, now time.Time) time.Time {
	y, m, d := now.Date()
	slot := time.Date(y, m, d, p.DigestHour, 0, 0, 0, now.Location())
	for slot.Weekday() != p.DigestDay || slot.After(now) {
		slot = slot.AddDate(0, 0, -1)
	}
	return slot
}

// Run sends what is due at now and returns how many pushes went out. An
// alert is recorded only after it was delivered, so a failed push is tried
// again on the next run.
//
// The digest is tied to its slot, not to the moment Run happens to be
// called: a server that was off at the digest hour sends it when it next
// runs.
func (d *Dispatcher) Run(ctx context.Context, now time.Time) (int, error) {
	p, err := d.Policy()
	if err != nil {
		return 0, err
	}
	today := date.Of(now)
	items, err := d.Queue.Items(ctx, today)
	if err != nil {
		return 0, err
	}
	ranked := queue.Rank(items, today)

	var seenErr error
	due := Due(ranked, p, func(ref string, lead int) bool {
		ok, err := d.Sent.Seen(ctx, ref, lead)
		if err != nil {
			seenErr = err
			return true
		}
		return ok
	})
	if seenErr != nil {
		return 0, seenErr
	}
	sent := 0
	for _, a := range due {
		if err := d.Notifier.Send(ctx, AlertMessage(a, d.Link)); err != nil {
			return sent, fmt.Errorf("notify: alert for %s: %w", a.Item.Ref, err)
		}
		sent++
		for _, lead := range Covered(p, a.Lead) {
			if err := d.Sent.Mark(ctx, a.Item.Ref, lead, now); err != nil {
				return sent, err
			}
		}
	}

	slot := "digest:" + date.Of(DigestSlot(p, now)).String()
	done, err := d.Sent.Seen(ctx, slot, 0)
	if err != nil || done {
		return sent, err
	}
	in := DigestInput{Ranked: ranked, Top: 5}
	for _, it := range ranked {
		if it.Kind == queue.KindCaptureStale {
			in.Stale++
		}
	}
	if d.Outside != nil {
		if in.OutsideCount, in.OutsideTotal, err = d.Outside(today, 7); err != nil {
			return sent, err
		}
	}
	if err := d.Notifier.Send(ctx, DigestMessage(in, d.Link)); err != nil {
		return sent, fmt.Errorf("notify: digest: %w", err)
	}
	return sent + 1, d.Sent.Mark(ctx, slot, 0, now)
}

// SentStore is the Sent that keeps its record in the alerts_sent table.
type SentStore struct{ DB sqlite.Storage }

var _ Sent = SentStore{}

func (s SentStore) Seen(_ context.Context, ref string, lead int) (bool, error) {
	_, ok, err := sqlite.One(s.DB, `SELECT 1 AS x FROM alerts_sent WHERE item_ref = ? AND lead_days = ?`, ref, lead)
	return ok, err
}

func (s SentStore) Mark(_ context.Context, ref string, lead int, at time.Time) error {
	return s.DB.Exec(`INSERT OR IGNORE INTO alerts_sent (item_ref, lead_days, sent_at) VALUES (?, ?, ?)`,
		ref, lead, sqlite.Time(at))
}
