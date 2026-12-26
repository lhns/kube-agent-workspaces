// SPDX-License-Identifier: Apache-2.0

package accounts

// Git accounts (ADR 0035). Their kinds are not in Providers, which are vendors of models.

import (
	"errors"
	"regexp"
	"strings"
)

// The kinds of a Git account. The kind says how to check, search and name.
const (
	GitHub = "github"
	// Forgejo, and Gitea, recognised by its API.
	Forgejo = "forgejo"
	// PlainGit is any other server: clone and push with user name and token. It is also what is
	// asked for where the server isn't GitHub; the controller finds out whether it is Forgejo.
	PlainGit = "git"

	// GitHubServer is the address of every account of kind GitHub.
	GitHubServer = "https://github.com"
)

// IsGit reports whether an Account of this provider is one of a Git server.
func IsGit(provider string) bool {
	return provider == GitHub || provider == Forgejo || provider == PlainGit
}

var (
	gitHubToken = regexp.MustCompile(`^(gho_|ghp_|github_pat_)[A-Za-z0-9_]+$`)
	// One word of printable ASCII: a line break would break every request.
	gitToken = regexp.MustCompile(`^[\x21-\x7e]{8,512}$`)
	// What HTTP's Basic login can carry.
	gitUsername = regexp.MustCompile(`^[\x21-\x39\x3b-\x7e]{1,64}$`)
)

// CheckGitToken checks the token of a Git account of this kind. The messages never repeat it.
func CheckGitToken(provider, token string) error {
	switch {
	case provider == GitHub && (!gitHubToken.MatchString(token) || len(token) > 512):
		return errors.New("that is not a GitHub token: it starts with github_pat_ or ghp_")
	case !gitToken.MatchString(token):
		return errors.New("that is not an access token")
	}
	return nil
}

// CheckGitUsername checks the user name of an account of a plain Git server.
func CheckGitUsername(name string) error {
	if !gitUsername.MatchString(name) || strings.TrimSpace(name) != name {
		return errors.New("that is not a user name: one word, without a colon")
	}
	return nil
}
