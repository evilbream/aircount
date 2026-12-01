package repository

import (
	"context"
	"fmt"
	"poltergeist/internal/domain"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	loadDevicesSQL string = `
	SELECT d.mac::text                AS mac,
       d.person_id,
       d.track_presence,
       coalesce(d.label, '')      AS label,
       coalesce(array_agg(host(di.ip)) FILTER (WHERE di.ip IS NOT NULL), '{}') AS ip,
       max(di.last_seen)          AS last_seen
FROM home.device d
LEFT JOIN home.device_ip di ON di.mac = d.mac
GROUP BY d.mac;
	`
	loadPersonSQL string = `select id, name, is_resident from home.person`
)

type deviceRow struct {
	Mac           string     `db:"mac"`
	PersonID      *int64     `db:"person_id"` // NULL = неизвестное устройство
	TrackPresence bool       `db:"track_presence"`
	Label         string     `db:"label"`
	IP            []string   `db:"ip"`
	LastSeen      *time.Time `db:"last_seen"` // NULL, если IP ни разу не видели
}

type personRow struct {
	Id         int    `db:"id"`
	Name       string `db:"name"`
	IsResident bool   `db:"is_resident"`
}

type PersonRepository struct {
	pool *pgxpool.Pool
}

func NewPersonRepository(pool *pgxpool.Pool) *PersonRepository {
	return &PersonRepository{pool: pool}
}

func (pr *PersonRepository) LoadDevices(ctx context.Context) ([]domain.PersonDevices, error) {
	rows, err := pr.pool.Query(ctx, loadDevicesSQL)
	if err != nil {
		return nil, fmt.Errorf("failed to load device: %w", err)
	}

	recs, err := pgx.CollectRows(rows, pgx.RowToStructByName[deviceRow])
	if err != nil {
		return nil, fmt.Errorf("load device: %w", err)
	}

	out := make([]domain.PersonDevices, 0, len(recs))
	for _, r := range recs {
		d := domain.PersonDevices{
			Mac:           domain.DeviceMac(r.Mac),
			Ip:            r.IP,
			Label:         r.Label,
			TrackPresence: r.TrackPresence,
		}
		if r.PersonID != nil {
			d.Person = int(*r.PersonID)
		}
		if r.LastSeen != nil {
			d.LastSeen = *r.LastSeen
		}
		out = append(out, d)
	}
	return out, nil
}

func (pr *PersonRepository) LoadPersons(ctx context.Context) ([]domain.Person, error) {
	rows, err := pr.pool.Query(ctx, loadPersonSQL)
	if err != nil {
		return nil, fmt.Errorf("failed to load device: %w", err)
	}

	recs, err := pgx.CollectRows(rows, pgx.RowToStructByName[personRow])
	if err != nil {
		return nil, fmt.Errorf("load device: %w", err)
	}

	out := make([]domain.Person, 0, len(recs))
	for _, r := range recs {
		d := domain.Person{
			Id:         r.Id,
			Name:       r.Name,
			IsResident: r.IsResident,
		}
		out = append(out, d)
	}
	return out, nil
}
