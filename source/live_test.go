package main

import (
	"bufio"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// openLive opens /api/live and returns a channel with the numbers that arrive.
func (b *browser) openLive() chan string {
	b.t.Helper()
	response, err := b.client.Get(b.url + "/api/live")
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { response.Body.Close() })
	if response.StatusCode != http.StatusOK {
		b.t.Fatalf("live: %d", response.StatusCode)
	}
	numbers := make(chan string, 100)
	go func() {
		lines := bufio.NewScanner(response.Body)
		for lines.Scan() {
			if number, found := strings.CutPrefix(lines.Text(), "data: "); found {
				numbers <- number
			}
		}
	}()
	return numbers
}

// wantSignal checks that a number arrives within a second.
func wantSignal(t *testing.T, numbers chan string, want int64) {
	t.Helper()
	select {
	case got := <-numbers:
		if got != fmt.Sprint(want) {
			t.Fatalf("got a signal for change %s, want %d", got, want)
		}
	case <-time.After(time.Second):
		t.Fatalf("no signal for change %d within a second", want)
	}
}

func TestChangesAreSignalledAtOnce(t *testing.T) {
	people, _ := signedIn(t, "david", "ann")
	david, ann := people[0], people[1]
	list := david.firstList()
	ann.firstList()
	now := ann.sync(0).Rev

	numbers := ann.openLive()
	wantSignal(t, numbers, now) // the first one comes without a change

	got := david.sync(now, newItem("milk", list, "Milk"))
	wantSignal(t, numbers, got.Rev)

	// Sharing and adding a list are signalled too.
	david.want("", "share", shareRequest{List: list, Name: "ann"})
	wantSignal(t, numbers, got.Rev+1)
	ann.want("", "add", addRequest{List: list})
	wantSignal(t, numbers, got.Rev+2)

	// Only asking for news is no change, so nobody should be woken up for it.
	david.sync(0)
	select {
	case number := <-numbers:
		t.Fatalf("a signal for change %s, but nothing changed", number)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestSignalsNeedASignIn(t *testing.T) {
	web, _, _ := newTestServer(t, "david")
	response, err := http.Get(web.URL + "/api/live")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("got %d, want 401", response.StatusCode)
	}
}
