package reconcile

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// FeedAccount is one account of the read-only feed and the card it is.
type FeedAccount struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Org  string `json:"org"`
	// Card is empty until the account is mapped to a card. Transactions of
	// an unmapped account are not stored.
	Card     card.ID   `json:"card,omitempty"`
	SyncedAt time.Time `json:"synced_at,omitzero"`
}

// FeedData is one account as a feed returns it.
type FeedData struct {
	ID, Name, Org string
	Rows          []Row
}

// Feed reads posted transactions from somewhere that is not a bank login.
type Feed interface {
	// Fetch returns every account with its transactions posted on or after
	// a day.
	Fetch(ctx context.Context, since date.Date) ([]FeedData, error)
}

// SimpleFIN reads a SimpleFIN Bridge. The bridge holds the bank connection;
// this side holds only an access URL, which can read and cannot move money.
// The access URL carries its own credentials, so it comes from the
// server's environment and is never stored in the database or logged.
type SimpleFIN struct {
	// AccessURL is the URL the bridge gave when its setup token was
	// claimed, in the form https://user:password@host/path.
	AccessURL string
	// Client defaults to one with a 60 second timeout.
	Client *http.Client
}

type simpleFINResponse struct {
	Errors   []string `json:"errors"`
	Accounts []struct {
		Org struct {
			Name   string `json:"name"`
			Domain string `json:"domain"`
		} `json:"org"`
		ID           string `json:"id"`
		Name         string `json:"name"`
		Transactions []struct {
			ID          string          `json:"id"`
			Posted      int64           `json:"posted"`
			Amount      string          `json:"amount"`
			Description string          `json:"description"`
			Pending     json.RawMessage `json:"pending"`
		} `json:"transactions"`
	} `json:"accounts"`
}

// Fetch implements Feed. A SimpleFIN amount is negative for money leaving
// the account, so it is flipped to make a charge positive.
func (f SimpleFIN) Fetch(ctx context.Context, since date.Date) ([]FeedData, error) {
	u, err := url.Parse(f.AccessURL)
	if err != nil || u.Scheme != "https" || u.User == nil {
		return nil, fmt.Errorf("%w: the feed access URL must be https and carry its credentials", ErrInvalid)
	}
	user := u.User
	u.User = nil
	u.Path = strings.TrimSuffix(u.Path, "/") + "/accounts"
	start := time.Date(since.Year, since.Month, since.Day, 0, 0, 0, 0, time.UTC).Unix()
	u.RawQuery = url.Values{"start-date": {strconv.FormatInt(start, 10)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	password, _ := user.Password()
	req.SetBasicAuth(user.Username(), password)
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		// A transport error can quote the URL; the credentials are no
		// longer in it.
		return nil, fmt.Errorf("reconcile: feed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reconcile: feed answered %s", resp.Status)
	}
	var body simpleFINResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("reconcile: feed: %w", err)
	}
	var out []FeedData
	for _, a := range body.Accounts {
		d := FeedData{ID: a.ID, Name: a.Name, Org: a.Org.Name}
		if d.Org == "" {
			d.Org = a.Org.Domain
		}
		for _, t := range a.Transactions {
			if t.Posted == 0 || string(t.Pending) == "true" {
				continue
			}
			amount, err := money.Parse(t.Amount)
			if err != nil {
				return nil, fmt.Errorf("reconcile: feed: amount %q: %w", t.Amount, err)
			}
			d.Rows = append(d.Rows, Row{PostedOn: date.Of(time.Unix(t.Posted, 0).UTC()), Amount: -amount,
				Description: strings.Join(strings.Fields(t.Description), " "), ExtID: t.ID})
		}
		out = append(out, d)
	}
	return out, nil
}

// Synced says what one feed sync did.
type Synced struct {
	Accounts int `json:"accounts"`
	// Unmapped counts accounts that are no card yet.
	Unmapped int `json:"unmapped"`
	Inserted int `json:"inserted"`
}

var fourDigits = regexp.MustCompile(`(^|\D)(\d{4})(\D|$)`)

// Sync fetches the feed and stores the transactions of every account that
// is mapped to a card, in one transaction. A new account is mapped by
// itself when its name holds four digits that are the last four of exactly
// one card; otherwise it waits for the owner to map it.
func (s *Store) Sync(ctx context.Context, f Feed, since date.Date) (Synced, error) {
	data, err := f.Fetch(ctx, since)
	if err != nil {
		return Synced{}, err
	}
	res := Synced{Accounts: len(data)}
	err = s.db.Transaction(func(tx sqlite.Storage) error {
		cards, err := card.NewStore(tx, s.clock.Now).Cards()
		if err != nil {
			return err
		}
		for _, a := range data {
			row, known, err := sqlite.One(tx, `SELECT card_id FROM feed_accounts WHERE account_id = ?`, a.ID)
			if err != nil {
				return err
			}
			cardID := card.ID(row.Str("card_id"))
			if !known {
				if m := fourDigits.FindStringSubmatch(a.Name); m != nil {
					var hits []card.ID
					for _, c := range cards {
						if c.Last4 == m[2] {
							hits = append(hits, c.ID)
						}
					}
					if len(hits) == 1 {
						cardID = hits[0]
					}
				}
				var ref any
				if cardID != "" {
					ref = string(cardID)
				}
				if err := tx.Exec(`INSERT INTO feed_accounts (account_id, name, org, card_id) VALUES (?, ?, ?, ?)`,
					a.ID, a.Name, a.Org, ref); err != nil {
					return err
				}
			}
			if cardID == "" {
				res.Unmapped++
				continue
			}
			n, err := s.importIn(tx, cardID, a.Rows, "feed")
			if err != nil {
				return err
			}
			res.Inserted += n
			if err := tx.Exec(`UPDATE feed_accounts SET name = ?, org = ?, synced_at = ? WHERE account_id = ?`,
				a.Name, a.Org, sqlite.Time(s.clock.Now()), a.ID); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

// FeedAccounts returns every account the feed has shown.
func (s *Store) FeedAccounts() ([]FeedAccount, error) {
	rows, err := s.db.Query(`SELECT * FROM feed_accounts ORDER BY org, name, account_id`)
	out := make([]FeedAccount, len(rows))
	for i, r := range rows {
		out[i] = FeedAccount{ID: r.Str("account_id"), Name: r.Str("name"), Org: r.Str("org"),
			Card: card.ID(r.Str("card_id")), SyncedAt: r.Time("synced_at")}
	}
	return out, err
}

// MapAccount says which card a feed account is. An empty card unmaps it.
func (s *Store) MapAccount(accountID string, c card.ID) error {
	return s.db.Transaction(func(tx sqlite.Storage) error {
		if _, ok, err := sqlite.One(tx, `SELECT 1 AS x FROM feed_accounts WHERE account_id = ?`, accountID); err != nil {
			return err
		} else if !ok {
			return fmt.Errorf("%w: feed account %q", ErrNotFound, accountID)
		}
		var ref any
		if c != "" {
			if _, err := card.NewStore(tx, s.clock.Now).Card(c); err != nil {
				return fmt.Errorf("%w: card %q", ErrNotFound, c)
			}
			ref = string(c)
		}
		return tx.Exec(`UPDATE feed_accounts SET card_id = ? WHERE account_id = ?`, ref, accountID)
	})
}
