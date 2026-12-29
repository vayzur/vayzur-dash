package main

import (
	"strconv"
	"strings"
	"time"
)

type Peer struct {
	ID        string    `json:"peer_id"`
	Pubkey    string    `json:"pubkey"`
	Privkey   string    `json:"privkey"`
	AllowedIP string    `json:"allowed_ip"`
	Send      uint64    `json:"send"`   // bytes the user uploaded
	Recv      uint64    `json:"recv"`   // bytes the user downloaded
	Total     uint64    `json:"total"`  // send + recv, set by control plane
	Max       uint64    `json:"max"`    // 0 = unlimited
	Expire    int64     `json:"expire"` // unix seconds, 0 = never
	CreatedAt time.Time `json:"created_at"`
}

// Size is a byte count in MB or GB. Number and unit stay apart, so the template styles each one.
type Size struct {
	Value string
	Unit  string
}

// newSize uses decimal units, like vayctl --max. Under 1 GB it is whole MB, from 1 GB it is GB.
func newSize(b uint64) Size {
	if b < 1_000_000_000 {
		return Size{strconv.FormatUint(b/1_000_000, 10), "MB"}
	}
	gb := strconv.FormatFloat(float64(b)/1e9, 'f', 1, 64)
	return Size{strings.TrimSuffix(gb, ".0"), "GB"}
}

// The methods below are used by the usage template.

func (p *Peer) TotalSize() Size { return newSize(p.Total) }
func (p *Peer) SendSize() Size  { return newSize(p.Send) }
func (p *Peer) RecvSize() Size  { return newSize(p.Recv) }
func (p *Peer) MaxSize() Size   { return newSize(p.Max) }

// Full is true when the quota is used up. Max 0 means unlimited, so it is never full.
func (p *Peer) Full() bool {
	return p.Max > 0 && p.Total >= p.Max
}

// Expired is true when the expire time passed. Expire 0 means never.
func (p *Peer) Expired() bool {
	return p.Expire > 0 && p.Expire <= time.Now().Unix()
}

// Blocked is true when the peer cannot connect anymore.
func (p *Peer) Blocked() bool {
	return p.Full() || p.Expired()
}

// Percent is the used part of the quota, 0 to 100.
func (p *Peer) Percent() int {
	if p.Max == 0 {
		return 0
	}
	if p.Total >= p.Max {
		return 100
	}
	return int(float64(p.Total) / float64(p.Max) * 100)
}

// Days is the days left, rounded up, so the last day shows "1 day" and not "0 days".
func (p *Peer) Days() int {
	left := p.Expire - time.Now().Unix()
	if left <= 0 {
		return 0
	}
	return int((left + 86399) / 86400)
}

type Node struct {
	Name      string    `json:"name"`
	Pubkey    string    `json:"pubkey"`
	Endpoint  string    `json:"endpoint"`
	Region    string    `json:"region"`
	MTU       int       `json:"mtu"`
	CreatedAt time.Time `json:"created_at"`
}

// FlagURL is used by the index template. Region comes upper case.
func (n *Node) FlagURL() string {
	return "https://cdn.jsdelivr.net/npm/circle-flags@1.0.4/flags/" + strings.ToLower(n.Region) + ".svg"
}

// User keeps the cached peer fields. They are empty when the user has no peer.
type User struct {
	ID        int64
	PeerID    string
	Privkey   string
	AllowedIP string
}