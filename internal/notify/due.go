package notify

import (
	"fmt"
	"sort"
	"strings"

	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/queue"
)

// Alert is one item that has crossed one of its lead times.
type Alert struct {
	Item queue.Ranked
	// Lead is the lead the item crossed: the smallest one that its days
	// left have reached.
	Lead int
}

// Due returns the alerts to send now, in queue order. It is pure: seen
// reports whether the alert for an item ref at a lead went out before.
//
// An item alerts when it has a known value of at least the floor and its
// days left have reached a lead whose alert has not gone out. Only the
// tightest such lead alerts, so an item that turns up with one day left gets
// one alert, not one per lead. An item with no known value never alerts.
func Due(ranked []queue.Ranked, p Policy, seen func(ref string, lead int) bool) []Alert {
	leads := append([]int(nil), p.LeadDays...)
	sort.Ints(leads)
	var out []Alert
	for _, it := range ranked {
		if !it.Valued || it.AtRisk < p.Floor {
			continue
		}
		for _, lead := range leads {
			if it.DaysLeft > lead {
				continue
			}
			if !seen(it.Ref, lead) {
				out = append(out, Alert{Item: it, Lead: lead})
			}
			break
		}
	}
	return out
}

// Covered returns the leads an alert at lead settles: that lead and every
// longer one. Marking them all stops a longer lead from alerting later.
func Covered(p Policy, lead int) []int {
	var out []int
	for _, l := range p.LeadDays {
		if l >= lead {
			out = append(out, l)
		}
	}
	return out
}

func daysPhrase(n int) string {
	if n <= 1 {
		return "today"
	}
	return fmt.Sprintf("%d days", n)
}

func short(d date.Date) string {
	return fmt.Sprintf("%d %s", d.Day, d.Month.String()[:3])
}

// AlertMessage words the push for one alert. It names the dollar value and
// the deadline (S1).
func AlertMessage(a Alert, link string) Message {
	it := a.Item
	body := it.Action
	by := it.SafeBy
	if by.IsZero() {
		by = it.Deadline
	}
	switch {
	case by.IsZero():
	case it.DaysLeft <= 1:
		body += " today"
	default:
		body += fmt.Sprintf(" by %s (%d days)", short(by), it.DaysLeft)
	}
	if !it.Deadline.IsZero() && it.Deadline != by {
		body += fmt.Sprintf(". Ends %s", short(it.Deadline))
	}
	return Message{
		Title:    fmt.Sprintf("%s at risk: %s", it.AtRisk, it.Title),
		Body:     body + ".",
		Priority: PriorityAlert,
		Link:     link,
	}
}

// DigestInput is what the weekly digest reports.
type DigestInput struct {
	// Ranked is the whole queue, in order.
	Ranked []queue.Ranked
	// Top is how many items to list.
	Top int
	// Stale counts the cards whose offers need reading again.
	Stale int
	// OutsideCount and OutsideTotal describe the added offers that expire
	// this week and are not in the queue.
	OutsideCount int
	OutsideTotal money.Cents
}

// DigestMessage words the weekly digest: the dollars at risk in the coming
// week, the top of the queue, stale cards, and one line for the offers
// outside the queue.
func DigestMessage(in DigestInput, link string) Message {
	week := queue.Horizon(in.Ranked, 7)
	var total money.Cents
	for _, it := range week {
		if it.Valued {
			total += it.AtRisk
		}
	}
	title := "Nothing at risk this week"
	if len(week) > 0 {
		title = fmt.Sprintf("%s at risk this week in %s", total, plural(len(week), "item"))
	}
	var lines []string
	for i, it := range in.Ranked {
		if i == in.Top || it.Kind == queue.KindCaptureStale {
			break
		}
		value := "value unknown"
		if it.Valued {
			value = it.AtRisk.String()
		}
		when := "no deadline"
		if !it.Deadline.IsZero() {
			when = daysPhrase(it.DaysLeft)
		}
		lines = append(lines, fmt.Sprintf("• %s · %s · %s", value, when, it.Title))
	}
	if in.Stale > 0 {
		lines = append(lines, fmt.Sprintf("%s to reopen on a computer: the offers there have not been read lately.",
			plural(in.Stale, "card")))
	}
	if in.OutsideCount > 0 {
		lines = append(lines, fmt.Sprintf("%s expire this week, worth %s.",
			plural(in.OutsideCount, "other added offer"), in.OutsideTotal))
	}
	if len(lines) == 0 {
		lines = append(lines, "The queue is empty.")
	}
	return Message{Title: title, Body: strings.Join(lines, "\n"), Priority: PriorityDigest, Link: link}
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
