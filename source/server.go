package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	cookieName  = "todo_session"
	maxBody     = 3_000_000 // bytes in one request, enough for maxChanges full items
	maxChanges  = 200       // changed items in one request
	maxFailures = 10        // wrong passwords allowed per address in failureWindow

	failureWindow = 15 * time.Minute
)

// The next line makes the compiler copy the web folder into the program.
//
//go:embed web
var webFiles embed.FS

// What the id of an item looks like.
var validID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// server holds what the request handlers below need.
type server struct {
	store    *store
	people   *people
	failures failures
	bell     bell // rings when something changes, see live.go
	// True when Apache or another web server receives the visits, handles HTTPS
	// and passes them on to this program.
	behindProxy bool
	// Checked when a name is unknown, so timing doesn't reveal which names exist.
	decoyHash string
}

// newHandler decides which function answers which address.
func newHandler(st *store, p *people, behindProxy bool) (http.Handler, error) {
	pages, err := fs.Sub(webFiles, "web")
	if err != nil {
		return nil, err
	}
	s := &server{
		store:       st,
		people:      p,
		behindProxy: behindProxy,
		decoyHash:   hashPassword(rand.Text()),
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(pages))
	mux.HandleFunc("POST /api/sign-in", s.signIn)
	mux.HandleFunc("POST /api/first-sign-in", s.firstSignIn)
	mux.HandleFunc("POST /api/sign-out", s.signOut)
	mux.HandleFunc("POST /api/sync", s.sync)
	mux.HandleFunc("GET /api/live", s.live)
	mux.HandleFunc("POST /api/share", s.share)
	mux.HandleFunc("POST /api/unshare", s.unshare)
	mux.HandleFunc("POST /api/find", s.find)
	mux.HandleFunc("POST /api/add", s.add)
	// Refuses requests that other web sites try to make in the visitor's name.
	protected := http.NewCrossOriginProtection().Handler(mux)
	return addHeaders(protected), nil
}

// addHeaders returns a handler that sets safety headers, then calls next.
func addHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy",
			"default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// Reading requests and sending replies

// readJSON fills in the struct that `into` points to from the request. If it
// can't, it sends an error reply and returns false.
func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" {
		sendError(w, http.StatusBadRequest, "bad_request")
		return false
	}
	body := http.MaxBytesReader(w, r.Body, maxBody)
	if err := json.NewDecoder(body).Decode(into); err != nil {
		sendError(w, http.StatusBadRequest, "bad_request")
		return false
	}
	return true
}

func sendJSON(w http.ResponseWriter, status int, reply any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(reply)
}

type errorReply struct {
	Error string `json:"error"`
}

// sendError sends a short code. app.js turns it into words, see PROBLEMS there.
func sendError(w http.ResponseWriter, status int, code string) {
	sendJSON(w, status, errorReply{Error: code})
}

// sendServerError is for faults of ours. Details go to the log, not the visitor.
func sendServerError(w http.ResponseWriter, err error) {
	log.Print("Error: ", err)
	sendError(w, http.StatusInternalServerError, "server_error")
}

// Signing in and out

type signInRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

type signInReply struct {
	User string `json:"user"`
}

func (s *server) signIn(w http.ResponseWriter, r *http.Request) {
	var request signInRequest
	if !readJSON(w, r, &request) {
		return
	}
	// Counted before the slow check, so parallel guesses can't slip past the limit.
	if !s.failures.allow(s.visitor(r), time.Now()) {
		sendError(w, http.StatusTooManyRequests, "too_many_tries")
		return
	}

	name := strings.TrimSpace(request.Name)
	found, listed, err := s.people.find(name)
	if err != nil {
		sendServerError(w, err)
		return
	}
	account, err := s.store.userByName(name)
	hasAccount := err == nil
	if err != nil && !errors.Is(err, errNoUser) {
		sendServerError(w, err)
		return
	}
	if listed && found.mustUseCode(account) {
		sendError(w, http.StatusUnauthorized, "new_code")
		return
	}

	allowed := listed && hasAccount
	stored := s.decoyHash
	if allowed {
		stored = account.password
	}
	matches := len(request.Password) <= maxPassword && passwordMatches(request.Password, stored)
	if !matches || !allowed {
		sendError(w, http.StatusForbidden, "wrong_password")
		return
	}
	s.startSession(w, r, account)
}

type firstSignInRequest struct {
	Name     string `json:"name"`
	Code     string `json:"code"`
	Password string `json:"password"`
}

