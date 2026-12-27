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
	maxBody     = 2_000_000 // bytes in one request
	maxChanges  = 200       // changed items in one request, and the same for lists
	maxText     = 500       // length of one to-do, see textLength
	maxListName = 60        // length of a list's name
	maxFailures = 10        // wrong passwords allowed per address in failureWindow

	failureWindow = 15 * time.Minute
)

// The next line makes the compiler copy the web folder into the program.
//
//go:embed web
var webFiles embed.FS

// What the ids of items and lists look like.
var validID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// server holds what the request handlers below need.
type server struct {
	store    *store
	people   *people
	failures failures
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

// Syncing lists

type syncRequest struct {
	User    string `json:"user"`    // who the browser thinks is signed in, if anyone
	Since   int64  `json:"since"`   // the newest revision the browser has
	Lists   []list `json:"lists"`   // changed lists
	Changes []item `json:"changes"` // changed items
}

type syncReply struct {
	User  string `json:"user"`
	Rev   int64  `json:"rev"`
	Lists []list `json:"lists"`
	Items []item `json:"items"`
}

func (s *server) sync(w http.ResponseWriter, r *http.Request) {
	var request syncRequest
	if !readJSON(w, r, &request) {
		return
	}
	account, err := s.store.userBySession(sessionToken(r), time.Now())
	if errors.Is(err, errNoUser) {
		sendError(w, http.StatusUnauthorized, "signed_out")
		return
	}
	if err != nil {
		sendServerError(w, err)
		return
	}
	// Checked every time, so an edit to users.txt works at once.
	found, listed, err := s.people.find(account.name)
	if err != nil {
		sendServerError(w, err)
		return
	}
	if !listed {
		sendError(w, http.StatusUnauthorized, "signed_out")
		return
	}
	if found.mustUseCode(account) {
		sendError(w, http.StatusUnauthorized, "new_code")
		return
	}
	if request.User != "" && request.User != account.name {
		sendError(w, http.StatusConflict, "other_user")
		return
	}
	if !listsAreValid(request.Lists) || !itemsAreValid(request.Changes) {
		sendError(w, http.StatusBadRequest, "bad_request")
		return
	}

	newer, err := s.store.sync(account.id, request.Since, request.Lists, request.Changes)
	if err != nil {
		sendServerError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, syncReply{User: account.name, Rev: newer.rev, Lists: newer.lists, Items: newer.items})
}

func listsAreValid(lists []list) bool {
	if len(lists) > maxChanges {
		return false
	}
	for _, change := range lists {
		if !validID.MatchString(change.ID) || textLength(change.Name) > maxListName || change.Created < 0 {
			return false
		}
		if strings.TrimSpace(change.Name) == "" && !change.Deleted {
			return false
		}
	}
	return true
}

func itemsAreValid(items []item) bool {
	if len(items) > maxChanges {
		return false
	}
	for _, change := range items {
		if !validID.MatchString(change.ID) || textLength(change.Text) > maxText || change.Created < 0 {
			return false
		}
		// An empty list means "wherever it is now", see saveItem.
		if change.List != "" && !validID.MatchString(change.List) {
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
