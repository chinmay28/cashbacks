package card

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/money"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Errors a Store returns.
var (
	ErrNotFound = errors.New("card: not found")
	ErrInvalid  = errors.New("card: invalid")
	ErrConflict = errors.New("card: already exists")
)

var (
	last4Re    = regexp.MustCompile(`^[0-9]{4}$`)
	issuerIDRe = regexp.MustCompile(`^[a-z0-9]{2,32}$`)
)

// ValidLast4 reports whether s is exactly four digits.
func ValidLast4(s string) bool { return last4Re.MatchString(s) }

// Store keeps issuers and cards in the database.
type Store struct {
	st  sqlite.Storage
	now func() time.Time
}

// NewStore returns a Store over st. Pass a transaction to work inside one.
func NewStore(st sqlite.Storage, now func() time.Time) *Store {
	return &Store{st: st, now: now}
}

func issuerFromRow(r sqlite.Row) Issuer {
	return Issuer{
		ID:             IssuerID(r.Str("id")),
		Name:           r.Str("name"),
		OfferScope:     OfferScope(r.Str("offer_scope")),
		AutoAdd:        r.Bool("auto_add"),
		StaleAfterDays: int(r.Int("stale_after_days")),
		Captures:       r.Bool("captures"),
	}
}

// Issuers returns every issuer by name.
func (s *Store) Issuers() ([]Issuer, error) {
	rows, err := s.st.Query(`SELECT * FROM issuers ORDER BY name COLLATE NOCASE`)
	out := make([]Issuer, len(rows))
	for i, r := range rows {
		out[i] = issuerFromRow(r)
	}
	return out, err
}

// Issuer returns one issuer.
func (s *Store) Issuer(id IssuerID) (Issuer, error) {
	row, ok, err := sqlite.One(s.st, `SELECT * FROM issuers WHERE id = ?`, string(id))
	if err != nil {
		return Issuer{}, err
	}
	if !ok {
		return Issuer{}, fmt.Errorf("%w: issuer %q", ErrNotFound, id)
	}
	return issuerFromRow(row), nil
}

// CreateIssuer adds an issuer for manual entry. Its offers are typed in by
// hand, so it can never be switched to automatic adding.
func (s *Store) CreateIssuer(id IssuerID, name string) (Issuer, error) {
	name = strings.TrimSpace(name)
	if !issuerIDRe.MatchString(string(id)) || name == "" {
		return Issuer{}, fmt.Errorf("%w: an issuer needs a name and an id of 2 to 32 lower-case letters and digits", ErrInvalid)
	}
	if _, err := s.Issuer(id); err == nil {
		return Issuer{}, fmt.Errorf("%w: issuer %q", ErrConflict, id)
	}
	if err := s.st.Exec(`INSERT INTO issuers (id, name, captures) VALUES (?, ?, 0)`, string(id), name); err != nil {
		return Issuer{}, err
	}
	return s.Issuer(id)
}

// IssuerPatch changes an issuer's switches. A nil field is left alone.
type IssuerPatch struct {
	OfferScope     *OfferScope `json:"offer_scope"`
	AutoAdd        *bool       `json:"auto_add"`
	StaleAfterDays *int        `json:"stale_after_days"`
}

// UpdateIssuer applies a patch.
func (s *Store) UpdateIssuer(id IssuerID, p IssuerPatch) (Issuer, error) {
	is, err := s.Issuer(id)
	if err != nil {
		return Issuer{}, err
	}
	if p.OfferScope != nil {
		switch *p.OfferScope {
		case ScopeUnknown, ScopePerCard, ScopeOneCard:
			is.OfferScope = *p.OfferScope
		default:
			return Issuer{}, fmt.Errorf("%w: offer_scope %q", ErrInvalid, *p.OfferScope)
		}
	}
	if p.AutoAdd != nil {
		if *p.AutoAdd && !is.Captures {
			return Issuer{}, fmt.Errorf("%w: %s has no capture adapter, so nothing can be added there automatically", ErrInvalid, is.Name)
		}
		is.AutoAdd = *p.AutoAdd
	}
	if p.StaleAfterDays != nil {
		if *p.StaleAfterDays < 1 {
			return Issuer{}, fmt.Errorf("%w: stale_after_days must be at least 1", ErrInvalid)
		}
		is.StaleAfterDays = *p.StaleAfterDays
	}
	err = s.st.Exec(`UPDATE issuers SET offer_scope = ?, auto_add = ?, stale_after_days = ? WHERE id = ?`,
		string(is.OfferScope), sqlite.Bool(is.AutoAdd), is.StaleAfterDays, string(id))
	return is, err
}