// firstSignIn sets the password for a listed person who has none yet, or who
// has a new setup code.
func (s *server) firstSignIn(w http.ResponseWriter, r *http.Request) {
	var request firstSignInRequest
	if !readJSON(w, r, &request) {
		return
	}
	if utf8.RuneCountInString(request.Password) < minPassword {
		sendError(w, http.StatusBadRequest, "short_password")
		return
	}
	if len(request.Password) > maxPassword {
		sendError(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !s.failures.allow(s.visitor(r), time.Now()) {
		sendError(w, http.StatusTooManyRequests, "too_many_tries")
		return
	}

	found, listed, err := s.people.find(strings.TrimSpace(request.Name))
	if err != nil {
		sendServerError(w, err)
		return
	}
	if !listed || !found.codeMatches(request.Code) {
		sendError(w, http.StatusForbidden, "cannot_set_up")
		return
	}
	claimed, err := s.store.claim(found.name, hashPassword(request.Password), found.codeHash())
	if err != nil {
		sendServerError(w, err)
		return
	}
	if !claimed {
		sendError(w, http.StatusForbidden, "cannot_set_up")
		return
	}
	account, err := s.store.userByName(found.name)
	if err != nil {
		sendServerError(w, err)
		return
	}
	s.startSession(w, r, account)
}

func (s *server) startSession(w http.ResponseWriter, r *http.Request, account user) {
	token := rand.Text()
	if err := s.store.addSession(token, account.id, time.Now()); err != nil {
		sendServerError(w, err)
		return
	}
	s.failures.clear(s.visitor(r))
	s.setCookie(w, r, token, int(sessionLength.Seconds()))
	sendJSON(w, http.StatusOK, signInReply{User: account.name})
}

func (s *server) signOut(w http.ResponseWriter, r *http.Request) {
	// No fields are needed, but reading it checks that the request came from the app.
	var request struct{}
	if !readJSON(w, r, &request) {
		return
	}
	if err := s.store.removeSession(sessionToken(r)); err != nil {
		sendServerError(w, err)
		return
	}
	s.setCookie(w, r, "", -1)
	sendJSON(w, http.StatusOK, request)
}

func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (s *server) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true, // JavaScript can't read it
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil || s.behindProxy, // with https, never send it over plain http
	})
}

// signedIn finds out who sent a request. If nobody is signed in, it sends an
// error reply and returns false.
func (s *server) signedIn(w http.ResponseWriter, r *http.Request) (user, bool) {
	account, err := s.store.userBySession(sessionToken(r), time.Now())
	if errors.Is(err, errNoUser) {
		sendError(w, http.StatusUnauthorized, "signed_out")
		return account, false
	}
	if err != nil {
		sendServerError(w, err)
		return account, false
	}
	// Checked every time, so an edit to users.txt works at once.
	found, listed, err := s.people.find(account.name)
	if err != nil {
		sendServerError(w, err)
		return account, false
	}
	if !listed {
		sendError(w, http.StatusUnauthorized, "signed_out")
		return account, false
	}
	if found.mustUseCode(account) {
		sendError(w, http.StatusUnauthorized, "new_code")
		return account, false
	}
	return account, true
}

// Syncing items

// pageVersion goes up when a page from before can't talk to this server any more.
// It is also in app.js.
const pageVersion = 5

type syncRequest struct {
	Page  int    `json:"page"`  // the page's version
	User  string `json:"user"`  // who the browser thinks is signed in, if anyone
	Since int64  `json:"since"` // the newest change the browser has
	// Each one is an item's id with the fields that changed.
	Changes []json.RawMessage `json:"changes"`
}

type syncReply struct {
	User    string `json:"user"`
	Rev     int64  `json:"rev"`
	Home    string `json:"home"` // the id of this person's top item
	Full    bool   `json:"full"` // items is everything, and not only what is new
	Items   []item `json:"items"`
	Waiting int    `json:"waiting"` // shared lists they haven't added yet
}

func (s *server) sync(w http.ResponseWriter, r *http.Request) {
	var request syncRequest
	if !readJSON(w, r, &request) {
		return
	}
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	if request.Page != pageVersion {
		// The page keeps its changes, and sends them once it has been reloaded.
		sendError(w, http.StatusConflict, "old_page")
		return
	}
	if request.User != "" && request.User != account.name {
		sendError(w, http.StatusConflict, "other_user")
		return
	}
	if !changesAreValid(request.Changes) {
		sendError(w, http.StatusBadRequest, "bad_request")
		return
	}

	newer, err := s.store.sync(account.id, request.Since, request.Changes)
	if err != nil {
		sendServerError(w, err)
		return
	}
	if len(request.Changes) > 0 {
		s.bell.ring()
	}
	sendJSON(w, http.StatusOK, syncReply{
		User:    account.name,
		Rev:     newer.rev,
		Home:    newer.home,
		Full:    newer.full,
		Items:   newer.items,
		Waiting: newer.waiting,
	})
}

