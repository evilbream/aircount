package domain

import "time"

type DeviceMac string

type PersonDevices struct {
	Person        int
	Mac           DeviceMac
	Ip            []string
	LastSeen      time.Time
	Label         string
	TrackPresence bool
}

type Person struct {
	Id         int
	Name       string
	IsResident bool
	Devices    map[DeviceMac]PersonDevices
}
