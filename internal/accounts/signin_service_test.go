// SPDX-License-Identifier: Apache-2.0

package accounts_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lhns/kube-agent-workspaces/internal/accounts"
)

// The service of image/account-sign-in.js, run with a stand-in for claude. Needs node and
// util-linux's script, so it runs on Linux only.

const serviceToken = "the-accounts-token"

var longToken = "sk-ant-oat01-" + strings.Repeat("A", 40)

// standIn prints what `claude setup-token` does, as recorded. It ignores a hangup, so that the
// service has to end it itself. Usage: standin.sh <directory to record in> <mode>
const standIn = `#!/bin/sh
trap '' HUP
echo run >>"$1/runs"
env >"$1/env"
link='https://claude.ai/oauth/authorize?ABC'
[ "$2" = otherhost ] && link='https://claude.ai.evil.example/oauth/authorize?ABC'
show() {
  printf '\033]8;id=1qmyjp1;%s\007%s\033]8;;\007\r\r\n\r\r\n\033[2GPaste\033[8Gcode\033[13Ghere\033[18Gif\033[21Gprompted\r\r\n\033[2G>\033[4G\033[7m \033[27m' "$link" "$link"
}
show
while IFS= read -r code; do
  case $code in
    good*) printf '\r\r\nYour token:\033[14Gsk-ant-oat01-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\r\r\nStore it.'; sleep 600 ;;
    split*) printf '\r\r\nsk-ant-oat01-AAAAAAAAAAAAAAAAAAAA'; sleep 0.7; printf 'AAAAAAAAAAAAAAAAAAAA\r\r\n'; sleep 600 ;;
    last*) printf '\r\r\nsk-ant-oat01-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'; exit 0 ;;
    wrong*)
      printf "\342\234\230\033[4GOAuth error: That code\033[27Gwasn't\033[34Gaccepted.\r\r\n\033[2GPress\033[8GEnter\033[14Gto\033[17Gretry"
      IFS= read -r enter
      link="$link-again"; show ;;
    slow*) sleep 600 ;;
    die*) exit 3 ;;
    *) printf "\342\234\230 That doesn't look like the full code.\r\r\n\033[2G>" ;;
  esac
done
`

type intakeCall struct{ path, auth, body string }

// intakeAnswer is what the fake intake does: an answer, or none at all with status 0.
type intakeAnswer struct {
	status int
	body   string
	wait   <-chan struct{}
}

type intake struct {
	mu      sync.Mutex
	calls   []intakeCall
	answers []intakeAnswer // the last one stays
}

func (f *intake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.calls = append(f.calls, intakeCall{r.URL.Path, r.Header.Get("Authorization"), string(b)})
	a := f.answers[0]
	if len(f.answers) > 1 {
		f.answers = f.answers[1:]
	}
	f.mu.Unlock()
	if a.wait != nil {
		<-a.wait
	}
	if a.status == 0 {
		panic(http.ErrAbortHandler)
	}
	w.WriteHeader(a.status)
	_, _ = io.WriteString(w, a.body)
}

func (f *intake) sent() []intakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

var (
	created  = intakeAnswer{status: 201, body: `{"id":"a00000000000a"}`}
	replaced = intakeAnswer{status: 200, body: `{}`}
	lost     = intakeAnswer{}
	busy     = intakeAnswer{status: 503, body: `{"code":"unavailable","message":"try again in a moment"}`}
)

type service struct {
	t           *testing.T
	url         string
	tmp, record string
	intake      *intake
	mu          sync.Mutex
	said        bytes.Buffer // all it logged and answered
}

func (s *service) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.said.Write(p)
}