// changesAreValid tries each change on an item that has nothing wrong with it. If
// the result has, then so does the change.
func changesAreValid(changes []json.RawMessage) bool {
	if len(changes) > maxChanges {
		return false
	}
	for _, change := range changes {
		good := emptyItem("")
		good.Parent, good.Title = "x", "x"
		result, err := withChange(good, change)
		if err != nil || !result.isValid() {
			return false
		}
	}
	return true
}

// textLength counts the way browsers do for maxlength: characters above 0xFFFF,
// such as most emoji, count as two.
func textLength(text string) int {
	n := 0
	for _, char := range text {
		n++
		if char > 0xFFFF {
			n++
		}
	}
	return n
}

// Sharing lists

// shareRequest is for both share and unshare.
type shareRequest struct {
	List string `json:"list"` // the id of the list, or of any other item
	Name string `json:"name"` // the other person
}

func (s *server) share(w http.ResponseWriter, r *http.Request) {
	var request shareRequest
	if !readJSON(w, r, &request) {
		return
	}
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(request.Name)
	_, listed, err := s.people.find(name)
	if err != nil {
		sendServerError(w, err)
		return
	}
	other, err := s.store.userByName(name)
	if errors.Is(err, errNoUser) || !listed {
		sendError(w, http.StatusNotFound, "unknown_person")
		return
	}
	if err != nil {
		sendServerError(w, err)
		return
	}
	if other.id == account.id {
		sendError(w, http.StatusBadRequest, "own_name")
		return
	}
	s.sendResult(w, s.store.share(account.id, request.List, other.id))
}

// unshare also works for people who are no longer in users.txt.
func (s *server) unshare(w http.ResponseWriter, r *http.Request) {
	var request shareRequest
	if !readJSON(w, r, &request) {
		return
	}
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	other, err := s.store.userByName(request.Name)
	if errors.Is(err, errNoUser) {
		sendError(w, http.StatusNotFound, "unknown_person")
		return
	}
	if err != nil {
		sendServerError(w, err)
		return
	}
	s.sendResult(w, s.store.unshare(account.id, request.List, other.id))
}

type addRequest struct {
	List string `json:"list"`
}

func (s *server) add(w http.ResponseWriter, r *http.Request) {
	var request addRequest
	if !readJSON(w, r, &request) {
		return
	}
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	s.sendResult(w, s.store.add(account.id, request.List))
}

// sendResult replies to a request that has nothing to send back but "it worked".
// If it did, everyone's pages hear that something changed.
func (s *server) sendResult(w http.ResponseWriter, err error) {
	if errors.Is(err, errNotAllowed) {
		// The same reply whether the list exists or not, so that nobody can find
		// out about lists that aren't shared with them.
		sendError(w, http.StatusNotFound, "no_list")
		return
	}
	if err != nil {
		sendServerError(w, err)
		return
	}
	s.bell.ring()
	sendJSON(w, http.StatusOK, struct{}{})
}

type findRequest struct {
	Text string `json:"text"` // part of a name, or a whole code
}

type findReply struct {
	Lists []foundList `json:"lists"`
}

func (s *server) find(w http.ResponseWriter, r *http.Request) {
	var request findRequest
	if !readJSON(w, r, &request) {
		return
	}
	account, ok := s.signedIn(w, r)
	if !ok {
		return
	}
	found, err := s.store.find(account.id, request.Text)
	if err != nil {
		sendServerError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, findReply{Lists: found})
}

// Limiting password guesses

// visitor is the caller's address. One IPv6 customer usually has a whole /64.
func (s *server) visitor(r *http.Request) string {
	caller := r.RemoteAddr
	if from, err := netip.ParseAddrPort(caller); err == nil {
		caller = from.Addr().String()
	}
	if forwarded := r.Header.Get("X-Forwarded-For"); s.behindProxy && forwarded != "" {
		// Every visit comes from the proxy, which adds the real address to the end
		// of this list. Anything before the last comma could be made up.
		caller = strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:])
	}
	address, err := netip.ParseAddr(caller)
	if err != nil {
		return caller
	}
	address = address.Unmap().WithZone("")
	if address.Is6() {
		network, _ := address.Prefix(64)
		return network.String()
	}
	return address.String()
}

// failures counts recent wrong passwords for each address. Requests run at the
// same time as each other, so the mutex lets only one use the map at once.
type failures struct {
	mu    sync.Mutex
	since time.Time
	count map[string]int
}

func (f *failures) allow(address string, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.count == nil || now.Sub(f.since) > failureWindow {
		f.since = now
		f.count = map[string]int{}
	}
	f.count[address]++
	return f.count[address] <= maxFailures
}

func (f *failures) clear(address string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.count, address)
}
