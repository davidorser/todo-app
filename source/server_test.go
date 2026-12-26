package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const testPassword = "correct horse"

func newTestServer(t *testing.T, names ...string) (*httptest.Server, *store, string) {
	t.Helper()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.close() })
	for _, name := range names {
		if ok, err := s.claim(name, hashPassword(testPassword), ""); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	usersFile := filepath.Join(t.TempDir(), "users.txt")
	writeFile(t, usersFile, strings.Join(names, "\n"))
	handler, err := newHandler(s, &people{path: usersFile}, false)
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(handler)
	t.Cleanup(web.Close)
	return web, s, usersFile
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

type browser struct {
	t      *testing.T
	url    string
	client *http.Client
}

func newBrowser(t *testing.T, web *httptest.Server) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t, web.URL, &http.Client{Jar: jar}}
}

func (b *browser) post(action string, body any, headers ...string) (int, map[string]any) {
	b.t.Helper()
	content, _ := json.Marshal(body)
	request, _ := http.NewRequest("POST", b.url+"/api/"+action, bytes.NewReader(content))
	request.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	response, err := b.client.Do(request)
	if err != nil {
		b.t.Error(err)
		return 0, nil
	}
	defer response.Body.Close()
	reply := map[string]any{}
	raw, _ := io.ReadAll(response.Body)
	json.Unmarshal(raw, &reply)
	return response.StatusCode, reply
}

func (b *browser) signIn(name string) {
	b.t.Helper()
	if status, reply := b.post("sign-in", signInRequest{name, testPassword}); status != 200 {
		b.t.Fatalf("sign-in: %d %v", status, reply)
	}
}

func (b *browser) sync(since int, changes ...item) (rev int, items []any) {
	b.t.Helper()
	status, reply := b.post("sync", map[string]any{"since": since, "changes": changes})
	if status != 200 {
		b.t.Fatalf("sync: %d %v", status, reply)
	}
	return int(reply["rev"].(float64)), reply["items"].([]any)
}

func TestTwoDevicesShareAList(t *testing.T) {
	web, _, _ := newTestServer(t, "david")
	phone, laptop := newBrowser(t, web), newBrowser(t, web)
	phone.signIn("david")
	laptop.signIn("David")

	phone.sync(0, item{ID: "a", Text: "Milk <b>", Created: 1})
	rev, items := laptop.sync(0)
	if len(items) != 1 || items[0].(map[string]any)["text"] != "Milk <b>" {
		t.Fatalf("laptop got %v", items)
	}
	laptop.sync(rev, item{ID: "a", Text: "Milk <b>", Created: 1, Deleted: true})
	_, items = phone.sync(rev)
	got := items[0].(map[string]any)
	if got["deleted"] != true || got["text"] != "" {
		t.Fatalf("phone got %v", got)
	}
	if _, items = phone.sync(999); len(items) != 1 {
		t.Fatalf("a restored database should resend everything, got %v", items)
	}
}

func TestAccountsAreSeparate(t *testing.T) {
	web, _, _ := newTestServer(t, "david", "ann")
	david, ann := newBrowser(t, web), newBrowser(t, web)
	david.signIn("david")
	ann.signIn("ann")
	david.sync(0, item{ID: "same-id", Text: "david's"})
	if _, items := ann.sync(0); len(items) != 0 {
		t.Fatalf("ann sees %v", items)
	}
	ann.sync(0, item{ID: "same-id", Text: "ann's"})
	if _, items := david.sync(0); items[0].(map[string]any)["text"] != "david's" {
		t.Fatalf("david sees %v", items)
	}
	if status, _ := ann.post("sync", map[string]any{"user": "david", "since": 0, "changes": []item{}}); status != 409 {
		t.Fatalf("changes meant for another account: %d", status)
	}
}

func TestSigningOutEndsTheSession(t *testing.T) {
	web, _, _ := newTestServer(t, "david")
	b := newBrowser(t, web)
	empty := map[string]any{"since": 0, "changes": []item{}}
	if status, _ := b.post("sync", empty); status != 401 {
		t.Fatalf("before sign-in: %d", status)
	}
	b.signIn("david")
	address, _ := http.NewRequest("GET", web.URL, nil)
	cookies := b.client.Jar.Cookies(address.URL)
	b.post("sign-out", struct{}{})
	b.client.Jar.SetCookies(address.URL, cookies)
	if status, _ := b.post("sync", empty); status != 401 {
		t.Fatalf("old cookie after sign-out: %d", status)
	}
}