// startService runs the service with short timeouts. When the test ends, nothing of it may hold
// the token and no command may be left.
func startService(t *testing.T, mode string, options map[string]any, answers ...intakeAnswer) *service {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	if _, err := exec.LookPath("script"); err != nil || runtime.GOOS != "linux" {
		t.Skip("needs Linux and script")
	}
	source, err := filepath.Abs("../../image/account-sign-in.js")
	if err != nil {
		t.Fatal(err)
	}
	s := &service{t: t, tmp: t.TempDir(), record: t.TempDir(), intake: &intake{answers: answers}}
	if len(answers) == 0 {
		s.intake.answers = []intakeAnswer{created}
	}
	fake := httptest.NewServer(s.intake)
	t.Cleanup(fake.Close)
	script := filepath.Join(s.record, "standin.sh")
	if err := os.WriteFile(script, []byte(standIn), 0o700); err != nil {
		t.Fatal(err)
	}
	o := map[string]any{"token": serviceToken, "intake": fake.URL, "command": script + " " + s.record + " " + mode,
		"tmp": s.tmp, "enterDelay": 50, "retryDelay": 20}
	for k, v := range options {
		o[k] = v
	}
	given, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-e",
		`const s = require(process.argv[1]).serve(JSON.parse(process.argv[2])).listen(0, "127.0.0.1", () => console.log("port " + s.address().port))`,
		source, string(given))
	cmd.Env = append(os.Environ(), "KAW_ACCOUNTS_TOKEN="+serviceToken)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = s
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if port, ok := strings.CutPrefix(lines.Text(), "port "); ok {
			s.url = "http://127.0.0.1:" + port
			break
		}
	}
	read := make(chan struct{})
	go func() {
		_, _ = io.Copy(s, out)
		close(read)
	}()
	t.Cleanup(func() {
		s.gone()
		_ = cmd.Process.Kill()
		<-read
		_ = cmd.Wait()
		if said := s.said.String(); strings.Contains(said, "sk-ant-oat") || strings.Contains(said, serviceToken) {
			t.Error("a secret was logged or answered:", said)
		}
	})
	if s.url == "" {
		t.Fatal("the service didn't start: ", s.said.String())
	}
	return s
}

// left are the processes of the commands: theirs alone have a HOME below tmp.
func (s *service) left() []string {
	var out []string
	all, _ := filepath.Glob("/proc/[0-9]*/environ")
	for _, f := range all {
		env, err := os.ReadFile(f)
		if err == nil && bytes.Contains(env, []byte("HOME="+s.tmp)) {
			out = append(out, filepath.Dir(f))
		}
	}
	return out
}

// gone checks that no command and none of their HOMEs is left.
func (s *service) gone() {
	s.t.Helper()
	var left []string
	var homes []os.DirEntry
	for range 100 {
		left = s.left()
		homes, _ = os.ReadDir(s.tmp)
		if len(left) == 0 && len(homes) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.t.Error("left behind:", left, homes)
}

func (s *service) post(path, token string, body any) (int, accounts.SignInState, string) {
	s.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		s.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, s.url+path, bytes.NewReader(b))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(res.Body)
	_, _ = s.Write(answer)
	var state accounts.SignInState
	_ = json.Unmarshal(answer, &state)
	return res.StatusCode, state, string(answer)
}

func (s *service) ask(path string, body any) accounts.SignInState {
	s.t.Helper()
	status, state, answer := s.post(path, serviceToken, body)
	if status != http.StatusOK {
		s.t.Fatal(path, status, answer)
	}
	return state
}

func (s *service) state(id string) accounts.SignInState {
	s.t.Helper()
	return s.ask(accounts.PathSignInState, accounts.SignInRef{User: "u", ID: id})
}

