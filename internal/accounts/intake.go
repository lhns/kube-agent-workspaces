// SPDX-License-Identifier: Apache-2.0

package accounts

// The controller's intake is how a secret gets from the gateway to the controller without the
// gateway having rights on Secrets. Only the gateway may reach it (network rules) and every
// request carries the chart's token.

// Paths of the intake.
const (
	PathCreate = "/v1/accounts"      // POST CreateRequest, answers CreateResponse
	PathKey    = "/v1/accounts/key"  // POST KeyRequest
	PathTest   = "/v1/accounts/test" // POST TestRequest, answers TestResponse
	// PathGitCheck looks at a typed repository, which only the controller does (ADR 0035).
	PathGitCheck = "/v1/git/check" // POST GitCheckRequest, answers GitCheckResponse
)

// GitCheckRequest names a repository by its https address.
type GitCheckRequest struct {
	URL string `json:"url"`
}

// The states of a typed address. They say no more, so that nothing can be looked around with.
const (
	GitOpen        = "open"        // readable without a login
	GitLogin       = "login"       // private, or not there: servers don't say which
	GitPrivate     = "private"     // the name leads to a private address that isn't listed
	GitMoved       = "moved"       // redirects to another server
	GitUnreachable = "unreachable" // no answer, or anything else
)

// GitCheckResponse is the result of a look.
type GitCheckResponse struct {
	Host  string `json:"host"`
	State string `json:"state"`
	// To is the other server's name, with GitMoved.
	To string `json:"to,omitempty"`
}

// CreateRequest makes an account. User is the name of the User object.
type CreateRequest struct {
	User      string   `json:"user"`
	Provider  string   `json:"provider"`
	Label     string   `json:"label"`
	Key       string   `json:"key"`
	Models    []string `json:"models"`
	Harnesses []string `json:"harnesses"`
}

// CreateResponse names the new Account.
type CreateResponse struct {
	ID string `json:"id"`
}

// KeyRequest replaces an account's secret.
type KeyRequest struct {
	User    string `json:"user"`
	Account string `json:"account"`
	Key     string `json:"key"`
}

// TestRequest sends one tiny call: with the key given, or with that of the account.
type TestRequest struct {
	User     string `json:"user"`
	Account  string `json:"account,omitempty"`
	Provider string `json:"provider,omitempty"`
	Key      string `json:"key,omitempty"`
	Model    string `json:"model,omitempty"`
}

// The results of a test. LiteLLM's own words are never passed on: they can quote the key.
const (
	TestOK           = "ok"
	TestRefused      = "refused"
	TestUnreachable  = "unreachable"
	TestUnknownModel = "unknown_model"
	TestFailed       = "failed"
)

// TestResponse is the result of a test.
type TestResponse struct {
	Result string `json:"result"`
}

// Error is the intake's answer to a request it does not carry out; the message is for the user.
type Error struct {
	Code    string `json:"code"` // as in the user API
	Message string `json:"message"`
}
