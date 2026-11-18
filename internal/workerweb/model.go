// Package workerweb presents bounded, read-only projections of worker evidence.
// Collection belongs to the existing domain readers; HTTP cannot invoke work.
package workerweb

import "time"

type Snapshot struct {
	Version        int        `json:"version"`
	Name           string     `json:"name"`
	Host           string     `json:"host"`
	CollectedAt    time.Time  `json:"collected_at"`
	RefreshSeconds int        `json:"refresh_seconds"`
	Error          string     `json:"error,omitempty"`
	Workers        []Worker   `json:"workers"`
	Servers        []Server   `json:"servers"`
	Incidents      []Incident `json:"incidents"`
	Backups        []Backup   `json:"backups"`
	Delivery       []Delivery `json:"delivery"`
	Notes          []string   `json:"notes"`
}
type Worker struct {
	Name       string    `json:"name"`
	Condition  string    `json:"condition"`
	State      string    `json:"state"`
	Service    string    `json:"service"`
	ObservedAt time.Time `json:"observed_at"`
	ValidUntil time.Time `json:"valid_until"`
	Detail     string    `json:"detail"`
	Next       string    `json:"next"`
	Pending    *int      `json:"pending,omitempty"`
}
type Point struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
}
type Server struct {
	Name       string    `json:"name"`
	Condition  string    `json:"condition"`
	ObservedAt time.Time `json:"observed_at"`
	ValidUntil time.Time `json:"valid_until"`
	CPU        *float64  `json:"cpu,omitempty"`
	Memory     *float64  `json:"memory,omitempty"`
	Disk       *float64  `json:"disk,omitempty"`
	Uptime     *float64  `json:"uptime,omitempty"`
	History    []Point   `json:"history"`
}
type Incident struct {
	Subject    string    `json:"subject"`
	Condition  string    `json:"condition"`
	Reason     string    `json:"reason"`
	ObservedAt time.Time `json:"observed_at"`
	ValidUntil time.Time `json:"valid_until"`
}
type Backup struct {
	Server      string    `json:"server"`
	Application string    `json:"application"`
	LastSuccess time.Time `json:"last_success"`
	ValidUntil  time.Time `json:"valid_until"`
	Condition   string    `json:"condition"`
}
type Delivery struct {
	Producer string    `json:"producer"`
	Provider string    `json:"provider"`
	State    string    `json:"state"`
	At       time.Time `json:"at"`
}
