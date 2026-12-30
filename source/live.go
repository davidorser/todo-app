package main

import (
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"
)

// Telling every open page at once that something has changed.
//
// Each page keeps one request to /api/live open, and the server never finishes its
// reply. It adds a line to it whenever something changes. Browsers have this built
// in, under the name EventSource or "server-sent events". The line only holds the
// number of the newest change. A page that doesn't have that change yet asks for it
// with a normal sync, so all rules about who may see what stay in one place.

// How often a page hears something even if nothing changed. A page that hears
// nothing for longer than this knows that its connection is dead, see SILENCE_MS in
// app.js.
const beatEvery = 5 * time.Second

// bell wakes up everyone who is listening. Each listener has a channel of its own.
// The empty struct takes no memory: the channels carry no data, only "wake up".
type bell struct {
	mu        sync.Mutex
	listeners map[chan struct{}]bool
}

func (b *bell) listen() chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.listeners == nil {
		b.listeners = map[chan struct{}]bool{}
	}
	listener := make(chan struct{}, 1) // it has room for one message
	b.listeners[listener] = true
	return listener
}

func (b *bell) stop(listener chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.listeners, listener)
}

func (b *bell) ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for listener := range b.listeners {
		// With a default, select doesn't wait. If the channel is full, that listener
		// hasn't woken up yet since the last ring, and one wake-up is enough.
		select {
		case listener <- struct{}{}:
		default:
		}
	}
}

// live answers /api/live. It runs for as long as the page keeps the connection open.
func (s *server) live(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.signedIn(w, r); !ok {
		return
	}
	// Listen before looking up the number, so that no change can slip in between.
	listener := s.bell.listen()
	defer s.bell.stop(listener)
	beat := time.NewTicker(beatEvery) // sends to its channel, beat.C, at every tick
	defer beat.Stop()

	w.Header().Set("Content-Type", "text/event-stream")
	// "Vary: *" keeps the service worker of versions before 7 from trying to store
	// this reply, which would never end.
	w.Header().Set("Vary", "*")
	// main.go limits how long a request may take. This one has no end, so it gets a
	// new limit for each line instead.
	connection := http.NewResponseController(w)
	connection.SetReadDeadline(time.Time{}) // the zero time means no limit

	fmt.Fprint(w, "retry: 1000\n") // after a lost connection, try again in 1000 ms
	for {
		rev, err := s.store.newestRev()
		if err != nil {
			log.Print("Error: ", err)
			return
		}
		connection.SetWriteDeadline(time.Now().Add(10 * time.Second))
		fmt.Fprintf(w, "data: %d\n\n", rev) // an empty line ends each message
		// Go collects output before it sends it. Flush sends it now.
		if err := connection.Flush(); err != nil {
			return
		}
		select { // waits for whichever comes first
		case <-listener:
		case <-beat.C:
		case <-r.Context().Done(): // the page is gone, or the server is stopping
			return
		}
	}
}
