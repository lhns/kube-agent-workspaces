// SPDX-License-Identifier: Apache-2.0

package accounts

// The sign-in service makes a subscription's token with the vendor's own command and hands it
// to the intake (ADR 0032, image/account-sign-in.js). Only the gateway may reach it, with the
// intake's token. It refuses with an Error, as the intake does.

// Paths of the sign-in service; all take a POST and answer a SignInState.
const (
	PathSignIn       = "/v1/sign-in"        // SignInRequest; ends the user's earlier one
	PathSignInState  = "/v1/sign-in/state"  // SignInRef
	PathSignInCode   = "/v1/sign-in/code"   // SignInCode
	PathSignInCancel = "/v1/sign-in/cancel" // SignInRef
)

// SignInProviders are those whose account can be signed in to.
var SignInProviders = []string{"claude", GitHub}

// SignInRequest starts a sign-in: Label for a new account (none for GitHub, whose login names
// it), Account for a new token of one.
type SignInRequest struct {
	User     string `json:"user"`
	Provider string `json:"provider"`
	Label    string `json:"label,omitempty"`
	Account  string `json:"account,omitempty"`
}

// SignInRef names a sign-in of the user's.
type SignInRef struct {
	User string `json:"user"`
	ID   string `json:"id"`
}

// SignInCode is what the user copied from the vendor's page.
type SignInCode struct {
	User string `json:"user"`
	ID   string `json:"id"`
	Code string `json:"code"`
}

// The states of a sign-in.
const (
	SignInStarting = "starting"
	SignInWaiting  = "waiting" // the link is there
	SignInChecking = "checking"
	SignInDone     = "done"
	SignInFailed   = "failed"
)

// SignInState is how far a sign-in is. It holds nothing the command printed but the link.
type SignInState struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Link  string `json:"link,omitempty"`
	// UserCode is what to type on GitHub's page; only while waiting.
	UserCode    string `json:"userCode,omitempty"`
	CodeRefused bool   `json:"codeRefused,omitempty"`
	Account     string `json:"account,omitempty"` // when done
	Message     string `json:"message,omitempty"` // when failed
}
