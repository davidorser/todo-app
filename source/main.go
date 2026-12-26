// A small to-do web app: one program that serves the pages, handles sign-in
// and keeps every list in one SQLite file. It needs no other software.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/acme/autocert"
)

const usage = `Usage:
  todo serve [-addr :8080]                          run the web app
             [-domain NAME | -cert FILE -key FILE]  ... with https
  todo stop                                         stop the running web app
  todo backup FILE                                  save a copy of the database

The people who may sign in are listed in users.txt, next to this program. The
database is kept in a folder called "data", also next to this program. To keep
them somewhere else, add -users FILE to serve, and -data FOLDER to any command
(before the backup's FILE).

With -domain, the app gets a free certificate for that name from Let's Encrypt
and renews it. Port 443 of that name must lead to this program.
`

func main() {
	log.SetFlags(log.LstdFlags)
	if err := run(os.Args[1:]); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "todo:", err)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	dataDir := flags.String("data", besideProgram("data"), "")
	address := ":8080"
	var domain, cert, key, usersFile string
	values := 1
	switch command {
	case "serve":
		flags.StringVar(&address, "addr", address, "")
		flags.StringVar(&usersFile, "users", besideProgram("users.txt"), "")
		flags.StringVar(&domain, "domain", "", "")
		flags.StringVar(&cert, "cert", "", "")
		flags.StringVar(&key, "key", "", "")
		values = 0
	case "stop":
		values = 0
	case "backup":
	case "help", "-h", "-help", "--help":
		fmt.Print(usage)
		return nil
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", command)
	}
	if err := flags.Parse(args[1:]); err != nil {
		return flag.ErrHelp
	}
	if flags.NArg() != values {
		flags.Usage()
		return flag.ErrHelp
	}

	switch command {
	case "serve":
		return serve(*dataDir, usersFile, address, domain, cert, key)
	case "stop":
		return stop(*dataDir)
	}
	s, err := openStore(*dataDir)
	if err != nil {
		return err
	}
	defer s.close()
	if err := s.backup(flags.Arg(0)); err != nil {
		return err
	}
	fmt.Println("Saved a copy to", flags.Arg(0))
	return nil
}

func besideProgram(name string) string {
	program, err := os.Executable()
	if err != nil {
		return name
	}
	return filepath.Join(filepath.Dir(program), name)
}

func serve(dataDir, usersFile, address, domain, cert, key string) error {
	if (cert == "") != (key == "") {
		return errors.New("-cert and -key must be used together")
	}
	if domain != "" && cert != "" {
		return errors.New("use either -domain or -cert and -key, not both")
	}
	s, err := openStore(dataDir)
	if err != nil {
		return err
	}
	defer s.close()

	lock, running, err := takeLock(dataDir)
	if err != nil {
		return err
	}
	if running {
		// Not an error, so cron can try every minute without filling the log.
		fmt.Println("Already running.")
		return nil
	}
	defer lock.Close()

	if err := createPeopleFile(usersFile); err != nil {
		return err
	}
	allowed := &people{path: usersFile}
	listed, err := allowed.count()
	if err != nil {
		return err
	}
	handler, err := newHandler(s, allowed)
	if err != nil {
		return err
	}
	web := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	scheme := "http"
	if domain != "" {
		scheme = "https"
		web.TLSConfig = automaticCertificate(dataDir, domain).TLSConfig()
	}
	if cert != "" {
		scheme = "https"
		pair := &certificate{certFile: cert, keyFile: key}
		if _, err := pair.get(nil); err != nil {
			return err
		}
		web.TLSConfig = &tls.Config{GetCertificate: pair.get}
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	if domain != "" {
		log.Printf("Running on port %s. Open https://%s/", port, domain)
	} else {
		log.Printf("Running on port %s. On this computer, open %s://localhost:%s/", port, scheme, port)
	}
	if listed == 0 {
		log.Printf("Nobody can sign in yet. Add names to %s", usersFile)
	}

	// Two things can end the program: a stop signal, or the web server failing.
	// Each arrives on its own channel, and select waits for whichever is first.
	stopSignal := make(chan os.Signal, 1)
	signal.Notify(stopSignal, os.Interrupt, syscall.SIGTERM)
	failed := make(chan error, 1)
	go func() {
		if web.TLSConfig != nil {
			failed <- web.ServeTLS(listener, "", "")
		} else {
			failed <- web.Serve(listener)
		}
	}()
	select {
	case err := <-failed:
		return err
	case <-stopSignal:
	}
	log.Print("Stopping.")
	// Give requests that are being answered up to 10 seconds to finish.
	limit, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return web.Shutdown(limit)
}

// takeLock makes sure only one server uses a data folder. The system drops the
// lock when the program ends for any reason, so a crash can't leave it behind.
func takeLock(dataDir string) (lock *os.File, running bool, err error) {
	lock, err = os.OpenFile(filepath.Join(dataDir, "running"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return lock, true, nil
	}
	if err == nil {
		err = lock.Truncate(0)
	}
	if err == nil {
		_, err = lock.WriteAt([]byte(strconv.Itoa(os.Getpid())), 0)
	}
	if err != nil {
		lock.Close()
		return nil, false, err
	}
	return lock, false, nil
}

func stop(dataDir string) error {
	if _, err := os.Stat(databasePath(dataDir)); err != nil {
		return err
	}
	for tries := 0; ; tries++ {
		lock, running, err := takeLock(dataDir)
		if err != nil {
			return err
		}
		if !running {
			lock.Close()
			if tries == 0 {
				fmt.Println("It was not running.")
			} else {
				fmt.Println("Stopped.")
			}
			return nil
		}
		if tries == 0 {
			content, err := io.ReadAll(lock)
			if err != nil {
				return err
			}
			pid, err := strconv.Atoi(string(content))
			if err != nil || pid <= 1 {
				return errors.New("can't tell which process is running")
			}
			if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
				return err
			}
		}
		lock.Close()
		if tries == 120 {
			return errors.New("it is still running after 12 seconds")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// automaticCertificate gets a certificate from Let's Encrypt the first time
// someone visits, and renews it when a third of its life is left. Let's Encrypt
// checks that we own the name by connecting to port 443 of that name, where this
// same program gives the answer it expects.
func automaticCertificate(dataDir, domain string) *autocert.Manager {
	return &autocert.Manager{
		Prompt:     autocert.AcceptTOS, // agrees to the terms of Let's Encrypt
		HostPolicy: autocert.HostWhitelist(domain),
		Cache:      autocert.DirCache(filepath.Join(dataDir, "certificates")),
	}
}

// certificate reads the files again when they change, so a renewed
// certificate is picked up without a restart.
type certificate struct {
	certFile, keyFile string

	mu       sync.Mutex
	loaded   *tls.Certificate
	modified time.Time
}

func (c *certificate) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	info, err := os.Stat(c.certFile)
	if err == nil && (c.loaded == nil || !info.ModTime().Equal(c.modified)) {
		var pair tls.Certificate
		if pair, err = tls.LoadX509KeyPair(c.certFile, c.keyFile); err == nil {
			c.loaded, c.modified = &pair, info.ModTime()
		}
	}
	if c.loaded == nil {
		return nil, err
	}
	// A half-written renewal keeps the old certificate until the next try.
	return c.loaded, nil
}