func cardFromRow(r sqlite.Row) Card {
	return Card{
		ID:            ID(r.Str("id")),
		Issuer:        IssuerID(r.Str("issuer_id")),
		Product:       r.Str("product"),
		Nickname:      r.Str("nickname"),
		Last4:         r.Str("last4"),
		Owner:         r.Str("owner"),
		OpenedOn:      r.Date("opened_on"),
		FeeFirstOn:    r.Date("fee_first_on"),
		AnnualFee:     money.Cents(r.Int("annual_fee_cents")),
		ClosedOn:      r.Date("closed_on"),
		DowngradeNote: r.Str("downgrade_note"),
	}
}

// Cards returns every card, open and closed, by issuer and nickname.
func (s *Store) Cards() ([]Card, error) {
	rows, err := s.st.Query(`SELECT * FROM cards ORDER BY issuer_id, nickname COLLATE NOCASE, id`)
	out := make([]Card, len(rows))
	for i, r := range rows {
		out[i] = cardFromRow(r)
	}
	return out, err
}

// OpenCards returns the cards that are open on a day.
func (s *Store) OpenCards(on date.Date) ([]Card, error) {
	all, err := s.Cards()
	out := all[:0]
	for _, c := range all {
		if c.Open(on) {
			out = append(out, c)
		}
	}
	return out, err
}

// Card returns one card.
func (s *Store) Card(id ID) (Card, error) {
	row, ok, err := sqlite.One(s.st, `SELECT * FROM cards WHERE id = ?`, string(id))
	if err != nil {
		return Card{}, err
	}
	if !ok {
		return Card{}, fmt.Errorf("%w: card %q", ErrNotFound, id)
	}
	return cardFromRow(row), nil
}

