package presenceprocessor

import (
	"context"
	"net"
	"poltergeist/internal/domain"
	"time"

	"github.com/rs/zerolog/log"
)

type DevicePublisher interface {
	PublishDevicePresence(ctx context.Context, devices ...domain.DevicePresence) error
}

type DeviceConsumer interface {
	ConsumeSnapshot(ctx context.Context, handler func(ctx context.Context, presence *domain.RouterSnapshot) error) error
}

// A phone walking out the door drops from its usual -40…-50 dBm to -85…-89 for
// a poll or three, then the router forgets it. A device whose Wi-Fi falls asleep
// at home drops off at its usual level. Phones never went this low at home.
const (
	weakSignalDBm = -75
	leftConfirm   = 40 * time.Second // ~2 router polls without the device after a weak tail
)

type deviceState struct {
	last       domain.DevicePresence
	lastSeenAt time.Time
	lastDBm    int       // last non-zero signal; 0 = none yet
	weakSince  time.Time // first poll of the current drop to ≤ weakSignalDBm; zero = signal normal
}

// observeSignal tracks the drop that precedes leaving. A device that is weak
// from the start (a far-away board) never counts as dropping.
func (st *deviceState) observeSignal(dbm int, at time.Time) {
	switch {
	case dbm == 0: // the router sent no stats this poll (also wired clients)
		return
	case dbm > weakSignalDBm:
		st.weakSince = time.Time{}
	case st.weakSince.IsZero() && st.lastDBm != 0 && st.lastDBm > weakSignalDBm:
		st.weakSince = at
	}
	st.lastDBm = dbm
}

type DeviceService struct {
	publisher    DevicePublisher
	consumer     DeviceConsumer
	dormantAfter time.Duration // silent this long at its usual signal → dormant
	devices      map[string]*deviceState
}

func NewDeviceService(publisher DevicePublisher, consumer DeviceConsumer, dormantAfter time.Duration) *DeviceService {
	return &DeviceService{
		publisher:    publisher,
		consumer:     consumer,
		dormantAfter: dormantAfter,
		devices:      make(map[string]*deviceState),
	}
}

func (s *DeviceService) handleSnapshot(ctx context.Context, snap *domain.RouterSnapshot) error {
	now := snap.ObservedAt
	var changes []domain.DevicePresence
	seen := make(map[string]struct{}, len(snap.Clients))

	for _, c := range snap.Clients {
		seen[c.MAC] = struct{}{}
		st := s.devices[c.MAC]
		if st == nil || st.last.PresenceState != domain.PresenceOnline {
			changes = append(changes, onlineRecord(c, now))
		}
	}
	for mac, st := range s.devices {
		if _, ok := seen[mac]; ok || st.last.PresenceState != domain.PresenceOnline {
			continue
		}
		gone := now.Sub(st.lastSeenAt)
		switch {
		case !st.weakSince.IsZero() && gone >= leftConfirm:
			changes = append(changes, goneRecord(st, domain.PresenceOffline, st.weakSince, now))
		case st.weakSince.IsZero() && gone >= s.dormantAfter:
			changes = append(changes, goneRecord(st, domain.PresenceDormant, st.lastSeenAt, now))
		}
	}

	if err := s.publisher.PublishDevicePresence(ctx, changes...); err != nil {
		return err
	}
	if len(changes) > 0 {
		for _, c := range changes {
			log.Debug().Str("device", c.MAC).Str("online", string(c.PresenceState)).Msg("status changed")
		}
	}
	s.apply(snap, changes)
	return nil
}

func (s *DeviceService) RunDevice(ctx context.Context) error {
	return s.consumer.ConsumeSnapshot(ctx, s.handleSnapshot)
}

func onlineRecord(c domain.RouterClient, now time.Time) domain.DevicePresence {
	return domain.DevicePresence{
		MAC:           c.MAC,
		PresenceState: domain.PresenceOnline,
		ChangedAt:     onlineSince(c, now),
		LastSeenAt:    now,
		ObservedAt:    now,
		Name:          c.Name,
		Kind:          c.Kind,
		IP:            c.IP,
		Guest:         c.Guest,
		RandomMAC:     isRandomMAC(c.MAC),
	}
}

func onlineSince(c domain.RouterClient, now time.Time) time.Time {
	if !c.ConnectedAt.IsZero() && !c.ConnectedAt.After(now) {
		return c.ConnectedAt
	}
	return now
}

func isRandomMAC(mac string) bool {
	hw, err := net.ParseMAC(mac)
	return err == nil && len(hw) > 0 && hw[0]&0x02 != 0
}

func (s *DeviceService) apply(snap *domain.RouterSnapshot, changes []domain.DevicePresence) {
	for _, c := range snap.Clients {
		st := s.devices[c.MAC]
		if st == nil {
			st = &deviceState{}
			s.devices[c.MAC] = st
		}
		st.lastSeenAt = snap.ObservedAt
		st.observeSignal(c.SignalDBm, snap.ObservedAt)
	}
	for _, r := range changes {
		st := s.devices[r.MAC]
		if st == nil {
			st = &deviceState{lastSeenAt: r.LastSeenAt}
			s.devices[r.MAC] = st
		}
		st.last = r
		if r.PresenceState != domain.PresenceOnline {
			st.weakSince = time.Time{} // the next visit starts a fresh drop
		}
	}
}

// goneRecord marks a device that dropped off the router list. since is when it
// actually left (first weak poll) or, for dormant, when it was last seen.
func goneRecord(st *deviceState, state domain.PresenceState, since, now time.Time) domain.DevicePresence {
	r := st.last
	r.PresenceState = state
	r.ChangedAt = since
	r.LastSeenAt = st.lastSeenAt
	r.ObservedAt = now
	return r
}
