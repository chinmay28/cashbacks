package offer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/chinmay28/cashbacks/internal/card"
	"github.com/chinmay28/cashbacks/internal/date"
	"github.com/chinmay28/cashbacks/internal/merchant"
)

// canonical writes a reward's terms in one fixed form, for hashing.
func (r Reward) canonical() string {
	return fmt.Sprintf("%s|%d|%d|%d|%s|%d|%d|%d",
		r.Kind, r.Rate, r.Amount, r.Points, strings.ToLower(strings.TrimSpace(r.Program)),
		r.MinSpend, r.MaxReward, r.MaxPoints)
}

func hash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:16])
}

// Fingerprint identifies an offer on one card. When the issuer's page gives
// the offer an id it is "ref:<id>". Otherwise it is "fp:" and a hash of the
// normalised merchant name, the reward terms and the expiry date, so an offer
// whose terms or expiry change becomes a new offer.
func Fingerprint(issuerRef, merchantName string, r Reward, expires date.Date) string {
	if ref := strings.TrimSpace(issuerRef); ref != "" {
		return "ref:" + ref
	}
	return "fp:" + hash(merchant.Normalize(merchantName), r.canonical(), expires.String())
}

// GroupKey is equal for the same offer on different cards of one issuer: a
// hash of the issuer, the normalised merchant name, the reward terms and the
// expiry date. The one-card rule works on group keys.
func GroupKey(issuer card.IssuerID, merchantName string, r Reward, expires date.Date) string {
	return hash(string(issuer), merchant.Normalize(merchantName), r.canonical(), expires.String())
}
