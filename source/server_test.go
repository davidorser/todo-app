package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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

// syncLists also sends changed lists, and returns the lists and items as structs.
func (b *browser) syncLists(since int, lists []list, items ...item) syncReply {
	b.t.Helper()
	status, raw := b.post("sync", map[string]any{"since": since, "lists": lists, "changes": items})
	if status != 200 {
		b.t.Fatalf("sync: %d %v", status, raw)
	}
	var reply syncReply
	content, _ := json.Marshal(raw)
	if err := json.Unmarshal(content, &reply); err != nil {
		b.t.Fatal(err)
	}
	return reply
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
		"bad list":  {{ID: "a", List: "../x"}},
	} {
		if status, _ := b.post("sync", map[string]any{"since": 0, "changes": changes}); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
	for name, change := range map[string]list{
		"list with a bad id":    {ID: "../x", Name: "x"},
		"list without a name":   {ID: "a", Name: " "},
		"list with a long name": {ID: "a", Name: strings.Repeat("é", maxListName+1)},
	} {
		if status, _ := b.post("sync", map[string]any{"since": 0, "lists": []list{change}}); status != 400 {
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
	// Making the first list took a revision as well.
	if rev, items := b.sync(0); rev != 201 || len(items) != 200 {
		t.Fatalf("rev %d with %d items, want 201 and 200", rev, len(items))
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
	if newer, err := restored.sync(account.id, 0, nil, nil); err != nil || len(newer.items) != 200 {
		t.Fatalf("backup has %d items, error %v", len(newer.items), err)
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

func TestNamedLists(t *testing.T) {
	web, _, _ := newTestServer(t, "david")
	phone, laptop := newBrowser(t, web), newBrowser(t, web)
	phone.signIn("david")
	laptop.signIn("david")

	start := phone.syncLists(0, nil)
	if len(start.Lists) != 1 || start.Lists[0].Name != "To-Do" {
		t.Fatalf("a new account starts with %v", start.Lists)
	}
	todo := start.Lists[0].ID

	// A new list and an item on it can arrive together.
	groceries := list{ID: "groceries", Name: "Groceries", RemoveDone: true, Created: 1 << 50}
	phone.syncLists(0, []list{groceries}, item{ID: "a", List: "groceries", Text: "Milk"}, item{ID: "b", List: todo, Text: "Call Ann"})
	got := laptop.syncLists(int(start.Rev), nil)
	groceries.Owner, groceries.People = "david", []string{} // filled in by the server
	if len(got.Lists) != 1 || !reflect.DeepEqual(got.Lists[0], groceries) {
		t.Fatalf("laptop got lists %v", got.Lists)
	}
	if len(got.Items) != 2 || got.Items[0].List != "groceries" || got.Items[1].List != todo {
		t.Fatalf("laptop got items %v", got.Items)
	}

	// A page from before there were lists sends no list. The item must stay put.
	got = laptop.syncLists(0, nil, item{ID: "a", Text: "Oat milk"}, item{ID: "c", Text: "New"})
	where := map[string]string{}
	for _, i := range got.Items {
		where[i.ID] = i.List
	}
	if where["a"] != "groceries" || where["c"] != todo {
		t.Fatalf("items without a list went to %v", where)
	}

	// Deleting a list takes its items along, for good.
	groceries.Deleted = true
	phone.syncLists(0, []list{groceries})
	groceries.Deleted = false
	got = laptop.syncLists(0, []list{groceries}, item{ID: "d", List: "groceries", Text: "Too late"})
	for _, l := range got.Lists {
		if l.ID == "groceries" && (!l.Deleted || l.Name != "") {
			t.Errorf("the deleted list came back: %v", l)
		}
	}
	for _, i := range got.Items {
		if i.List == "groceries" {
			t.Errorf("an item of the deleted list is left: %v", i)
		}
	}
}

func TestOtherPeoplesListsAreOutOfReach(t *testing.T) {
	web, _, _ := newTestServer(t, "david", "ann")
	david, ann := newBrowser(t, web), newBrowser(t, web)
	david.signIn("david")
	ann.signIn("ann")
	private := list{ID: "private", Name: "Private"}
	david.syncLists(0, []list{private}, item{ID: "a", List: "private", Text: "secret"})

	for _, try := range []list{
		{ID: "private", Name: "Ann was here"},
		{ID: "private", Deleted: true},
	} {
		got := ann.syncLists(0, []list{try}, item{ID: "a", List: "private", Text: "changed"}, item{ID: "b", List: "private", Text: "added"})
		if len(got.Lists) != 1 || got.Lists[0].Name != "To-Do" || len(got.Items) != 0 {
			t.Fatalf("ann sees %v %v", got.Lists, got.Items)
		}
	}
	got := david.syncLists(0, nil)
	if len(got.Items) != 1 || got.Items[0].Text != "secret" {
		t.Fatalf("david's items: %v", got.Items)
	}
	private.Owner, private.People = "david", []string{}
	for _, l := range got.Lists {
		if l.ID == "private" && !reflect.DeepEqual(l, private) {
			t.Fatalf("david's list: %v", l)
		}
	}
}

// Builds a database the way version 1 of the app left it, then opens it.
func TestUpgradeFromOneListEach(t *testing.T) {
	dir := t.TempDir()
	old, err := sql.Open("sqlite", databasePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	none := json.RawMessage("{}")
	if _, err := old.Exec(createVersion1 + `
		INSERT INTO users VALUES (1, 'david', 'x', ''), (2, 'ann', 'x', ''), (3, 'new', 'x', '');
		INSERT INTO items VALUES (1, 'a', 'Milk', 0, 0, 100, 1), (1, 'b', 'Bread', 1, 0, 200, 7),
			(1, 'c', '', 0, 1, 300, 8), (2, 'a', 'Call David', 0, 0, 400, 3);`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	for range 2 { // opening it a second time must change nothing
		s, err := openStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		// 8 was David's newest revision, and he must get everything again.
		david, err := s.sync(1, 8, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		want := []item{
			{ID: "a", List: "first-1", Text: "Milk", Created: 100, Extra: none},
			{ID: "b", List: "first-1", Text: "Bread", Done: true, Created: 200, Extra: none},
			{ID: "c", List: "first-1", Deleted: true, Created: 300, Extra: none},
		}
		if !reflect.DeepEqual(david.items, want) || len(david.lists) != 1 || david.lists[0].Name != "To-Do" {
			t.Fatalf("david has %v %v", david.lists, david.items)
		}
		ann, _ := s.sync(2, 3, nil, nil)
		if len(ann.items) != 1 || ann.items[0].Text != "Call David" {
			t.Fatalf("ann has %v", ann.items)
		}
		if fresh, _ := s.sync(3, 0, nil, nil); len(fresh.lists) != 1 || len(fresh.items) != 0 {
			t.Fatalf("the empty account has %v %v", fresh.lists, fresh.items)
		}
		s.close()
	}

	copies, _ := filepath.Glob(filepath.Join(dir, "before-version-3-*.sqlite3"))
	if len(copies) != 1 {
		t.Fatalf("copies of the old database: %v", copies)
	}
	kept, _ := sql.Open("sqlite", copies[0])
	defer kept.Close()
	var version, count int
	kept.QueryRow("PRAGMA user_version").Scan(&version)
	kept.QueryRow("SELECT count(*) FROM items").Scan(&count)
	if version != 1 || count != 4 {
		t.Fatalf("the copy is version %d with %d items", version, count)
	}
}

// Builds a database the way version 2 of the app left it, then opens it.
func TestUpgradeFromUnsharedLists(t *testing.T) {
	dir := t.TempDir()
	old, err := sql.Open("sqlite", databasePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(createVersion1 + upgradeToVersion2 + `
		INSERT INTO users VALUES (1, 'david', 'x', ''), (2, 'ann', 'x', '');
		INSERT INTO lists VALUES ('d', 'Groceries', 1, 0, 5, 3), ('gone', '', 0, 1, 6, 4), ('a', 'Ann', 0, 0, 7, 9);
		INSERT INTO members VALUES (1, 'd'), (1, 'gone'), (2, 'a');
		INSERT INTO items VALUES ('d', 'i', 'Milk', 0, 0, 100, 8);`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	// Nobody has seen the lists with an owner yet, so they are news to everyone.
	got, err := s.sync(1, 9, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := list{ID: "d", Name: "Groceries", RemoveDone: true, Created: 5, Owner: "david", People: []string{}}
	if len(got.lists) != 2 || !reflect.DeepEqual(got.lists[0], want) || !slices.Equal(got.mine, []string{"d"}) {
		t.Fatalf("david has %+v %v", got.lists, got.mine)
	}
	if got, _ = s.sync(1, 0, nil, nil); len(got.items) != 1 || got.items[0].Text != "Milk" {
		t.Fatalf("david's items: %v", got.items)
	}
	if err := s.share(1, "d", 2); err != nil {
		t.Fatal(err)
	}
	if copies, _ := filepath.Glob(filepath.Join(dir, "before-version-3-*.sqlite3")); len(copies) != 1 {
		t.Fatalf("copies of the old database: %v", copies)
	}
}

// want posts a request and checks the error code in the reply, "" for none.
func (b *browser) want(code, action string, body any) {
	b.t.Helper()
	_, reply := b.post(action, body)
	got, _ := reply["error"].(string)
	if got != code {
		b.t.Fatalf("%s %+v: got error %q, want %q", action, body, got, code)
	}
}

func (b *browser) find(text string) []foundList {
	b.t.Helper()
	status, raw := b.post("find", findRequest{text})
	if status != 200 {
		b.t.Fatalf("find: %d %v", status, raw)
	}
	var reply findReply
	content, _ := json.Marshal(raw)
	if err := json.Unmarshal(content, &reply); err != nil {
		b.t.Fatal(err)
	}
	return reply.Lists
}

func TestSharingAList(t *testing.T) {
	web, _, _ := newTestServer(t, "david", "ann", "bob")
	david, ann, bob := newBrowser(t, web), newBrowser(t, web), newBrowser(t, web)
	david.signIn("david")
	ann.signIn("ann")
	bob.signIn("bob")
	groceries := list{ID: "g", Name: "Groceries", Created: 5}
	david.syncLists(0, []list{groceries}, item{ID: "milk", List: "g", Text: "Milk"})
	annHas := ann.syncLists(0, nil)

	// Before sharing nobody finds it, not even its owner.
	if len(ann.find("")) != 0 || len(david.find("Groceries")) != 0 {
		t.Fatal("a list that isn't shared can be found")
	}
	for _, try := range []struct {
		who  *browser
		name string
		want string
	}{
		{ann, "ann", "own_name"},
		{ann, "bob", "no_list"}, // it isn't hers to share
		{david, "nobody", "unknown_person"},
		{david, "david", "own_name"},
		{david, " Ann ", ""},
		{david, "ann", ""}, // twice is harmless
	} {
		try.who.want(try.want, "share", shareRequest{"g", try.name})
	}

	// Ann can find it now, but it isn't on her page until she adds it.
	got := ann.syncLists(int(annHas.Rev), nil, item{ID: "early", List: "g", Text: "Too early"})
	if len(got.Lists) != 0 || len(got.Items) != 0 || got.Waiting != 1 || len(got.Mine) != 1 {
		t.Fatalf("before adding it ann has %+v", got)
	}
	found := ann.find("grocer")
	if len(found) != 1 || found[0].Name != "Groceries" || found[0].Owner != "david" || found[0].Added {
		t.Fatalf("by name: %+v", found)
	}
	code := found[0].Code
	small := strings.ToLower(strings.ReplaceAll(code, "-", ""))
	if len(code) != 9 || len(ann.find(code)) != 1 || len(ann.find(small)) != 1 || len(ann.find(code[:6])) != 0 {
		t.Fatalf("by code %q", code)
	}
	// Bob isn't on the list, so knowing its name, code and id doesn't help him.
	if len(bob.find(code)) != 0 || len(bob.find("Groceries")) != 0 {
		t.Fatal("bob found it")
	}
	bob.want("no_list", "add", addRequest{"g"})
	bob.want("no_list", "unshare", shareRequest{"g", "ann"})

	// Adding brings the items that are older than Ann's newest revision.
	ann.want("", "add", addRequest{"g"})
	got = ann.syncLists(int(got.Rev), nil, item{ID: "eggs", List: "g", Text: "Eggs"})
	if len(got.Lists) != 1 || got.Lists[0].Owner != "david" || len(got.Items) != 2 || got.Waiting != 0 {
		t.Fatalf("after adding it ann has %+v", got)
	}
	davidHas := david.syncLists(0, nil)
	if len(davidHas.Items) != 2 {
		t.Fatalf("david's items: %+v", davidHas.Items)
	}
	// An item from an old page, without a list, must not land on a shared list.
	got = ann.syncLists(0, nil, item{ID: "own", Text: "Own"})
	for _, i := range got.Items {
		if i.ID == "own" && i.List == "g" {
			t.Fatal("ann's own item went to the shared list")
		}
	}

	// Only the owner can rename or delete it. Ann gets the true list back.
	for _, try := range []list{{ID: "g", Name: "Ann's"}, {ID: "g", Deleted: true}} {
		got = ann.syncLists(int(got.Rev), []list{try})
		if len(got.Items) != 3 || !slices.Contains(got.Mine, "g") {
			t.Fatalf("after ann's change: %+v", got)
		}
		for _, l := range got.Lists {
			if l.ID == "g" && (l.Name != "Groceries" || !slices.Equal(l.People, []string{"ann"})) {
				t.Fatalf("ann changed the list to %+v", l)
			}
		}
	}

	// A person can leave, and the owner can take someone off, but not themselves.
	david.want("no_list", "unshare", shareRequest{"g", "david"})
	david.want("", "share", shareRequest{"g", "bob"})
	ann.want("no_list", "unshare", shareRequest{"g", "bob"})
	ann.want("", "unshare", shareRequest{"g", "ann"})
	david.want("", "unshare", shareRequest{"g", "bob"})
	got = ann.syncLists(int(got.Rev), nil, item{ID: "late", List: "g", Text: "Too late"})
	if slices.Contains(got.Mine, "g") || len(got.Items) != 0 || len(ann.find(code)) != 0 {
		t.Fatalf("after leaving ann has %+v", got)
	}
	davidHas = david.syncLists(int(davidHas.Rev), nil)
	if len(davidHas.Lists) != 1 || len(davidHas.Lists[0].People) != 0 || len(davidHas.Items) != 0 {
		t.Fatalf("david hears %+v", davidHas)
	}

	// The code stays the same when the list is shared again.
	david.want("", "share", shareRequest{"g", "ann"})
	if found = ann.find(""); len(found) != 1 || found[0].Code != code {
		t.Fatalf("shared again: %+v", found)
	}
	groceries.Deleted = true
	david.syncLists(0, []list{groceries})
	if got = ann.syncLists(0, nil); len(ann.find("")) != 0 || got.Waiting != 0 {
		t.Fatal("a deleted list can be found")
	}
}

func TestSameNameButDifferentCodes(t *testing.T) {
	web, s, _ := newTestServer(t, "david", "ann", "bob")
	ann := newBrowser(t, web)
	ann.signIn("ann")
	for _, owner := range []string{"david", "bob"} {
		b := newBrowser(t, web)
		b.signIn(owner)
		b.syncLists(0, []list{{ID: "from-" + owner, Name: "Groceries"}})
		b.want("", "share", shareRequest{"from-" + owner, "ann"})
	}
	found := ann.find("groceries")
	if len(found) != 2 || found[0].Code == found[1].Code {
		t.Fatalf("found %+v", found)
	}
	for _, l := range found {
		if one := ann.find(l.Code); len(one) != 1 || one[0].ID != l.ID {
			t.Fatalf("code %s found %+v", l.Code, one)
		}
	}
	// The database itself refuses a second list with the same code.
	if _, err := s.db.Exec("UPDATE lists SET code = ? WHERE id = ?", found[0].Code, found[1].ID); err == nil {
		t.Fatal("two lists have the same code")
	}
}

// The server must keep details that it knows nothing about.
func TestExtraDetailsOnAnItem(t *testing.T) {
	web, _, _ := newTestServer(t, "david")
	b := newBrowser(t, web)
	b.signIn("david")
	extra := json.RawMessage(`{"list":"abc","note":"Two\nlines"}`)
	check := func(got syncReply, want string) {
		t.Helper()
		if len(got.Items) != 1 || string(got.Items[0].Extra) != want {
			t.Fatalf("got %+v, want extra %s", got.Items, want)
		}
	}
	check(b.syncLists(0, nil, item{ID: "a", Text: "Chili", Extra: extra}), string(extra))
	check(b.syncLists(0, nil, item{ID: "a", Text: "Renamed by an old page"}), string(extra))
	check(b.syncLists(0, nil, item{ID: "a", Deleted: true, Extra: extra}), "{}")
	for _, bad := range []string{`"text"`, `[1]`, `{"note":"` + strings.Repeat("x", maxExtra) + `"}`} {
		body := map[string]any{"since": 0, "changes": []item{{ID: "a", Extra: json.RawMessage(bad)}}}
		if status, _ := b.post("sync", body); status != 400 {
			t.Errorf("extra %.20s: %d", bad, status)
		}
	}
}

func TestPlainCode(t *testing.T) {
	for _, typed := range []string{"KO4M-X7IP", "ko4mx7ip", " KO4M X7IP ", "K04M-X71P"} {
		if got := plainCode(typed); got != "KO4MX7IP" {
			t.Errorf("%q became %q", typed, got)
		}
	}
}
