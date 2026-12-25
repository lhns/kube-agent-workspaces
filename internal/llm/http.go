// SPDX-License-Identifier: Apache-2.0

package llm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	timeout  = 10 * time.Second
	maxReply = 8 << 20
	pageSize = 100
)

// client calls LiteLLM's management routes with the master key. Its errors name only the
// route and status: LiteLLM's answers quote parts of keys.
type client struct {
	base, master string
	http         *http.Client
}

// New returns a client of the LiteLLM at base, such as http://litellm:4000.
func New(base, masterKey string) API {
	// No proxy from the environment: LiteLLM is inside the cluster.
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return &client{base: base, master: masterKey, http: &http.Client{Transport: t, Timeout: timeout}}
}

var errNotFound = errors.New("not found")

func (c *client) do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	u := c.base + path
	if query != nil {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return fmt.Errorf("LiteLLM %s: bad address", path)
	}
	req.Header.Set("Authorization", "Bearer "+c.master)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("LiteLLM is not reachable (%s)", path)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return errNotFound
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("LiteLLM answered %d to %s", res.StatusCode, path)
	case out == nil:
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxReply)).Decode(out); err != nil {
		return fmt.Errorf("LiteLLM answered %s with something else than expected", path)
	}
	return nil
}

// FiltersModelCalls sends a field no filter allows: only a LiteLLM that filters /v1/messages
// refuses it by name. No model is named, so nothing can be called either way.
func (c *client) FiltersModelCalls(ctx context.Context) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/messages", strings.NewReader(`{"kaw_probe":true}`))
	if err != nil {
		return false, errors.New("LiteLLM /v1/messages: bad address")
	}
	req.Header.Set("Authorization", "Bearer "+c.master)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return false, errors.New("LiteLLM is not reachable (/v1/messages)")
	}
	defer res.Body.Close()
	reply, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return false, errors.New("LiteLLM is not reachable (/v1/messages)")
	}
	// A gateway error says nothing about the filter.
	if res.StatusCode >= http.StatusBadGateway {
		return false, fmt.Errorf("LiteLLM answered %d to /v1/messages", res.StatusCode)
	}
	return res.StatusCode == http.StatusBadRequest && bytes.Contains(reply, []byte("kaw_probe")) &&
		bytes.Contains(reply, []byte("is not allowed in the request")), nil
}

// hash is how LiteLLM stores a key. Asking by it keeps the value out of URLs and logs.
func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

type userInfo struct {
	MaxBudget      *float64 `json:"max_budget"`
	BudgetDuration *string  `json:"budget_duration"`
	Spend          float64  `json:"spend"`
}

func (c *client) User(ctx context.Context, id string) (*User, error) {
	var r struct {
		UserInfo *userInfo `json:"user_info"`
	}
	err := c.do(ctx, http.MethodGet, "/user/info", url.Values{"user_id": {id}}, nil, &r)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil || r.UserInfo == nil {
		return nil, err
	}
	u := &User{Spend: r.UserInfo.Spend}
	if r.UserInfo.MaxBudget != nil {
		u.MaxBudget = *r.UserInfo.MaxBudget
	}
	if r.UserInfo.BudgetDuration != nil {
		u.BudgetDuration = *r.UserInfo.BudgetDuration
	}
	return u, nil
}

func (c *client) CreateUser(ctx context.Context, id string, u User) error {
	// Without auto_create_key LiteLLM makes a key of its own for every new user.
	return c.do(ctx, http.MethodPost, "/user/new", nil, map[string]any{
		"user_id": id, "max_budget": u.MaxBudget, "budget_duration": u.BudgetDuration,
		"user_role": "internal_user", "auto_create_key": false,
	}, nil)
}

func (c *client) UpdateUser(ctx context.Context, id string, u User) error {
	return c.do(ctx, http.MethodPost, "/user/update", nil, map[string]any{
		"user_id": id, "max_budget": u.MaxBudget, "budget_duration": u.BudgetDuration,
	}, nil)
}

type keyInfo struct {
	Token     string         `json:"token"`
	KeyAlias  string         `json:"key_alias"`
	UserID    string         `json:"user_id"`
	Models    []string       `json:"models"`
	Routes    []string       `json:"allowed_routes"`
	MaxBudget *float64       `json:"max_budget"`
	Spend     float64        `json:"spend"`
	Status    string         `json:"status"`
	Metadata  map[string]any `json:"metadata"`
}

func (i keyInfo) key(id string) Key {
	k := Key{ID: id, Alias: i.KeyAlias, UserID: i.UserID, Models: i.Models, Routes: i.Routes, Spend: i.Spend, Metadata: map[string]string{}}
	if i.MaxBudget != nil {
		k.MaxBudget = *i.MaxBudget
	}
	for name, v := range i.Metadata {
		if s, ok := v.(string); ok {
			k.Metadata[name] = s
		}
	}
	return k
}

func (c *client) Key(ctx context.Context, value string) (*Key, error) {
	var r struct {
		Info keyInfo `json:"info"`
	}
	err := c.do(ctx, http.MethodGet, "/key/info", url.Values{"key": {hash(value)}}, nil, &r)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	// A deleted key stays readable, with its spend.
	if err != nil || r.Info.Status == "deleted" {
		return nil, err
	}
	k := r.Info.key(hash(value))
	return &k, nil
}

func settings(k Key) map[string]any {
	return map[string]any{"user_id": k.UserID, "models": k.Models, "allowed_routes": k.Routes, "max_budget": k.MaxBudget}
}

func (c *client) CreateKey(ctx context.Context, value string, k Key) error {
	body := settings(k)
	body["key"], body["key_alias"], body["metadata"], body["spend"] = value, k.Alias, k.Metadata, k.Spend
	return c.do(ctx, http.MethodPost, "/key/generate", nil, body, nil)
}

func (c *client) UpdateKey(ctx context.Context, value string, k Key) error {
	body := settings(k)
	body["key"] = hash(value)
	return c.do(ctx, http.MethodPost, "/key/update", nil, body, nil)
}

func (c *client) Keys(ctx context.Context) ([]Key, error) {
	var out []Key
	for page := 1; ; page++ {
		var r struct {
			Keys       []keyInfo `json:"keys"`
			TotalPages int       `json:"total_pages"`
		}
		q := url.Values{"return_full_object": {"true"}, "page": {strconv.Itoa(page)}, "size": {strconv.Itoa(pageSize)}}
		if err := c.do(ctx, http.MethodGet, "/key/list", q, nil, &r); err != nil {
			return nil, err
		}
		for _, k := range r.Keys {
			out = append(out, k.key(k.Token))
		}
		if page >= r.TotalPages {
			return out, nil
		}
	}
}

func (c *client) DeleteKey(ctx context.Context, id string) error {
	err := c.do(ctx, http.MethodPost, "/key/delete", nil, map[string]any{"keys": []string{id}}, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}
