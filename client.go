package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

var (
	ErrNotFound = errors.New("resource not found")
)

type Client struct {
	address    string
	token      string
	httpClient *http.Client
}

func NewClient(address, token string, timeout time.Duration) *Client {
	return &Client{
		address:    address,
		token:      token,
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (c *Client) Do(ctx context.Context, method, path string, body any, out any) error {
	var bodyReader io.Reader
	if body != nil {
		requestBody, err := json.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewBuffer(requestBody)
	}

	url := fmt.Sprintf("%s%s", c.address, path)
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", c.token)
	req.Header.Set("User-Agent", "vayzur-dash/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}

	return nil
}

func (c *Client) GetNodes(ctx context.Context) ([]*Node, error) {
	nodes := []*Node{}
	if err := c.Do(ctx, http.MethodGet, "/nodes", nil, &nodes); err != nil {
		return nil, err
	}
	return nodes, nil
}

func (c *Client) GetNode(ctx context.Context, name string) (*Node, error) {
	path := fmt.Sprintf("/nodes/%s", name)
	node := &Node{}
	if err := c.Do(ctx, http.MethodGet, path, nil, node); err != nil {
		return nil, err
	}
	return node, nil
}

func (c *Client) CreateNode(ctx context.Context, node *Node) (*Node, error) {
	created := &Node{}
	if err := c.Do(ctx, http.MethodPost, "/nodes", node, created); err != nil {
		return nil, err
	}
	return created, nil
}

func (c *Client) DeleteNode(ctx context.Context, name string) error {
	return c.Do(ctx, http.MethodDelete, fmt.Sprintf("/nodes/%s", name), nil, nil)
}

func (c *Client) GetPeers(ctx context.Context) ([]*Peer, error) {
	peers := []*Peer{}
	if err := c.Do(ctx, http.MethodGet, "/peers", nil, &peers); err != nil {
		return nil, err
	}
	return peers, nil
}

func (c *Client) GetPeer(ctx context.Context, peerID string) (*Peer, error) {
	path := fmt.Sprintf("/peers/%s", peerID)
	peer := &Peer{}
	if err := c.Do(ctx, http.MethodGet, path, nil, peer); err != nil {
		return nil, err
	}
	return peer, nil
}

func (c *Client) CreatePeer(ctx context.Context, peer *Peer) (*Peer, error) {
	created := &Peer{}
	if err := c.Do(ctx, http.MethodPost, "/peers", peer, created); err != nil {
		return nil, err
	}
	return created, nil
}

func (c *Client) DeletePeer(ctx context.Context, peerID string) error {
	return c.Do(ctx, http.MethodDelete, fmt.Sprintf("/peers/%s", peerID), nil, nil)
}
