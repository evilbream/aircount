package presenceprocessor

import (
	"context"
	"poltergeist/internal/domain"
	"testing"
	"time"
)

type recordingPublisher struct{ got []domain.DevicePresence }

func (p *recordingPublisher) PublishDevicePresence(_ context.Context, d ...domain.DevicePresence) error {
	p.got = append(p.got, d...)
	return nil
}

const testMAC = "8e:71:28:2c:00:13"

// feed sends one snapshot per entry, 20s apart like the router poller.
// nil means the device is absent from the list; otherwise it is the signal in dBm.
func feed(t *testing.T, signals ...*int) []domain.DevicePresence {
	t.Helper()
	pub := &recordingPublisher{}
	s := NewDeviceService(pub, nil, 3*time.Minute)
	start := time.Date(2026, 11, 27, 3, 35, 0, 0, time.UTC)
	for i, dbm := range signals {
		snap := &domain.RouterSnapshot{ObservedAt: start.Add(time.Duration(i) * 20 * time.Second)}
		if dbm != nil {
			snap.Clients = []domain.RouterClient{{MAC: testMAC, SignalDBm: *dbm}}
		}
		if err := s.handleSnapshot(context.Background(), snap); err != nil {
			t.Fatal(err)
		}
	}
	return pub.got
}

func dbm(v int) *int { return &v }

func absent(n int) []*int { return make([]*int, n) }

func seq(parts ...[]*int) []*int {
	var out []*int
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func lastState(t *testing.T, got []domain.DevicePresence) domain.DevicePresence {
	t.Helper()
	if len(got) == 0 {
		t.Fatal("no records published")
	}
	return got[len(got)-1]
}

func TestDeviceLeavesAfterWeakTail(t *testing.T) {
	// Real departure on 2026-11-27: -46, -48, then -86 for three polls, then gone.
	got := feed(t, seq([]*int{dbm(-46), dbm(-48), dbm(-86), dbm(-86), dbm(-86)}, absent(2))...)

	r := lastState(t, got)
	if r.PresenceState != domain.PresenceOffline {
		t.Fatalf("state = %q, want offline", r.PresenceState)
	}
	weakAt := time.Date(2026, 11, 27, 3, 35, 40, 0, time.UTC) // third poll, first -86
	if !r.ChangedAt.Equal(weakAt) {
		t.Errorf("ChangedAt = %v, want first weak poll %v", r.ChangedAt, weakAt)
	}
}

func TestDeviceDormantAtUsualSignal(t *testing.T) {
	// Phone falls asleep at home: drops off at its usual level.
	got := feed(t, seq([]*int{dbm(-44), dbm(-45)}, absent(12))...)

	if r := lastState(t, got); r.PresenceState != domain.PresenceDormant {
		t.Fatalf("state = %q, want dormant", r.PresenceState)
	}
	for _, r := range got {
		if r.PresenceState == domain.PresenceOffline {
			t.Fatal("asleep device must never be reported as offline")
		}
	}
}

func TestZeroSignalKeepsWeakTail(t *testing.T) {
	// The router sometimes sends 0 (no stats) in the last poll before it drops the client.
	got := feed(t, seq([]*int{dbm(-49), dbm(-88), dbm(0)}, absent(2))...)

	if r := lastState(t, got); r.PresenceState != domain.PresenceOffline {
		t.Fatalf("state = %q, want offline", r.PresenceState)
	}
}

func TestAlwaysWeakDeviceIsNotLeaving(t *testing.T) {
	// A far-away board sits at -88 all the time: no drop, so dormant, not offline.
	got := feed(t, seq([]*int{dbm(-88), dbm(-89), dbm(-88)}, absent(12))...)

	if r := lastState(t, got); r.PresenceState != domain.PresenceDormant {
		t.Fatalf("state = %q, want dormant", r.PresenceState)
	}
}

func TestRecoveredSignalCancelsWeakTail(t *testing.T) {
	// Briefly weak (stairwell), back to normal, then asleep at home.
	got := feed(t, seq([]*int{dbm(-45), dbm(-86), dbm(-47)}, absent(12))...)

	if r := lastState(t, got); r.PresenceState != domain.PresenceDormant {
		t.Fatalf("state = %q, want dormant", r.PresenceState)
	}
}

func TestReturnAfterLeavingIsOnline(t *testing.T) {
	got := feed(t, seq([]*int{dbm(-45), dbm(-87)}, absent(3), []*int{dbm(-68), dbm(-46)})...)

	want := []domain.PresenceState{domain.PresenceOnline, domain.PresenceOffline, domain.PresenceOnline}
	if len(got) != len(want) {
		t.Fatalf("got %d records, want %d: %+v", len(got), len(want), got)
	}
	for i, r := range got {
		if r.PresenceState != want[i] {
			t.Errorf("record %d: state = %q, want %q", i, r.PresenceState, want[i])
		}
	}
}
