package presenceprocessor

import (
	"context"
	"poltergeist/internal/domain"
	"time"

	"github.com/rs/zerolog/log"
)

const (
	personTick   = 15 * time.Second
	personReload = 5 * time.Minute
)

type deviceTrack struct {
	state      domain.PresenceState
	departedAt time.Time
	arrivedAt  time.Time
}

func (t *deviceTrack) observe(d *domain.DevicePresence) {
	switch d.PresenceState {
	case domain.PresenceOffline:
		t.departedAt = d.ChangedAt
	case domain.PresenceOnline:
		if t.state == domain.PresenceUnspecified || t.state == domain.PresenceOffline {
			t.arrivedAt = d.ChangedAt
		}
	}
	t.state = d.PresenceState
}

type verdict struct {
	home  bool
	since time.Time
	mac   string
}

func personVerdict(p domain.Person, tracks map[string]*deviceTrack, now time.Time, minAway time.Duration) verdict {
	left, back := verdict{home: false}, verdict{home: true}
	for mac := range p.Devices {
		t := tracks[string(mac)]
		if t == nil {
			continue
		}
		if t.departedAt.After(left.since) {
			left.since, left.mac = t.departedAt, string(mac)
		}
		if t.arrivedAt.After(back.since) {
			back.since, back.mac = t.arrivedAt, string(mac)
		}
	}
	if left.since.After(back.since) && now.Sub(left.since) >= minAway {
		return left
	}
	return back
}

func (a *Alert) personsLocked(now time.Time) []domain.PersonState {
	var rows []domain.PersonState
	for id, p := range a.persons {
		v := personVerdict(p, a.tracks, now, a.minAway)
		if prev, ok := a.verdicts[id]; ok && prev == v.home {
			continue
		}
		a.verdicts[id] = v.home
		since := v.since
		if since.IsZero() {
			since = now
		}
		rows = append(rows, domain.PersonState{
			PersonID: id, Name: p.Name, ObservedAt: now,
			Home: v.home, ChangedAt: since, MAC: v.mac,
		})
		log.Info().Str("person", p.Name).Bool("home", v.home).Time("since", since).Str("device", v.mac).Msg("person state changed")
	}
	return rows
}

func (a *Alert) loadPersons(ctx context.Context) error {
	persons, err := a.personStorage.LoadPersons(ctx)
	if err != nil {
		return err
	}
	devices, err := a.personStorage.LoadDevices(ctx)
	if err != nil {
		return err
	}

	byID := make(map[int]domain.Person, len(persons))
	for _, p := range persons {
		if p.IsResident {
			p.Devices = make(map[domain.DeviceMac]domain.PersonDevices)
			byID[p.Id] = p
		}
	}
	for _, d := range devices {
		if p, ok := byID[d.Person]; ok && d.TrackPresence {
			p.Devices[d.Mac] = d
		}
	}

	a.mu.Lock()
	a.persons = byID
	for id := range a.verdicts {
		if _, ok := byID[id]; !ok {
			delete(a.verdicts, id)
		}
	}
	a.mu.Unlock()
	log.Info().Int("residents", len(byID)).Msg("loaded residents")
	return nil
}

// runPersons reloads residents and turns device events into person rows.
// Postgres being down only pauses person rows; device rows keep flowing.
func (a *Alert) runPersons(ctx context.Context) error {
	if err := a.loadPersons(ctx); err != nil {
		log.Error().Err(err).Msg("failed to load residents, will retry")
	}
	tick := time.NewTicker(personTick)
	defer tick.Stop()
	reload := time.NewTicker(personReload)
	defer reload.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-reload.C:
			if err := a.loadPersons(ctx); err != nil {
				log.Error().Err(err).Msg("failed to reload residents")
			}
		case now := <-tick.C:
			if err := a.publishPersons(ctx, now); err != nil {
				return err
			}
		}
	}
}

func (a *Alert) publishPersons(ctx context.Context, now time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.personsLocked(now) {
		if err := a.chPublisher.PublishPersonState(ctx, r); err != nil {
			return err
		}
	}
	return nil
}
