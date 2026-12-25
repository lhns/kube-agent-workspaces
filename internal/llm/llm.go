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
	MaxBudget float64
	// BudgetDuration is how often the spend starts over, such as "30d".
	BudgetDuration string
	// Spend is what LiteLLM counted since the budget last started over. It is only read.
	Spend float64
}

// Key is a virtual key without its value.
type Key struct {
	// ID is what the key is listed and deleted by: the hash of its value.
	ID        string
	Alias     string
	UserID    string
	Models    []string
	Routes    []string
	MaxBudget float64
	Spend     float64
	Metadata  map[string]string
}

// API is what the controller needs of LiteLLM. User and Key return nil if there is none.
type API interface {
	User(ctx context.Context, id string) (*User, error)
	CreateUser(ctx context.Context, id string, u User) error
	UpdateUser(ctx context.Context, id string, u User) error

	Key(ctx context.Context, value string) (*Key, error)
	// CreateKey registers a value, with k.Spend already spent.
	CreateKey(ctx context.Context, value string, k Key) error
	// UpdateKey sets the user, models, routes and budget.
	UpdateKey(ctx context.Context, value string, k Key) error
	Keys(ctx context.Context) ([]Key, error)
	DeleteKey(ctx context.Context, id string) error

	// FiltersModelCalls reports whether the LiteLLM that answers checks /v1/messages and
	// /v1/responses (the chart's kaw_filter.py).
	FiltersModelCalls(ctx context.Context) (bool, error)
}

// Dollars formats an amount the way budgets are written: at most six decimals.
func Dollars(v float64) string {
	s := strconv.FormatFloat(v, 'f', 6, 64)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
