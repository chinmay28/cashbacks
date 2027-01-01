package settings

import (
	"errors"
	"reflect"
	"testing"

	"github.com/chinmay28/cashbacks/internal/testdb"
)

func TestLoadSave(t *testing.T) {
	db := testdb.New(t)
	got, err := Load(db)
	if err != nil || !reflect.DeepEqual(got, Defaults()) {
		t.Fatalf("Load on an empty table = %+v, %v; want the defaults", got, err)
	}
	want := Defaults()
	want.FloorCents = 2500
	want.LeadDays = []int{14, 3, 1}
	want.QueueAllAdded = true
	want.FeeTexts = []string{"yearly charge"}
	if err := Save(db, want); err != nil {
		t.Fatal(err)
	}
	got, err = Load(db)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v, %v; want %+v", got, err, want)
	}
	// A key saved by an older version is kept; a field it lacks has its default.
	db.Exec(`DELETE FROM settings WHERE key = 'fee_notice_days'`)
	got, _ = Load(db)
	if got.FeeNoticeDays != Defaults().FeeNoticeDays || got.FloorCents != 2500 {
		t.Errorf("after dropping one key: %+v", got)
	}
}

func TestValidate(t *testing.T) {
	bad := []func(*Settings){
		func(s *Settings) { s.FloorCents = -1 },
		func(s *Settings) { s.LeadDays = nil },
		func(s *Settings) { s.LeadDays = []int{7, 0} },
		func(s *Settings) { s.DigestHour = 24 },
		func(s *Settings) { s.DigestDay = 7 },
		func(s *Settings) { s.SweepWindowHours = 0 },
		func(s *Settings) { s.Owner = "" },
		func(s *Settings) { s.FeeTexts = []string{"annual fee", " "} },
	}
	for i, mutate := range bad {
		s := Defaults()
		mutate(&s)
		if err := s.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d: err = %v, want ErrInvalid", i, err)
		}
		if err := Save(testdb.New(t), s); err == nil {
			t.Errorf("case %d: Save stored invalid settings", i)
		}
	}
}