func (s *service) until(id, want string) accounts.SignInState {
	s.t.Helper()
	var got accounts.SignInState
	for range 300 {
		if got = s.state(id); got.State == want {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.t.Fatalf("state %+v, not %s", got, want)
	return got
}

// waiting starts a sign-in for a new account and waits for its link.
func (s *service) waiting() accounts.SignInState {
	s.t.Helper()
	st := s.ask(accounts.PathSignIn, accounts.SignInRequest{User: "u", Provider: "claude", Label: "Claude"})
	return s.until(st.ID, accounts.SignInWaiting)
}

func (s *service) code(id, code string) accounts.SignInState {
	s.t.Helper()
	return s.ask(accounts.PathSignInCode, accounts.SignInCode{User: "u", ID: id, Code: code})
}

func TestSignInDone(t *testing.T) {
	for _, code := range []string{"good#code", "split#code", "last#code"} {
		t.Run(code, func(t *testing.T) {
			s := startService(t, "", nil)
			st := s.waiting()
			if st.Link != "https://claude.ai/oauth/authorize?ABC" || st.CodeRefused {
				t.Fatalf("%+v", st)
			}
			env, err := os.ReadFile(filepath.Join(s.record, "env"))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"HOME=" + s.tmp, "TERM=", "LANG=", "DISABLE_UPDATES=1", "PATH="} {
				if !strings.Contains(string(env), want) {
					t.Error("the command's environment misses", want)
				}
			}
			if strings.Contains(string(env), serviceToken) || strings.Contains(string(env), "KAW_") {
				t.Error("the command got the service's environment")
			}
			s.code(st.ID, code)
			if done := s.until(st.ID, accounts.SignInDone); done.Account != "a00000000000a" || done.Link != "" {
				t.Errorf("%+v", done)
			}
			calls := s.intake.sent()
			want := `{"user":"u","provider":"claude","label":"Claude","key":"` + longToken + `"}`
			if len(calls) != 1 || calls[0].path != accounts.PathCreate || calls[0].auth != "Bearer "+serviceToken || calls[0].body != want {
				t.Error("sent to the intake:", len(calls), calls[0].path)
			}
			s.gone()
		})
	}
}

func TestSignInRefusedCodes(t *testing.T) {
	s := startService(t, "", nil)
	st := s.waiting()
	// Echoed by the terminal, a code of the token's form is not the token.
	for _, code := range []string{"short", "sk-ant-oat01-" + strings.Repeat("B", 40), "short"} {
		s.code(st.ID, code)
		if got := s.until(st.ID, accounts.SignInWaiting); !got.CodeRefused || got.Link != st.Link {
			t.Fatalf("%+v", got)
		}
	}
	// Refused by the vendor: Enter, and a new link.
	for _, link := range []string{st.Link + "-again", st.Link + "-again-again"} {
		s.code(st.ID, "wrong#code")
		got := s.until(st.ID, accounts.SignInWaiting)
		if !got.CodeRefused || got.Link != link {
			t.Fatalf("%+v", got)
		}
	}
	s.code(st.ID, "good#code")
	s.until(st.ID, accounts.SignInDone)
	if calls := s.intake.sent(); len(calls) != 1 {
		t.Error(len(calls))
	}
}

func TestSignInEnds(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		s := startService(t, "", nil)
		st := s.waiting()
		got := s.ask(accounts.PathSignInCancel, accounts.SignInRef{User: "u", ID: st.ID})
		if got.State != accounts.SignInFailed || got.Link != "" {
			t.Errorf("%+v", got)
		}
		s.gone()
		if got := s.code(st.ID, "good#code"); got.State != accounts.SignInFailed {
			t.Errorf("%+v", got)
		}
	})
	t.Run("a second start", func(t *testing.T) {
		s := startService(t, "", nil)
		first := s.waiting()
		second := s.waiting()
		if status, _, _ := s.post(accounts.PathSignInState, serviceToken, accounts.SignInRef{User: "u", ID: first.ID}); status != http.StatusNotFound {
			t.Error("the earlier one is there:", status)
		}
		if n := len(s.left()); n == 0 || n > 3 {
			t.Error("processes:", n)
		}
		s.ask(accounts.PathSignInCancel, accounts.SignInRef{User: "u", ID: second.ID})
	})
	for name, tc := range map[string]struct {
		mode, code string
		options    map[string]any
	}{
		"too long":           {options: map[string]any{"lifetime": 500}},
		"no answer to code":  {code: "slow#code", options: map[string]any{"checking": 300}},
		"the command ends":   {code: "die#code"},
		"a link elsewhere":   {mode: "otherhost", options: map[string]any{"lifetime": 1000}},
		"no such command":    {options: map[string]any{"command": "/nowhere/claude"}},
		"forgotten in a bit": {options: map[string]any{"lifetime": 200, "keep": 300}},
	} {
		t.Run(name, func(t *testing.T) {
			s := startService(t, tc.mode, tc.options)
			st := s.ask(accounts.PathSignIn, accounts.SignInRequest{User: "u", Provider: "claude", Label: "Claude"})
			if tc.code != "" {
				s.until(st.ID, accounts.SignInWaiting)
				s.code(st.ID, tc.code)
			}
			got := s.until(st.ID, accounts.SignInFailed)
			if got.Message == "" || got.Link != "" {
				t.Errorf("%+v", got)
			}
			s.gone()
			if name == "forgotten in a bit" {
				time.Sleep(500 * time.Millisecond)
				if status, _, _ := s.post(accounts.PathSignInState, serviceToken, accounts.SignInRef{User: "u", ID: st.ID}); status != http.StatusNotFound {
					t.Error(status)
				}
			}
			if len(s.intake.sent()) != 0 {
				t.Error("the intake was called")
			}
		})
	}
}