func TestPasswordGuessingIsLimited(t *testing.T) {
	web, _, _ := newTestServer(t, "david")
	var mu sync.Mutex
	counts := map[int]int{}
	var all sync.WaitGroup
	for i := range 15 {
		all.Go(func() {
			name := []string{"david", "nobody"}[i%2]
			status, _ := newBrowser(t, web).post("sign-in", signInRequest{name, "wrong password"})
			mu.Lock()
			counts[status]++
			mu.Unlock()
		})
	}
	all.Wait()
	if counts[403] != 10 || counts[429] != 5 {
		t.Fatalf("answers: %v", counts)
	}
	if status, _ := newBrowser(t, web).post("sign-in", signInRequest{"david", testPassword}); status != 429 {
		t.Fatalf("right password while blocked: %d", status)
	}
}

func TestVisitorBehindAProxy(t *testing.T) {
	tests := []struct {
		behindProxy bool
		forwarded   string
		want        string
	}{
		{false, "", "172.18.0.1"},
		{false, "203.0.113.7", "172.18.0.1"}, // anyone can send this header
		{true, "", "172.18.0.1"},
		{true, "203.0.113.7", "203.0.113.7"},
		{true, "198.51.100.1, 203.0.113.7", "203.0.113.7"},
		{true, "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
	}
	for _, test := range tests {
		s := &server{behindProxy: test.behindProxy}
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "172.18.0.1:50000"
		r.Header.Set("X-Forwarded-For", test.forwarded)
		if got := s.visitor(r); got != test.want {
			t.Errorf("behindProxy %v, forwarded %q: got %q, want %q",
				test.behindProxy, test.forwarded, got, test.want)
		}
	}
}

func TestBadRequestsAreRefused(t *testing.T) {
	web, _, _ := newTestServer(t, "david")
	b := newBrowser(t, web)
	b.signIn("david")
	tooMany := make([]item, maxChanges+1)
	for i := range tooMany {
		tooMany[i].ID = fmt.Sprint(i)
	}
	for name, changes := range map[string][]item{
		"bad id":    {{ID: "../x"}},
		"long text": {{ID: "a", Text: strings.Repeat("é", maxText+1)}},
		"too many":  tooMany,
	} {
		if status, _ := b.post("sync", map[string]any{"since": 0, "changes": changes}); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
	if _, items := b.sync(0, item{ID: "a", Text: strings.Repeat("é", maxText)}); len(items) != 1 {
		t.Error("the longest allowed text was refused")
	}
	ok := map[string]any{"since": 0, "changes": []item{}}
	if status, _ := b.post("sync", ok, "Origin", "https://evil.example"); status != 403 {
		t.Errorf("another site's request: %d", status)
	}
	if status, _ := b.post("sync", ok, "Content-Type", "text/plain"); status != 400 {
		t.Errorf("wrong content type: %d", status)
	}
}

func TestManyDevicesSavingAtOnce(t *testing.T) {
	web, s, _ := newTestServer(t, "david")
	var all sync.WaitGroup
	for device := range 8 {
		b := newBrowser(t, web)
		b.signIn("david")
		all.Go(func() {
			for i := range 25 {
				b.sync(0, item{ID: fmt.Sprintf("%d-%d", device, i), Text: "x"})
			}
		})
	}
	all.Wait()
	b := newBrowser(t, web)
	b.signIn("david")
	if rev, items := b.sync(0); rev != 200 || len(items) != 200 {
		t.Fatalf("rev %d with %d items, want 200 of each", rev, len(items))
	}

	copyDir := t.TempDir()
	if err := s.backup(filepath.Join(copyDir, "todo.sqlite3")); err != nil {
		t.Fatal(err)
	}
	restored, err := openStore(copyDir)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.close()
	account, _ := restored.userByName("david")
	if _, items, err := restored.sync(account.id, 0, nil); err != nil || len(items) != 200 {
		t.Fatalf("backup has %d items, error %v", len(items), err)
	}
}

func TestFirstSignInSetsThePassword(t *testing.T) {
	web, _, usersFile := newTestServer(t)
	writeFile(t, usersFile, "# people\nDavid maple-river-4827  # me\r\nann\nbad line with words\n")
	first := func(name, code, password string) int {
		status, _ := newBrowser(t, web).post("first-sign-in", firstSignInRequest{name, code, password})
		return status
	}
	for _, try := range []struct {
		name, code, password string
		want                 int
	}{
		{"david", "maple-river-4827", "too short", 400},
		{"david", "", testPassword, 403},
		{"david", "wrong", testPassword, 403},
		{"stranger", "", testPassword, 403},
		{"bad", "", testPassword, 403},
		{"david", " maple-river-4827 ", testPassword, 200},
		{"david", "maple-river-4827", "someone else's", 403}, // the code works once
		{"ann", "", testPassword, 200},
		{"ANN", "", "someone else's", 403},
	} {
		if got := first(try.name, try.code, try.password); got != try.want {
			t.Errorf("%+v: got %d", try, got)
		}
	}
	b := newBrowser(t, web)
	b.signIn("DAVID")
	b.sync(0, item{ID: "a", Text: "keep me"})

	writeFile(t, usersFile, "ann\n")
	if status, _ := b.post("sync", map[string]any{"since": 0, "changes": []item{}}); status != 401 {
		t.Errorf("signed in after being taken off the list: %d", status)
	}
	if status, _ := b.post("sign-in", signInRequest{"david", testPassword}); status != 403 {
		t.Errorf("signing in while off the list: %d", status)
	}
	os.Remove(usersFile)
	if status, _ := b.post("sign-in", signInRequest{"ann", testPassword}); status != 500 {
		t.Errorf("with the list missing: %d", status)
	}
	writeFile(t, usersFile, "ann\ndavid\n")
	b.signIn("david")
	if _, items := b.sync(0); len(items) != 1 {
		t.Errorf("the list after coming back: %v", items)
	}
}

func TestOnlyOnePersonCanClaimAName(t *testing.T) {
	web, _, usersFile := newTestServer(t)
	writeFile(t, usersFile, "david\n")
	var all sync.WaitGroup
	won := make(chan int, 8)
	for i := range 8 {
		all.Go(func() {
			if status, _ := newBrowser(t, web).post("first-sign-in", firstSignInRequest{"david", "", testPassword}); status == 200 {
				won <- i
			}
		})
	}
	all.Wait()
	if len(won) != 1 {
		t.Fatalf("%d people claimed the same name", len(won))
	}
}

func TestChangingACodeAsksForANewPassword(t *testing.T) {
	web, _, usersFile := newTestServer(t, "david")
	phone := newBrowser(t, web)
	phone.signIn("david")
	phone.sync(0, item{ID: "a", Text: "keep me"})
	sync := func() any {
		_, reply := phone.post("sync", map[string]any{"since": 0, "changes": []item{}})
		return reply["error"]
	}
	first := func(code, password string) int {
		status, _ := newBrowser(t, web).post("first-sign-in", firstSignInRequest{"david", code, password})
		return status
	}

	writeFile(t, usersFile, "david first-code")
	if got := sync(); got != "new_code" {
		t.Errorf("signed-in device after a code was added: %v", got)
	}
	if _, reply := newBrowser(t, web).post("sign-in", signInRequest{"david", testPassword}); reply["error"] != "new_code" {
		t.Errorf("old password after a code was added: %v", reply)
	}
	if got := first("wrong", "second password"); got != 403 {
		t.Errorf("wrong new code: %d", got)
	}
	if got := first("first-code", "second password"); got != 200 {
		t.Errorf("right new code: %d", got)
	}
	if got := sync(); got != "signed_out" {
		t.Errorf("old device after the new password: %v", got)
	}
	if got := first("first-code", "third password"); got != 403 {
		t.Errorf("the same code again: %d", got)
	}

	signIn := func() {
		t.Helper()
		if status, reply := phone.post("sign-in", signInRequest{"david", "second password"}); status != 200 {
			t.Fatalf("new password: %d %v", status, reply)
		}
	}
	signIn()
	for _, content := range []string{"david", "david first-code  # same"} {
		writeFile(t, usersFile, content)
		if got := sync(); got != nil {
			t.Errorf("with %q in the file: %v", content, got)
		}
	}
	if _, items := phone.sync(0); len(items) != 1 {
		t.Errorf("the list was not kept: %v", items)
	}

	writeFile(t, usersFile, "david second-code")
	if got := first("first-code", "third password"); got != 403 {
		t.Errorf("the old code after a change: %d", got)
	}
	if got := first("second-code", "third password"); got != 200 {
		t.Errorf("the second code: %d", got)
	}
}
