// SPDX-License-Identifier: Apache-2.0

// Package llm talks to the LiteLLM proxy that holds the provider keys and counts the costs.
package llm

import (
	"context"
	"strconv"
	"strings"
)

// User is a LiteLLM user: the limit across all of one person's keys.
type User struct {
	// MaxBudget 0 is no limit: LiteLLM reads a budget of 0 as nothing may be spent.
	MaxBudget float64
	// BudgetDuration is how often the spend starts over, such as "30d".
	BudgetDuration string
	// Spend is what LiteLLM counted since the budget last started over. It is only read.
	Spend float64
}

// Key is a virtual key without its value.
type Key struct {
	// ID is what the key is listed and deleted by: the hash of its value.
	ID     string
	Alias  string
	UserID string
	Models []string
	Routes []string
	// Aliases are names the key may use for its models.
	Aliases map[string]string
	// MaxBudget 0 is no limit.
	MaxBudget float64
	Spend     float64
	Metadata  map[string]string
}

// Deployment is a model the controller added to the running LiteLLM. Its key is sent and never
// read back.
type Deployment struct {
	ID string
	// Name is what keys may call.
	Name string
	// Info is what the controller recorded with it.
	Info map[string]string
	// Model, APIBase and APIKey are only written.
	Model, APIBase, APIKey string
	// Price, only written, is for a model that LiteLLM knows none for.
	Price *Price
	// Free sets the price to 0: LiteLLM refuses a model without a known price.
	Free bool
	// Priced, only read: LiteLLM knows a price for it.
	Priced bool
}

// Price is in dollars per million tokens. CacheWrite keeps for 5 minutes, CacheWriteHour for
// an hour. WebSearch is per thousand searches at the vendor.
type Price struct {
	Input, Output, CacheWrite, CacheWriteHour, CacheRead, WebSearch float64
}

// API is what the controller needs of LiteLLM. User and Key return nil if there is none.
type API interface {
	User(ctx context.Context, id string) (*User, error)
	CreateUser(ctx context.Context, id string, u User) error
	UpdateUser(ctx context.Context, id string, u User) error
	// DeleteUser removes the user and its keys; one that is gone is no error.
	DeleteUser(ctx context.Context, id string) error

	Key(ctx context.Context, value string) (*Key, error)
	// CreateKey registers a value, with k.Spend already spent.
	CreateKey(ctx context.Context, value string, k Key) error
	// UpdateKey sets the user, models, aliases, routes and budget.
	UpdateKey(ctx context.Context, value string, k Key) error
	Keys(ctx context.Context) ([]Key, error)
	DeleteKey(ctx context.Context, id string) error

	// Deployments are those added to the running LiteLLM, not those of its file.
	Deployments(ctx context.Context) ([]Deployment, error)
	CreateDeployment(ctx context.Context, d Deployment) error
	DeleteDeployment(ctx context.Context, id string) error
	// TestDeployment makes one tiny call with d, which is not stored, and returns LiteLLM's
	// error, or "". The text can quote a key: classify it, never show it.
	TestDeployment(ctx context.Context, d Deployment) (string, error)

	// FiltersModelCalls reports whether the LiteLLM that answers checks /v1/messages and
	// /v1/responses (the chart's kaw_filter.py).
	FiltersModelCalls(ctx context.Context) (bool, error)
}

// Dollars formats an amount the way budgets are written: at most six decimals.
func Dollars(v float64) string {
	s := strconv.FormatFloat(v, 'f', 6, 64)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