func TestSignInStoring(t *testing.T) {
	no := intakeAnswer{status: 403, body: `{"code":"forbidden","message":"you have as many accounts as one user may have: delete one first"}`}
	wrongToken := intakeAnswer{status: 401, body: `{"code":"forbidden","message":"not allowed"}`}
	for name, tc := range map[string]struct {
		account       string
		answers       []intakeAnswer
		state         string
		message       string
		calls         int
		intakeRefused bool
	}{
		"a new token":              {account: "a00000000000b", answers: []intakeAnswer{replaced}, state: accounts.SignInDone, calls: 1},
		"a lost answer":            {answers: []intakeAnswer{lost, created}, state: accounts.SignInFailed, message: "Check your accounts: it may have been added.", calls: 1},
		"a cut-off answer":         {answers: []intakeAnswer{{status: 201, body: `{"id":`}}, state: accounts.SignInFailed, message: "Check your accounts: it may have been added.", calls: 1},
		"busy, then fine":          {answers: []intakeAnswer{busy, created}, state: accounts.SignInDone, calls: 2},
		"busy all along":           {answers: []intakeAnswer{busy}, state: accounts.SignInFailed, message: "Try again in a moment.", calls: 4},
		"a new token, lost answer": {account: "a00000000000b", answers: []intakeAnswer{lost, replaced}, state: accounts.SignInDone, calls: 2},
		"a new token, never":       {account: "a00000000000b", answers: []intakeAnswer{lost}, state: accounts.SignInFailed, message: "It couldn't be saved. Try again in a moment.", calls: 4},
		"refused":                  {answers: []intakeAnswer{no}, state: accounts.SignInFailed, message: "You have as many accounts as one user may have: delete one first.", calls: 1},
		"a wrong token":            {answers: []intakeAnswer{wrongToken}, state: accounts.SignInFailed, message: "Signing in didn't work. Try again.", calls: 1},
		"away":                     {intakeRefused: true, state: accounts.SignInFailed, message: "It couldn't be saved. Try again in a moment."},
	} {
		t.Run(name, func(t *testing.T) {
			var options map[string]any
			if tc.intakeRefused {
				closed := httptest.NewServer(http.NotFoundHandler())
				closed.Close()
				options = map[string]any{"intake": closed.URL}
			}
			s := startService(t, "", options, tc.answers...)
			request := accounts.SignInRequest{User: "u", Provider: "claude", Label: "Claude"}
			if tc.account != "" {
				request.Label, request.Account = "", tc.account
			}
			st := s.ask(accounts.PathSignIn, request)
			s.until(st.ID, accounts.SignInWaiting)
			s.code(st.ID, "good#code")
			got := s.until(st.ID, tc.state)
			if got.Message != tc.message {
				t.Errorf("message %q", got.Message)
			}
			if tc.state == accounts.SignInDone && tc.account != "" && got.Account != tc.account {
				t.Error(got.Account)
			}
			calls := s.intake.sent()
			if len(calls) != tc.calls {
				t.Fatal("calls:", len(calls))
			}
			if tc.account != "" && (calls[0].path != accounts.PathKey || calls[0].body != `{"user":"u","account":"`+tc.account+`","key":"`+longToken+`"}`) {
				t.Error("sent to", calls[0].path)
			}
		})
	}
}

