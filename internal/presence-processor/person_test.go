package presenceprocessor

import (
	"context"
	"poltergeist/internal/domain"
	"testing"
	"time"
)

const (
	phoneMAC = "8e:71:28:2c:00:13"
	watchMAC = "c6:74:60:32:19:2c"
)

type fakePersons struct{}

func (fakePersons) LoadPersons(context.Context) ([]domain.Person, error) {
	return []domain.Person{{Id: 1, Name: "A", IsResident: true}, {Id: 2, Name: "guest", IsResident: false}}, nil
}

func (fakePersons) LoadDevices(context.Context) ([]domain.PersonDevices, error) {
	return []domain.PersonDevices{
		{Person: 1, Mac: phoneMAC, TrackPresence: true},
		{Person: 1, Mac: watchMAC, TrackPresence: true},
		{Person: 2, Mac: "aa:aa:aa:aa:aa:aa", TrackPresence: true},
	}, nil
}

type recordingCH struct{ persons []domain.PersonState }

func (r *recordingCH) PublishDeviceState(context.Context, domain.DeviceState) error { return nil }
func (r *recordingCH) PublishPersonState(_ context.Context, s domain.PersonState) error {
	r.persons = append(r.persons, s)
	return nil
}

type personHarness struct {
	t     *testing.T
	a     *Alert
	ch    *recordingCH
	start time.Time
}

func newPersonHarness(t *testing.T) *personHarness {
	t.Helper()
	ch := &recordingCH{}
	a := NewAlert(nil, nil, ch, fakePersons{}, 5*time.Minute)
	if err := a.loadPersons(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &personHarness{t: t, a: a, ch: ch, start: time.Date(2026, 11, 25, 4, 0, 0, 0, time.UTC)}
}

func (h *personHarness) at(min float64) time.Time {
	return h.start.Add(time.Duration(min * float64(time.Minute)))
}

// device feeds a presence record that changed at minute changed (replayed, so no device rows).
func (h *personHarness) device(mac string, state domain.PresenceState, changed float64) {
	h.t.Helper()
	d := &domain.DevicePresence{MAC: mac, PresenceState: state, ChangedAt: h.at(changed), ObservedAt: h.at(changed)}
	if err := h.a.handleDevicePresence(context.Background(), d); err != nil {
		h.t.Fatal(err)
	}
}

// tick evaluates people at minute min and returns the verdict rows it produced.
func (h *personHarness) tick(min float64) []domain.PersonState {
	h.t.Helper()
	before := len(h.ch.persons)
	if err := h.a.publishPersons(context.Background(), h.at(min)); err != nil {
		h.t.Fatal(err)
	}
	return h.ch.persons[before:]
}

func wantRow(t *testing.T, rows []domain.PersonState, home bool, since time.Time, mac string) {
	t.Helper()
	if len(rows) != 1 {
		t.Fatalf("got %d rows, want 1: %+v", len(rows), rows)
	}
	r := rows[0]
	if r.PersonID != 1 || r.Home != home || !r.ChangedAt.Equal(since) || r.MAC != mac {
		t.Fatalf("row = %+v, want person 1 home=%v since=%v mac=%s", r, home, since, mac)
	}
}

func wantNone(t *testing.T, rows []domain.PersonState) {
	t.Helper()
	if len(rows) != 0 {
		t.Fatalf("want no rows, got %+v", rows)
	}
}

func TestPersonAwayAfterMinAway(t *testing.T) {
	h := newPersonHarness(t)
	h.device(phoneMAC, domain.PresenceOnline, 0)
	h.device(watchMAC, domain.PresenceOnline, 0)
	wantRow(t, h.tick(1), true, h.at(0), phoneMAC) // first evaluation reports once

	// 2026-11-25 09:19: phone leaves with a weak tail, the watch drops off at a normal level.
	h.device(phoneMAC, domain.PresenceOffline, 10)
	h.device(watchMAC, domain.PresenceDormant, 10.3)
	wantNone(t, h.tick(12))                           // still within minAway
	wantRow(t, h.tick(15), false, h.at(10), phoneMAC) // away since the weak tail
	wantNone(t, h.tick(30))                           // no repeats
	h.device(phoneMAC, domain.PresenceOnline, 139)    // back
	wantRow(t, h.tick(139.5), true, h.at(139), phoneMAC)
}

func TestShortTripNeverAlerts(t *testing.T) {
	h := newPersonHarness(t)
	h.device(phoneMAC, domain.PresenceOnline, 0)
	h.tick(1)

	h.device(phoneMAC, domain.PresenceOffline, 10)
	wantNone(t, h.tick(12))
	h.device(phoneMAC, domain.PresenceOnline, 13) // took the trash out
	wantNone(t, h.tick(15))
	wantNone(t, h.tick(30))
}

func TestWatchOnChargerDoesNotBringPersonHome(t *testing.T) {
	h := newPersonHarness(t)
	h.device(phoneMAC, domain.PresenceOnline, 0)
	h.device(watchMAC, domain.PresenceOnline, 0)
	h.tick(1)

	h.device(phoneMAC, domain.PresenceOffline, 10) // left without the watch
	wantRow(t, h.tick(16), false, h.at(10), phoneMAC)
	h.device(watchMAC, domain.PresenceDormant, 40) // watch asleep on its charger…
	h.device(watchMAC, domain.PresenceOnline, 90)  // …and wakes up: not a return
	wantNone(t, h.tick(91))
}

func TestTripWithOnlyTheWatch(t *testing.T) {
	h := newPersonHarness(t)
	h.device(phoneMAC, domain.PresenceOnline, 0)
	h.device(watchMAC, domain.PresenceOnline, 0)
	h.tick(1)

	// 2026-11-25 14:52: the watch leaves with a weak tail, the phone stays online at home.
	h.device(watchMAC, domain.PresenceOffline, 10)
	wantRow(t, h.tick(16), false, h.at(10), watchMAC)
	h.device(watchMAC, domain.PresenceOnline, 30)
	wantRow(t, h.tick(31), true, h.at(30), watchMAC)
}

func TestDormantPhoneKeepsPersonHome(t *testing.T) {
	h := newPersonHarness(t)
	h.device(phoneMAC, domain.PresenceOnline, 0)
	h.device(watchMAC, domain.PresenceOnline, 0)
	h.tick(1)

	h.device(phoneMAC, domain.PresenceDormant, 10) // night, Wi-Fi asleep
	h.device(watchMAC, domain.PresenceDormant, 20)
	wantNone(t, h.tick(600))
}

func TestNonResidentsAreIgnored(t *testing.T) {
	h := newPersonHarness(t)
	h.device("aa:aa:aa:aa:aa:aa", domain.PresenceOffline, 0)
	for _, r := range h.tick(30) {
		if r.PersonID == 2 {
			t.Fatalf("non-resident reported: %+v", r)
		}
	}
}
