package advise

import (
	"fmt"
	"math"

	"github.com/chinmay28/cashbacks/internal/ids"
	"github.com/chinmay28/cashbacks/internal/merchant"
	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Place is where a merchant is, for the best-card notice on arrival (A6).
// Coordinates are degrees times one million.
type Place struct {
	ID       string      `json:"id"`
	Merchant merchant.ID `json:"merchant"`
	Label    string      `json:"label"`
	LatE6    int64       `json:"lat_e6"`
	LonE6    int64       `json:"lon_e6"`
	RadiusM  int64       `json:"radius_m"`
}

// Places returns every saved place.
func (s *Store) Places() ([]Place, error) {
	rows, err := s.db.Query(`SELECT * FROM places ORDER BY id`)
	out := make([]Place, len(rows))
	for i, r := range rows {
		out[i] = Place{ID: r.Str("id"), Merchant: merchant.ID(r.Str("merchant_id")), Label: r.Str("label"),
			LatE6: r.Int("lat_e6"), LonE6: r.Int("lon_e6"), RadiusM: r.Int("radius_m")}
	}
	return out, err
}

// AddPlace saves a place. A radius of zero becomes 150 metres.
func (s *Store) AddPlace(p Place) (Place, error) {
	if p.RadiusM == 0 {
		p.RadiusM = 150
	}
	if p.LatE6 < -90e6 || p.LatE6 > 90e6 || p.LonE6 < -180e6 || p.LonE6 > 180e6 || p.RadiusM < 0 {
		return p, fmt.Errorf("%w: the coordinates are out of range", ErrInvalid)
	}
	if _, ok, err := sqlite.One(s.db, `SELECT id FROM merchants WHERE id = ?`, string(p.Merchant)); err != nil || !ok {
		if err == nil {
			err = fmt.Errorf("%w: merchant %q", ErrNotFound, p.Merchant)
		}
		return p, err
	}
	p.ID = ids.New()
	return p, s.db.Exec(`INSERT INTO places (id, merchant_id, label, lat_e6, lon_e6, radius_m) VALUES (?, ?, ?, ?, ?, ?)`,
		p.ID, string(p.Merchant), p.Label, p.LatE6, p.LonE6, p.RadiusM)
}

// DeletePlace removes a place.
func (s *Store) DeletePlace(id string) error { return s.db.Exec(`DELETE FROM places WHERE id = ?`, id) }

// Metres returns the distance between two points on the ground, by the
// haversine formula.
func Metres(latE6a, lonE6a, latE6b, lonE6b int64) float64 {
	const earth = 6371000.0
	rad := func(e6 int64) float64 { return float64(e6) / 1e6 * math.Pi / 180 }
	dLat, dLon := rad(latE6b-latE6a), rad(lonE6b-lonE6a)
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(rad(latE6a))*math.Cos(rad(latE6b))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earth * math.Asin(math.Min(1, math.Sqrt(h)))
}

// Nearest returns the saved place whose radius holds a point, the closest
// one when several do.
func (s *Store) Nearest(latE6, lonE6 int64) (Place, bool, error) {
	all, err := s.Places()
	if err != nil {
		return Place{}, false, err
	}
	best, found, bestDist := Place{}, false, 0.0
	for _, p := range all {
		d := Metres(latE6, lonE6, p.LatE6, p.LonE6)
		if d <= float64(p.RadiusM) && (!found || d < bestDist) {
			best, found, bestDist = p, true, d
		}
	}
	return best, found, nil
}
