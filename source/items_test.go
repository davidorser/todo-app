package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

func signedIn(t *testing.T, names ...string) ([]*browser, *store) {
	t.Helper()
	web, s, _ := newTestServer(t, names...)
	var browsers []*browser
	for _, name := range names {
		b := newBrowser(t, web)
		b.signIn(name)
		browsers = append(browsers, b)
	}
	return browsers, s
}

func (b *browser) home() string {
	b.t.Helper()
	return b.sync(0).Home
}

// shareWith shares an item, and lets the other person add it.
func (b *browser) shareWith(other *browser, name, id string) {
	b.t.Helper()
	b.want("", "share", shareRequest{id, name})
	other.want("", "add", addRequest{id})
}

func TestTwoDevicesShareAList(t *testing.T) {
	web, _, _ := newTestServer(t, "david")
	phone, laptop := newBrowser(t, web), newBrowser(t, web)
	phone.signIn("david")
	laptop.signIn("David")
	todo := phone.firstList()

	phone.sync(0, change{"id": "a", "parent": todo, "title": "Milk <b>", "created": 1, "position": -2.5})
	got := laptop.sync(0)
	want := item{ID: "a", Parent: todo, Position: -2.5, Title: "Milk <b>", WhenDone: "done", Created: 1,
		NewItems: "done", Extra: json.RawMessage("{}"), Owner: "david", People: []sharedWith{}}
	if !got.Full || !reflect.DeepEqual(*got.get("a"), want) {
		t.Fatalf("laptop got %+v", got)
	}
	laptop.sync(got.Rev, change{"id": "a", "deleted": true})
	news := phone.sync(got.Rev)
	if news.Full || len(news.Items) != 1 || !news.Items[0].Deleted {
		t.Fatalf("phone got %+v", news)
	}
	if nothing := phone.sync(news.Rev); nothing.Full || len(nothing.Items) != 0 || nothing.Rev != news.Rev {
		t.Fatalf("phone got old news: %+v", nothing)
	}
	// Someone who starts from nothing has no use for deleted items.
	if got = phone.sync(0); got.get("a") != nil {
		t.Fatalf("a deleted item in %+v", got)
	}
	if got = phone.sync(999); !got.Full || len(got.Items) != 2 {
		t.Fatalf("a restored database should resend everything, got %+v", got)
	}
}

