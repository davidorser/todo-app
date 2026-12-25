package main

import (
	"crypto/subtle"
	"errors"
	"io/fs"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const peopleTemplate = `# People who may use the to-do app, one name on each line.
# Changes take effect as soon as you save this file.
#
# Each person chooses a password the first time they sign in. After a name you
# can put a one-time setup code, which they must type that first time. Without a
# code, anyone who guesses the name could sign in first and take the account.
#
# To make someone choose a new password, change their code or add one. Their old
# password stops working and they are signed out, but their list is kept.
#
# Names can use letters a-z, digits and . _ @ -
# Example, without the # in front:
#
# sam  maple-river-4827
`

var personName = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,60}$`)

type person struct {
	name string
	code string // empty when no setup code is needed
}

// people is the list of who may use the app, read from a text file.
type people struct {
	path string

	mu       sync.Mutex
	list     map[string]person // by lower-case name
	modified time.Time
	size     int64
}

// createPeopleFile writes the starting file, readable only by its owner
// because it can hold setup codes. It leaves an existing file alone.
func createPeopleFile(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := file.WriteString(peopleTemplate); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// find looks a name up, reading the file again if it has changed. If the file
// can't be read it returns an error, so nobody gets in by accident.
func (p *people) find(name string) (person, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.refresh(); err != nil {
		return person{}, false, err
	}
	found, ok := p.list[strings.ToLower(name)]
	return found, ok, nil
}

func (p *people) count() (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	err := p.refresh()
	return len(p.list), err
}

func (p *people) refresh() error {
	info, err := os.Stat(p.path)
	if err != nil {
		return err
	}
	if p.list != nil && info.ModTime().Equal(p.modified) && info.Size() == p.size {
		return nil
	}
	content, err := os.ReadFile(p.path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 != 0 {
		log.Printf("Other accounts on this computer can read %s. To stop that: chmod 600 %s", p.path, p.path)
	}
	p.list = parsePeople(string(content))
	p.modified, p.size = info.ModTime(), info.Size()
	return nil
}

func parsePeople(content string) map[string]person {
	list := map[string]person{}
	for i, line := range strings.Split(strings.TrimPrefix(content, "\uFEFF"), "\n") {
		var fields []string
		for _, field := range strings.Fields(line) {
			if strings.HasPrefix(field, "#") {
				break
			}
			fields = append(fields, field)
		}
		if len(fields) == 0 {
			continue
		}
		key := strings.ToLower(fields[0])
		if _, repeated := list[key]; repeated || len(fields) > 2 || !personName.MatchString(fields[0]) {
			// The line itself is not logged, because it may hold a setup code.
			log.Printf("Ignoring line %d of the people file. It needs one new name, then at most one setup code without spaces.", i+1)
			continue
		}
		found := person{name: fields[0]}
		if len(fields) == 2 {
			found.code = fields[1]
		}
		list[key] = found
	}
	return list
}

func (p person) codeMatches(code string) bool {
	return p.code == "" || subtle.ConstantTimeCompare([]byte(p.code), []byte(strings.TrimSpace(code))) == 1
}

func (p person) codeHash() string {
	if p.code == "" {
		return ""
	}
	return hashSecret(p.code)
}

// mustUseCode reports whether the file has a setup code that this person hasn't
// used yet, which is also how an old password is made to stop working.
// Taking a code out of the file changes nothing.
func (p person) mustUseCode(account user) bool {
	return p.code != "" && p.codeHash() != account.codeHash
}