// Create adds a card. The id is made here; Issuer, Nickname and Last4 are
// required and Owner defaults to "me".
func (s *Store) Create(c Card) (Card, error) {
	c.Nickname = strings.TrimSpace(c.Nickname)
	c.Product = strings.TrimSpace(c.Product)
	if c.Owner == "" {
		c.Owner = "me"
	}
	if c.Nickname == "" || !ValidLast4(c.Last4) || c.AnnualFee < 0 {
		return Card{}, fmt.Errorf("%w: a card needs a nickname, four last digits and a fee that is not negative", ErrInvalid)
	}
	if _, err := s.Issuer(c.Issuer); err != nil {
		return Card{}, err
	}
	_, ok, err := sqlite.One(s.st, `SELECT id FROM cards WHERE issuer_id = ? AND last4 = ? AND owner = ?`,
		string(c.Issuer), c.Last4, c.Owner)
	if err != nil {
		return Card{}, err
	}
	if ok {
		return Card{}, fmt.Errorf("%w: a %s card ending %s", ErrConflict, c.Issuer, c.Last4)
	}
	c.ID, c.FeeFirstOn = ID(ids.New()), date.Date{}
	err = s.st.Exec(`INSERT INTO cards
		(id, issuer_id, product, nickname, last4, owner, opened_on, annual_fee_cents, closed_on, downgrade_note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		string(c.ID), string(c.Issuer), c.Product, c.Nickname, c.Last4, c.Owner,
		sqlite.Date(c.OpenedOn), int64(c.AnnualFee), sqlite.Date(c.ClosedOn), c.DowngradeNote, sqlite.Time(s.now()))
	return c, err
}

// FindOrCreate returns the card a capture names by issuer, last four digits
// and owner, registering it with label as its nickname when it is new.
func (s *Store) FindOrCreate(issuer IssuerID, last4, owner, label string) (Card, bool, error) {
	row, ok, err := sqlite.One(s.st, `SELECT * FROM cards WHERE issuer_id = ? AND last4 = ? AND owner = ?`,
		string(issuer), last4, owner)
	if err != nil {
		return Card{}, false, err
	}
	if ok {
		return cardFromRow(row), false, nil
	}
	if strings.TrimSpace(label) == "" {
		label = fmt.Sprintf("%s ···%s", issuer, last4)
	}
	c, err := s.Create(Card{Issuer: issuer, Last4: last4, Owner: owner, Nickname: label})
	return c, err == nil, err
}

// Patch changes a card. A nil field is left alone. The issuer and the last
// four digits identify the account and cannot change.
type Patch struct {
	Nickname      *string      `json:"nickname"`
	Product       *string      `json:"product"`
	Owner         *string      `json:"owner"`
	OpenedOn      *date.Date   `json:"opened_on"`
	AnnualFee     *money.Cents `json:"annual_fee_cents"`
	ClosedOn      *date.Date   `json:"closed_on"`
	DowngradeNote *string      `json:"downgrade_note"`
}

// Update applies a patch.
func (s *Store) Update(id ID, p Patch) (Card, error) {
	c, err := s.Card(id)
	if err != nil {
		return Card{}, err
	}
	if p.Nickname != nil {
		c.Nickname = strings.TrimSpace(*p.Nickname)
	}
	if p.Product != nil {
		c.Product = strings.TrimSpace(*p.Product)
	}
	if p.Owner != nil {
		c.Owner = strings.TrimSpace(*p.Owner)
	}
	if p.OpenedOn != nil {
		c.OpenedOn = *p.OpenedOn
	}
	if p.AnnualFee != nil {
		c.AnnualFee = *p.AnnualFee
	}
	if p.ClosedOn != nil {
		c.ClosedOn = *p.ClosedOn
	}
	if p.DowngradeNote != nil {
		c.DowngradeNote = *p.DowngradeNote
	}
	if c.Nickname == "" || c.Owner == "" || c.AnnualFee < 0 {
		return Card{}, fmt.Errorf("%w: a card needs a nickname, an owner and a fee that is not negative", ErrInvalid)
	}
	_, clash, err := sqlite.One(s.st, `SELECT id FROM cards WHERE issuer_id = ? AND last4 = ? AND owner = ? AND id <> ?`,
		string(c.Issuer), c.Last4, c.Owner, string(id))
	if err != nil {
		return Card{}, err
	}
	if clash {
		return Card{}, fmt.Errorf("%w: %s already has a %s card ending %s", ErrConflict, c.Owner, c.Issuer, c.Last4)
	}
	err = s.st.Exec(`UPDATE cards SET nickname = ?, product = ?, owner = ?, opened_on = ?, annual_fee_cents = ?,
		closed_on = ?, downgrade_note = ? WHERE id = ?`,
		c.Nickname, c.Product, c.Owner, sqlite.Date(c.OpenedOn), int64(c.AnnualFee),
		sqlite.Date(c.ClosedOn), c.DowngradeNote, string(id))
	return c, err
}

// SetFeeRead stores what the statements say about a card's annual fee: the
// earliest day one posted, and the fee itself. The owner cannot type the
// first; Update never touches it.
func (s *Store) SetFeeRead(id ID, firstOn date.Date, fee money.Cents) error {
	if fee < 0 {
		return fmt.Errorf("%w: a fee is not negative", ErrInvalid)
	}
	if _, err := s.Card(id); err != nil {
		return err
	}
	return s.st.Exec(`UPDATE cards SET fee_first_on = ?, annual_fee_cents = ? WHERE id = ?`,
		sqlite.Date(firstOn), int64(fee), string(id))
}