func TestOnlyChangedFieldsAreReplaced(t *testing.T) {
	both, s := signedIn(t, "david", "ann")
	david, ann := both[0], both[1]
	david.sync(0, newList("g", david.home(), "Groceries"), newItem("milk", "g", "Milk"))
	david.shareWith(ann, "ann", "g")

	// Ann hasn't seen the new name when she checks it off.
	david.sync(0, change{"id": "milk", "title": "Oat milk"})
	ann.sync(0, change{"id": "milk", "doneAt": 1234})
	got := david.sync(0).get("milk")
	if got.Title != "Oat milk" || got.DoneAt != 1234 {
		t.Fatalf("one change replaced the other: %+v", got)
	}

	// What the server decides can't be changed from a browser.
	ann.sync(0, change{"id": "milk", "owner": "ann", "code": "AAAA-BBBB", "people": []any{}, "created": 5, "ownerID": 2})
	if again := david.sync(0).get("milk"); !reflect.DeepEqual(again, got) {
		t.Fatalf("ann changed it to %+v", again)
	}

	// The history has each change once, with who made it and only what changed.
	rows, err := s.db.Query(`SELECT name, before, after FROM changes JOIN users ON users.id = user_id
		WHERE item_id = 'milk' ORDER BY number`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var history []string
	for rows.Next() {
		var name, before, after string
		rows.Scan(&name, &before, &after)
		history = append(history, name+" "+before+" "+after)
	}
	want := []string{
		`david {} {"parent":"g","title":"Milk"}`,
		`david {"title":"Milk"} {"title":"Oat milk"}`,
		`ann {"doneAt":0} {"doneAt":1234}`,
	}
	if !slices.Equal(history, want) {
		t.Fatalf("history:\n%s", strings.Join(history, "\n"))
	}
}

func TestExtraDetailsOnAnItem(t *testing.T) {
	browsers, _ := signedIn(t, "david")
	b := browsers[0]
	extra := json.RawMessage(`{"color":"red","sizes":[1,2]}`)
	b.sync(0, change{"id": "a", "parent": b.firstList(), "title": "Chili", "extra": extra})
	got := b.sync(0, change{"id": "a", "title": "WildCard Chili"}).get("a")
	if string(got.Extra) != string(extra) || got.Title != "WildCard Chili" {
		t.Fatalf("got %+v", got)
	}
}

func TestColorAndIcon(t *testing.T) {
	both, _ := signedIn(t, "david", "ann")
	david, ann := both[0], both[1]
	david.sync(0, newList("g", david.home(), "Groceries"))
	david.shareWith(ann, "ann", "g")
	david.sync(0, change{"id": "g", "color": "red", "icon": "🛒"})
	if g := ann.sync(0).get("g"); g.Color != "red" || g.Icon != "🛒" {
		t.Fatalf("ann sees %+v", g)
	}
}

func TestBadRequestsAreRefused(t *testing.T) {
	browsers, _ := signedIn(t, "david")
	b := browsers[0]
	todo := b.firstList()
	tooMany := make([]change, maxChanges+1)
	for i := range tooMany {
		tooMany[i] = newItem(fmt.Sprint(i), todo, "x")
	}
	for name, changes := range map[string][]change{
		"bad id":        {{"id": "../x"}},
		"no id":         {{"title": "x"}},
		"bad parent":    {{"id": "a", "parent": "../x"}},
		"long title":    {{"id": "a", "title": strings.Repeat("é", maxTitle+1)}},
		"empty title":   {{"id": "a", "title": " "}},
		"long note":     {{"id": "a", "note": strings.Repeat("é", maxNote+1)}},
		"bad setting":   {{"id": "a", "whenDone": "maybe"}},
		"bad color":     {{"id": "a", "color": "#ff0000"}},
		"long icon":     {{"id": "a", "icon": strings.Repeat("x", maxIcon+1)}},
		"bad due date":  {{"id": "a", "due": "tomorrow"}},
		"wrong type":    {{"id": "a", "title": 5}},
		"extra as text": {{"id": "a", "extra": "text"}},
		"extra as list": {{"id": "a", "extra": []int{1}}},
		"long extra":    {{"id": "a", "extra": change{"x": strings.Repeat("x", maxExtra)}}},
		"too many":      tooMany,
	} {
		if status, _ := b.post("sync", b.syncBody(0, changes)); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
	good := change{"id": "a", "parent": todo, "title": strings.Repeat("é", maxTitle), "due": "2027-01-15T17:30"}
	if got := b.sync(0, good); got.get("a") == nil {
		t.Error("the longest allowed title was refused")
	}
	if status, _ := b.post("sync", b.syncBody(0, nil), "Origin", "https://evil.example"); status != 403 {
		t.Errorf("another site's request: %d", status)
	}
	if status, _ := b.post("sync", b.syncBody(0, nil), "Content-Type", "text/plain"); status != 400 {
		t.Errorf("wrong content type: %d", status)
	}
	// A page from before must keep its changes until it is reloaded.
	b.want("old_page", "sync", map[string]any{"user": "david", "since": 0, "lists": []any{}, "changes": []any{}})
	b.want("other_user", "sync", map[string]any{"page": pageVersion, "user": "ann"})
}

func TestManyDevicesSavingAtOnce(t *testing.T) {
	web, s, _ := newTestServer(t, "david")
	first := newBrowser(t, web)
	first.signIn("david")
	todo := first.firstList()
	var all sync.WaitGroup
	for device := range 8 {
		b := newBrowser(t, web)
		b.signIn("david")
		all.Go(func() {
			for i := range 25 {
				b.sync(1, newItem(fmt.Sprintf("%d-%d", device, i), todo, "x"))
			}
		})
	}
	all.Wait()
	// Making Home and the first list took two numbers as well, and both are items.
	if got := first.sync(0); got.Rev != 202 || len(got.Items) != 202 {
		t.Fatalf("rev %d with %d items, want 202 and 202", got.Rev, len(got.Items))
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
	if newer, err := restored.sync(account.id, 0, nil); err != nil || len(newer.items) != 202 {
		t.Fatalf("backup has %d items, error %v", len(newer.items), err)
	}
}

func TestOtherPeoplesItemsAreOutOfReach(t *testing.T) {
	both, _ := signedIn(t, "david", "ann")
	david, ann := both[0], both[1]
	davidsHome, annsHome := david.home(), ann.home()
	david.sync(0, newList("private", davidsHome, "Private"), newItem("a", "private", "secret"))
	before := david.sync(0)

	for _, try := range []change{
		{"id": "private", "title": "Ann was here"},
		{"id": "private", "deleted": true},
		{"id": "a", "title": "changed"},
		{"id": "a", "parent": annsHome},
		newItem("b", "private", "added"),
		newItem("a", annsHome, "taken over"),
		newItem("c", davidsHome, "added to his home"),
		newItem("d", "nowhere", "lost"),
		{"id": davidsHome, "title": "x"},
		{"id": annsHome, "deleted": true}, // not even her own
	} {
		got := ann.sync(1000, try)
		if !got.Full || got.titles() != "To-Do" {
			t.Fatalf("after %v ann sees %q", try, got.titles())
		}
	}
	ann.want("no_list", "share", shareRequest{"private", "david"})
	ann.want("no_list", "add", addRequest{"private"})
	ann.want("no_list", "unshare", shareRequest{"private", "david"})
	ann.want("no_list", "share", shareRequest{annsHome, "david"})
	if after := david.sync(0); !reflect.DeepEqual(after.Items, before.Items) {
		t.Fatalf("david's items: %+v", after.Items)
	}
}

func TestSharingAList(t *testing.T) {
	three, _ := signedIn(t, "david", "ann", "bob")
	david, ann, bob := three[0], three[1], three[2]
	david.sync(0, newList("g", david.home(), "Groceries"), newItem("milk", "g", "Milk"))
	annHas := ann.sync(0)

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
		{ann, "bob", "no_list"}, // she doesn't have it
		{david, "nobody", "unknown_person"},
		{david, "david", "own_name"},
		{david, " Ann ", ""},
		{david, "ann", ""}, // twice is harmless
	} {
		try.who.want(try.want, "share", shareRequest{"g", try.name})
	}

	// Ann can find it now, but it isn't on her page until she adds it.
	got := ann.sync(annHas.Rev, newItem("early", "g", "Too early"))
	if got.titles() != "To-Do" || got.Waiting != 1 {
		t.Fatalf("before adding it ann has %+v", got)
	}
	ann.want("no_list", "share", shareRequest{"g", "bob"})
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

	// Adding brings the items that are older than Ann's newest change.
	ann.want("", "add", addRequest{"g"})
	got = ann.sync(got.Rev, newItem("eggs", "g", "Eggs"))
	if !got.Full || got.titles() != "Eggs, Groceries, Milk, To-Do" || got.Waiting != 0 || got.get("g").Parent != got.Home {
		t.Fatalf("after adding it ann has %+v", got)
	}
	if titles := david.sync(0).titles(); titles != "Eggs, Groceries, Milk, To-Do" {
		t.Fatalf("david has %s", titles)
	}

	// Only the owner can rename or delete it. Ann gets the true list back.
	for _, try := range []change{{"title": "Ann's"}, {"deleted": true}, {"newItems": "delete"}, {"whenDone": "done"},
		{"color": "red"}, {"icon": "🛒"}, {"subtitle": "x"}, {"due": "2027-01-15"}} {
		try["id"] = "g"
		got = ann.sync(got.Rev, try)
		if g := got.get("g"); !got.Full || g.Title != "Groceries" || g.NewItems != "done" || g.WhenDone != "none" || g.Color+g.Icon+g.Subtitle+g.Due != "" {
			t.Fatalf("after ann's change %v: %+v", try, g)
		}
	}
	// But she can delete what is in it.
	ann.sync(0, change{"id": "milk", "deleted": true})
	if titles := david.sync(0).titles(); titles != "Eggs, Groceries, To-Do" {
		t.Fatalf("david has %s", titles)
	}
	// Where she keeps it is her own business.
	ann.sync(0, newList("family", got.Home, "Family"), change{"id": "g", "parent": "family", "position": 7})
	if hers, his := ann.sync(0).get("g"), david.sync(0).get("g"); hers.Parent != "family" || hers.Position != 7 || his.Parent != david.home() {
		t.Fatalf("ann keeps it in %+v, david in %+v", hers, his)
	}

	// Ann shares it further. She can take Bob off again, but nobody else.
	ann.shareWith(bob, "bob", "g")
	want := []sharedWith{{"ann", "david"}, {"bob", "ann"}}
	if people := david.sync(0).get("g").People; !slices.Equal(people, want) {
		t.Fatalf("on the list: %v", people)
	}
	bob.want("no_list", "unshare", shareRequest{"g", "ann"})
	ann.want("", "unshare", shareRequest{"g", "bob"})
	bobHas := bob.sync(0)
	if bobHas.get("g") != nil {
		t.Fatalf("bob still has %+v", bobHas)
	}
	ann.shareWith(bob, "bob", "g")

	// A person can leave, and those they added stay. The owner can take off anyone.
	ann.want("", "unshare", shareRequest{"g", "ann"})
	got = ann.sync(got.Rev, newItem("late", "g", "Too late"))
	if !got.Full || got.titles() != "Family, To-Do" || len(ann.find(code)) != 0 {
		t.Fatalf("after leaving ann has %+v", got)
	}
	if bob.sync(0).get("g") == nil {
		t.Fatal("bob lost the list when ann left")
	}
	davidHas := david.sync(0)
	david.want("", "unshare", shareRequest{"g", "bob"})
	news := david.sync(davidHas.Rev)
	if news.Full || len(news.Items) != 1 || len(news.Items[0].People) != 0 {
		t.Fatalf("david hears %+v", news)
	}

	// The code stays the same when the list is shared again.
	david.want("", "share", shareRequest{"g", "ann"})
	if found = ann.find(""); len(found) != 1 || found[0].Code != code {
		t.Fatalf("shared again: %+v", found)
	}
	david.sync(0, change{"id": "g", "deleted": true})
	if got = ann.sync(0); len(ann.find("")) != 0 || got.Waiting != 0 {
		t.Fatal("a deleted list can be found")
	}
}

// Makes Home > House > Groceries > Milk and Home > House > Paint > Blue for David.
func makeHouse(david *browser) string {
	david.t.Helper()
	home := david.home()
	david.sync(0, newList("house", home, "House"), newList("g", "house", "Groceries"), newItem("milk", "g", "Milk"),
		newList("paint", "house", "Paint"), newItem("blue", "paint", "Blue"), newList("gifts", home, "Gifts"),
		newItem("scarf", "gifts", "Scarf"))
	return home
}

func TestSharingGoesDownAndNeverUp(t *testing.T) {
	three, _ := signedIn(t, "david", "ann", "bob")
	david, ann, bob := three[0], three[1], three[2]
	home := makeHouse(david)
	david.shareWith(ann, "ann", "house")
	david.shareWith(bob, "bob", "g")

	if titles := ann.sync(0).titles(); titles != "Blue, Groceries, House, Milk, Paint, To-Do" {
		t.Fatalf("ann has %s", titles)
	}
	bobHas := bob.sync(0)
	if bobHas.titles() != "Groceries, Milk, To-Do" || bobHas.get("g").Parent != bobHas.Home {
		t.Fatalf("bob has %+v", bobHas)
	}

	// Ann makes a list in there. It is hers, but David owns what it is inside.
	ann.sync(0, newList("garden", "house", "Garden"), newItem("roses", "garden", "Roses"))
	david.sync(0, newItem("trees", "garden", "Trees"))
	ann.sync(0, change{"id": "garden", "title": "Ann's garden"}, change{"id": "g", "title": "No"}, change{"id": "paint", "deleted": true})
	got := david.sync(0)
	if got.get("garden").Title != "Ann's garden" || got.get("g").Title != "Groceries" || got.get("paint") == nil {
		t.Fatalf("david has %s", got.titles())
	}

	// Ann may not take David's things out, but may take her own.
	annsHome := ann.home()
	ann.sync(0, change{"id": "milk", "parent": annsHome}, change{"id": "garden", "parent": annsHome})
	got = david.sync(got.Rev)
	if !got.Full || got.get("milk") == nil || got.get("garden") != nil || got.get("trees") != nil {
		t.Fatalf("david has %s", got.titles())
	}

	// A private item that is moved into the list appears there with what is inside.
	annHas, bobHas := ann.sync(0), bob.sync(0)
	david.sync(0, change{"id": "gifts", "parent": "house"})
	if news := ann.sync(annHas.Rev); news.get("scarf") == nil {
		t.Fatalf("ann hears %+v", news)
	}
	if news := bob.sync(bobHas.Rev); len(news.Items) != 0 {
		t.Fatalf("bob hears %+v", news)
	}
	annHas = ann.sync(0)
	david.sync(0, change{"id": "gifts", "parent": home})
	if news := ann.sync(annHas.Rev); !news.Full || news.get("gifts") != nil || news.get("scarf") != nil {
		t.Fatalf("ann still has %+v", news)
	}

	// Deleting the outer list takes the inner one from Bob. Undeleting brings all
	// of it back, except what was deleted before.
	david.sync(0, change{"id": "blue", "deleted": true})
	annHas, bobHas = ann.sync(0), bob.sync(0)
	david.sync(0, change{"id": "house", "deleted": true})
	if news := bob.sync(bobHas.Rev); !news.Full || news.titles() != "To-Do" || len(bob.find("")) != 0 {
		t.Fatalf("bob still has %+v", news)
	}
	news := ann.sync(annHas.Rev, change{"id": "milk", "title": "Too late"})
	if news.get("milk") != nil {
		t.Fatalf("ann still has %+v", news)
	}
	david.sync(0, change{"id": "house", "deleted": false})
	if titles := ann.sync(news.Rev).titles(); titles != "Ann's garden, Groceries, House, Milk, Paint, Roses, To-Do, Trees" {
		t.Fatalf("ann got back %s", titles)
	}
	if titles := bob.sync(0).titles(); titles != "Groceries, Milk, To-Do" {
		t.Fatalf("bob got back %s", titles)
	}
}

// Ann keeps two of David's lists inside lists of her own.
func TestWhereAMemberKeepsAList(t *testing.T) {
	three, _ := signedIn(t, "david", "ann", "bob")
	david, ann, bob := three[0], three[1], three[2]
	makeHouse(david)
	home := ann.home()
	ann.sync(0, newList("family", home, "Family"), newList("chores", "family", "Chores"))
	david.shareWith(ann, "ann", "g")
	ann.sync(0, change{"id": "g", "parent": "chores"})
	placeOf := func(id string) string {
		t.Helper()
		got := ann.sync(0).get(id)
		if got == nil {
			t.Fatalf("ann lost %s", id)
		}
		return got.Parent
	}
	if place := placeOf("g"); place != "chores" {
		t.Fatalf("groceries are in %s", place)
	}
	// Whoever shares Ann's lists doesn't get David's.
	ann.shareWith(bob, "bob", "family")
	if titles := bob.sync(0).titles(); titles != "Chores, Family, To-Do" {
		t.Fatalf("bob has %s", titles)
	}

	// Bob deletes what they are in, and Ann hears that they are in her Home now.
	bob.sync(0, newItem("box", "chores", "Box"))
	ann.sync(0, change{"id": "g", "parent": "box"})
	annHas := ann.sync(0)
	bob.sync(0, change{"id": "box", "deleted": true})
	if news := ann.sync(annHas.Rev); !news.Full || news.get("milk") == nil || news.get("g").Parent != home {
		t.Fatalf("ann hears %+v", news)
	}
	// The same when she deletes a list further up herself.
	ann.sync(0, change{"id": "g", "parent": "chores"})
	annHas = ann.sync(0)
	if news := ann.sync(annHas.Rev, change{"id": "family", "deleted": true}); !news.Full || news.get("g").Parent != home {
		t.Fatalf("ann hears %+v", news)
	}
	if david.sync(0).get("milk") == nil {
		t.Fatal("david lost something")
	}

	// Two lists that end up inside each other must not both vanish.
	ann.sync(0, change{"id": "family", "deleted": false})
	david.shareWith(ann, "ann", "paint")
	ann.sync(0, change{"id": "g", "parent": "family"}, change{"id": "family", "parent": "g"})
	if place := placeOf("g"); place != home {
		t.Fatalf("groceries are in %s", place)
	}
}

func TestSharingAPartAndThenAll(t *testing.T) {
	both, _ := signedIn(t, "david", "ann")
	david, ann := both[0], both[1]
	makeHouse(david)
	david.want("", "share", shareRequest{"milk", "ann"}) // one to-do, deep inside
	if got := ann.sync(0); got.Waiting != 1 {
		t.Fatalf("ann has %+v", got)
	}
	// Before she adds it, she gets all of House. Nothing is waiting any more.
	david.shareWith(ann, "ann", "house")
	if got := ann.sync(0); got.Waiting != 0 || got.get("milk").Parent != "g" {
		t.Fatalf("ann has %+v", got)
	}
	// Without House she can still add the milk, and check it off.
	david.want("", "unshare", shareRequest{"house", "ann"})
	ann.want("", "add", addRequest{"milk"})
	got := ann.sync(0, change{"id": "milk", "doneAt": 5})
	if got.titles() != "Milk, To-Do" || got.get("milk").DoneAt != 5 {
		t.Fatalf("ann has %+v", got)
	}
	// But deleting it is up to David now.
	ann.sync(0, change{"id": "milk", "deleted": true})
	if david.sync(0).get("milk") == nil {
		t.Fatal("ann deleted the milk")
	}
}

func TestAnItemCantBeInsideItself(t *testing.T) {
	browsers, _ := signedIn(t, "david")
	david := browsers[0]
	home := makeHouse(david)
	// Two phones that were offline: one move each, and together they make a loop.
	david.sync(0, change{"id": "gifts", "parent": "paint"})
	got := david.sync(0, change{"id": "house", "parent": "gifts"}, change{"id": "g", "parent": "g"})
	if got.get("house").Parent != home || got.get("gifts").Parent != "paint" || got.get("g").Parent != "house" {
		t.Fatalf("got %+v", got)
	}
	parent := "blue"
	for i := range maxDepth + 5 {
		id := fmt.Sprint("deep-", i)
		david.sync(0, newItem(id, parent, id))
		parent = id
	}
	if got = david.sync(0); got.get("deep-40") == nil || got.get(parent) != nil {
		t.Fatal("the limit on depth")
	}
}

func TestSameNameButDifferentCodes(t *testing.T) {
	three, s := signedIn(t, "david", "ann", "bob")
	ann := three[1]
	for name, b := range map[string]*browser{"david": three[0], "bob": three[2]} {
		b.sync(0, newList("from-"+name, b.home(), "Groceries"))
		b.want("", "share", shareRequest{"from-" + name, "ann"})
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
	if _, err := s.db.Exec("UPDATE items SET code = ? WHERE id = ?", found[0].Code, found[1].ID); err == nil {
		t.Fatal("two lists have the same code")
	}
}

// Upgrades. Each test builds a database the way an old version of the app left it,
// then opens it.

func oldDatabase(t *testing.T, commands string) string {
	t.Helper()
	dir := t.TempDir()
	old, err := sql.Open("sqlite", databasePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err := old.Exec(commands); err != nil {
		t.Fatal(err)
	}
	return dir
}

// everything lists what a person has, such as "To-Do/Milk", in the page's order.
func everything(t *testing.T, s *store, userID int64) []string {
	t.Helper()
	got, err := s.sync(userID, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got.items, func(a, b item) int {
		if a.Position < b.Position {
			return -1
		}
		return 1
	})
	var lines []string
	for _, list := range got.items {
		if list.Parent != got.home {
			continue
		}
		lines = append(lines, list.Title+" ("+list.NewItems+")")
		for _, i := range got.items {
			if i.Parent == list.ID {
				line := list.Title + "/" + i.Title + " (" + i.WhenDone + ")"
				if i.DoneAt > 0 {
					line += " done"
				}
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func checkEverything(t *testing.T, s *store, userID int64, want ...string) {
	t.Helper()
	if got := everything(t, s, userID); !slices.Equal(got, want) {
		t.Fatalf("person %d has\n%s", userID, strings.Join(got, "\n"))
	}
}

func TestUpgradeFromOneListEach(t *testing.T) {
	dir := oldDatabase(t, createVersion1+`
		INSERT INTO users VALUES (1, 'david', 'x', ''), (2, 'ann', 'x', ''), (3, 'new', 'x', '');
		INSERT INTO items VALUES (1, 'a', 'Milk', 0, 0, 100, 1), (1, 'b', 'Bread', 1, 0, 200, 7),
			(1, 'c', '', 0, 1, 300, 8), (2, 'a', 'Call David', 0, 0, 400, 3);`)

	for range 2 { // opening it a second time must change nothing
		s, err := openStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		// 8 was David's newest change, and he must get everything again.
		if got, err := s.sync(1, 8, nil); err != nil || !got.full {
			t.Fatal(got, err)
		}
		checkEverything(t, s, 1, "To-Do (done)", "To-Do/Bread (done) done", "To-Do/Milk (done)")
		// Both had an item with the id "a".
		checkEverything(t, s, 2, "To-Do (done)", "To-Do/Call David (done)")
		checkEverything(t, s, 3, "To-Do (done)")
		s.close()
	}

	copies, _ := filepath.Glob(filepath.Join(dir, "before-version-6-*.sqlite3"))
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

func TestUpgradeFromUnsharedLists(t *testing.T) {
	dir := oldDatabase(t, createVersion1+upgradeToVersion2+`
		INSERT INTO users VALUES (1, 'david', 'x', ''), (2, 'ann', 'x', '');
		INSERT INTO lists VALUES ('d', 'Groceries', 1, 0, 5, 3), ('gone', '', 0, 1, 6, 4), ('a', 'Ann', 0, 0, 7, 9);
		INSERT INTO members VALUES (1, 'd'), (1, 'gone'), (2, 'a');
		INSERT INTO items VALUES ('d', 'i', 'Milk', 0, 0, 100, 8);`)
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	checkEverything(t, s, 1, "Groceries (delete)", "Groceries/Milk (delete)")
	checkEverything(t, s, 2, "Ann (done)")
}

func TestUpgradeFromSharedLists(t *testing.T) {
	dir := oldDatabase(t, createVersion1+upgradeToVersion2+upgradeToVersion3+`
		INSERT INTO users VALUES (1, 'david', 'x', ''), (2, 'ann', 'x', ''), (3, 'bob', 'x', '');
		INSERT INTO lists VALUES ('todo', 'To-Do', 0, 0, 1, 1, NULL), ('g', 'Groceries', 1, 0, 5, 3, 'KQ4M-X7RP'),
			('gone', '', 0, 1, 6, 4, 'AAAA-BBBB'), ('a', 'Ann', 0, 0, 7, 9, NULL), ('b', 'Bob', 0, 0, 8, 9, NULL);
		INSERT INTO members VALUES (1, 'todo', 'owner', 0), (1, 'g', 'owner', 0), (2, 'g', 'member', 12), (3, 'g', 'invited', 13),
			(1, 'gone', 'owner', 0), (2, 'gone', 'member', 0), (2, 'a', 'owner', 0), (3, 'b', 'owner', 0);
		INSERT INTO items VALUES ('g', 'milk', 'Milk', 0, 0, 100, 8, '{"x":1}'), ('g', 'eggs', 'Eggs', 0, 0, 200, 9, '{}'),
			('g', 'old', '', 0, 1, 300, 10, '{}'), ('a', 'g', 'Same id as a list', 1, 0, 100, 11, '{}');`)
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	checkEverything(t, s, 1, "To-Do (done)", "Groceries (delete)", "Groceries/Eggs (delete)", "Groceries/Milk (delete)")
	checkEverything(t, s, 2, "Groceries (delete)", "Groceries/Eggs (delete)", "Groceries/Milk (delete)", "Ann (done)", "Ann/Same id as a list (done) done")
	checkEverything(t, s, 3, "Bob (done)")
	if found, err := s.find(3, "kq4mx7rp"); err != nil || len(found) != 1 || found[0].Owner != "david" || found[0].Added {
		t.Fatalf("bob finds %+v, %v", found, err)
	}
	got, err := s.sync(1, 13, nil)
	if err != nil || !got.full || got.rev != 14 {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, i := range got.items {
		if i.ID == "g" && !slices.Equal(i.People, []sharedWith{{"ann", "david"}, {"bob", "david"}}) {
			t.Fatalf("shared with %v", i.People)
		}
		if i.ID == "milk" && (string(i.Extra) != `{"x":1}` || i.Created != 100) {
			t.Fatalf("milk is %+v", i)
		}
	}
	// SQLite checks that no row points at something that isn't there.
	rows, err := s.db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("the upgrade left a row that points nowhere")
	}
}

func TestUpgradeToColors(t *testing.T) {
	dir := oldDatabase(t, createVersion1+upgradeToVersion2+upgradeToVersion3+upgradeToVersion4+upgradeToVersion5+`
		INSERT INTO users (id, name, password, code_hash) VALUES (1, 'david', 'x', '');
		INSERT INTO items VALUES
			('home', NULL, 0, 1, 'Home', '', '', 'none', 0, '', 0, 0, 'none', 0, '{}', NULL, 1),
			('g', 'home', 0, 1, 'Groceries', 'sub', 'note', 'none', 0, '2027-01-15', 5, 0, 'delete', 1, '{"x":1}', 'KQ4M-X7RP', 2),
			('milk', 'g', 0, 1, 'Milk', '', '', 'delete', 7, '', 6, 0, 'done', 0, '{}', NULL, 3);
		INSERT INTO shares VALUES (1, 'home', 'owner', 1, NULL, 0);`)
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	checkEverything(t, s, 1, "Groceries (delete)", "Groceries/Milk (delete) done")
	got, err := s.sync(1, 1, nil) // a browser that has seen change 1
	if err != nil || got.full || len(got.items) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	want := item{ID: "g", Parent: "home", Title: "Groceries", Subtitle: "sub", Note: "note", WhenDone: "none",
		Due: "2027-01-15", Created: 5, NewItems: "delete", ShowSubtitles: true, Extra: json.RawMessage(`{"x":1}`),
		Owner: "david", Code: "KQ4M-X7RP", People: []sharedWith{}, ownerID: 1}
	if !reflect.DeepEqual(got.items[0], want) {
		t.Fatalf("got %+v", got.items[0])
	}
}