// Once there is a token, cancel and a new start wait for it to be stored.
func TestSignInCancelWhileStoring(t *testing.T) {
	for _, what := range []string{"cancel", "start"} {
		t.Run(what, func(t *testing.T) {
			release := make(chan struct{})
			s := startService(t, "", nil, intakeAnswer{status: 201, body: created.body, wait: release})
			st := s.waiting()
			s.code(st.ID, "good#code")
			for range 200 {
				if len(s.intake.sent()) > 0 {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			answered := make(chan accounts.SignInState)
			go func() {
				if what == "cancel" {
					answered <- s.ask(accounts.PathSignInCancel, accounts.SignInRef{User: "u", ID: st.ID})
				} else {
					answered <- s.ask(accounts.PathSignIn, accounts.SignInRequest{User: "u", Provider: "claude", Label: "Next"})
				}
			}()
			select {
			case got := <-answered:
				t.Fatalf("did not wait: %+v", got)
			case <-time.After(300 * time.Millisecond):
			}
			close(release)
			got := <-answered
			if what == "cancel" && (got.State != accounts.SignInDone || got.Account == "") {
				t.Errorf("%+v", got)
			}
			if what == "start" {
				s.ask(accounts.PathSignInCancel, accounts.SignInRef{User: "u", ID: got.ID})
			}
			if n := len(s.intake.sent()); n != 1 {
				t.Error("calls", n)
			}
		})
	}
}

func TestSignInRequests(t *testing.T) {
	s := startService(t, "", map[string]any{"max": 2})
	start := accounts.SignInRequest{User: "u", Provider: "claude", Label: "Claude"}
	for _, token := range []string{"", "wrong"} {
		if status, _, _ := s.post(accounts.PathSignIn, token, start); status != http.StatusUnauthorized {
			t.Error("token", token, status)
		}
	}
	for _, bad := range []any{
		accounts.SignInRequest{User: "u", Provider: "openai", Label: "x"},
		accounts.SignInRequest{Provider: "claude", Label: "x"},
		accounts.SignInRequest{User: "u", Provider: "claude"},
		accounts.SignInRequest{User: "u", Provider: "claude", Label: "x", Account: "a00000000000a"},
		"text",
	} {
		if status, _, answer := s.post(accounts.PathSignIn, serviceToken, bad); status != http.StatusBadRequest {
			t.Error(bad, status, answer)
		}
	}
	st := s.waiting()
	// Another user's sign-in is a missing one.
	for _, path := range []string{accounts.PathSignInState, accounts.PathSignInCode, accounts.PathSignInCancel} {
		if status, _, _ := s.post(path, serviceToken, accounts.SignInCode{User: "other", ID: st.ID, Code: "good#code"}); status != http.StatusNotFound {
			t.Error(path, status)
		}
	}
	for _, code := range []string{"", "two words", "line\nbreak", strings.Repeat("a", 2049)} {
		status, _, answer := s.post(accounts.PathSignInCode, serviceToken, accounts.SignInCode{User: "u", ID: st.ID, Code: code})
		if status != http.StatusBadRequest || len(code) > 3 && strings.Contains(answer, code) {
			t.Error("code", status, answer)
		}
	}
	other := s.ask(accounts.PathSignIn, accounts.SignInRequest{User: "v", Provider: "claude", Label: "Claude"})
	if status, _, answer := s.post(accounts.PathSignIn, serviceToken, accounts.SignInRequest{User: "w", Provider: "claude", Label: "Claude"}); status != http.StatusServiceUnavailable {
		t.Error("a third at once", status, answer)
	}
	s.ask(accounts.PathSignInCancel, accounts.SignInRef{User: "u", ID: st.ID})
	s.ask(accounts.PathSignInCancel, accounts.SignInRef{User: "v", ID: other.ID})
}

// ghStandIn does what `gh auth login --web --no-expiring` and `gh auth token` do, as tried with
// gh 2.108: the code on stderr, the token in HOME. Usage: its MODE and RECORD are written in.
const ghStandIn = `#!/bin/sh
if [ "$2" = token ]; then cat "$HOME/token"; exit; fi
echo "$*" >"$RECORD/args"
env >"$RECORD/env"
[ -t 0 ] && exit 9
printf '\n! First copy your one-time code: ABCD-1234\nOpen this URL to continue in your web browser: https://github.com/login/device\n' >&2
[ "$MODE" = hang ] && exec sleep 600
until [ -e "$RECORD/go" ]; do sleep 0.05; done
[ "$MODE" = fail ] && exit 1
mkdir -p "$HOME/.config/gh"
printf 'github.com:\n    oauth_token: gho_madeUpToken123\n' >"$HOME/.config/gh/hosts.yml"
[ "$MODE" != expiring ] || printf '    oauth_token_expiry: 2030-01-01\n' >>"$HOME/.config/gh/hosts.yml"
echo gho_madeUpToken123 >"$HOME/token"
`

func startGitHub(t *testing.T, mode string, answers ...intakeAnswer) *service {
	t.Helper()
	dir := t.TempDir()
	gh := filepath.Join(dir, "gh")
	script := strings.NewReplacer(`"$MODE"`, `"`+mode+`"`).Replace(ghStandIn)
	s := startService(t, "", map[string]any{"gh": gh}, answers...)
	script = strings.ReplaceAll(script, "$RECORD", s.record)
	if err := os.WriteFile(gh, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *service) gitHub(account string) accounts.SignInState {
	s.t.Helper()
	st := s.ask(accounts.PathSignIn, accounts.SignInRequest{User: "u", Provider: "github", Account: account})
	return s.until(st.ID, accounts.SignInWaiting)
}

func (s *service) approve() {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.record, "go"), nil, 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func TestSignInGitHub(t *testing.T) {
	for name, tc := range map[string]struct{ account, want string }{
		"new":   {"", `{"user":"u","provider":"github","key":"gho_madeUpToken123","signedIn":true}`},
		"again": {"a00000000000a", `{"user":"u","account":"a00000000000a","key":"gho_madeUpToken123","signedIn":true}`},
	} {
		t.Run(name, func(t *testing.T) {
			answer := created
			if tc.account != "" {
				answer = replaced
			}
			s := startGitHub(t, "ok", answer)
			st := s.gitHub(tc.account)
			if st.UserCode != "ABCD-1234" || st.Link != "https://github.com/login/device" {
				t.Fatalf("%+v", st)
			}
			// GitHub takes the code on its own page.
			if status, _, _ := s.post(accounts.PathSignInCode, serviceToken, accounts.SignInCode{User: "u", ID: st.ID, Code: "x"}); status != 400 {
				t.Error("a code was taken", status)
			}
			args, _ := os.ReadFile(filepath.Join(s.record, "args"))
			env, _ := os.ReadFile(filepath.Join(s.record, "env"))
			if strings.TrimSpace(string(args)) != "auth login --hostname github.com --git-protocol https --web --no-expiring" ||
				strings.Contains(string(env), "KAW_") || !strings.Contains(string(env), "GH_PROMPT_DISABLED=1") {
				t.Error("run as", string(args), string(env))
			}
			s.approve()
			done := s.until(st.ID, accounts.SignInDone)
			if done.UserCode != "" || done.Account != "a00000000000a" {
				t.Errorf("%+v", done)
			}
			if calls := s.intake.sent(); len(calls) != 1 || calls[0].body != tc.want {
				t.Error("sent to the intake:", calls)
			}
			s.gone()
			if strings.Contains(s.said.String(), "gho_") {
				t.Error("the token was logged or answered")
			}
		})
	}
}

func TestSignInGitHubFails(t *testing.T) {
	for mode, want := range map[string]string{"fail": "didn't work", "expiring": "Paste a token instead"} {
		t.Run(mode, func(t *testing.T) {
			s := startGitHub(t, mode)
			st := s.gitHub("")
			s.approve()
			if got := s.until(st.ID, accounts.SignInFailed); !strings.Contains(got.Message, want) {
				t.Errorf("%+v", got)
			}
			if len(s.intake.sent()) != 0 {
				t.Error("something was stored")
			}
			s.gone()
		})
	}
	t.Run("cancel", func(t *testing.T) {
		s := startGitHub(t, "hang")
		st := s.gitHub("")
		if got := s.ask(accounts.PathSignInCancel, accounts.SignInRef{User: "u", ID: st.ID}); got.State != accounts.SignInFailed {
			t.Errorf("%+v", got)
		}
		s.gone()
	})
	t.Run("there already", func(t *testing.T) {
		s := startGitHub(t, "ok", intakeAnswer{status: 409, body: `{"code":"conflict","message":"you have this account already"}`})
		st := s.gitHub("")
		s.approve()
		if got := s.until(st.ID, accounts.SignInFailed); got.Message != "You have this account already. Switch to the other account on GitHub first." {
			t.Errorf("%+v", got)
		}
	})
}
