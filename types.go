package main

import (
	"strings"
	"time"
)

type Peer struct {
	ID        string    `json:"peer_id"`
	Pubkey    string    `json:"pubkey"`
	Privkey   string    `json:"privkey"`
	AllowedIP string    `json:"allowed_ip"`
	CreatedAt time.Time `json:"created_at"`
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
