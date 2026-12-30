package main

import (
	"slices"
	"strings"
	"testing"
)

func TestTwoEditsOfOneNote(t *testing.T) {
	for name, test := range map[string]struct{ start, theirs, ours, want string }{
		"only us":               {"a\nb\nc", "a\nb\nc", "a\nB\nc", "a\nB\nc"},
		"first note":            {"", "", "a\nb", "a\nb"},
		"both the first note":   {"", "x", "y", "x\ny"},
		"different lines":       {"a\nb\nc\nd", "A\nb\nc\nd", "a\nb\nc\nD", "A\nb\nc\nD"},
		"they added above":      {"a\nb\nc\nd", "1\n2\n3\na\nb\nc\nd", "a\nb\nC\nd", "1\n2\n3\na\nb\nC\nd"},
		"they removed above":    {"1\n2\n3\na\nb\nc", "a\nb\nc", "1\n2\n3\na\nb\nc\nd", "a\nb\nc\nd"},
		"lines side by side":    {"a\nb\nc\nd", "a\nB\nc\nd", "a\nb\nC\nd", "a\nB\nC\nd"},
		"the same line":         {"a\nb\nc", "a\ntheirs\nc", "a\nours\nc", "a\ntheirs\nours\nc"},
		"the same change":       {"a\nb\nc", "a\nB\nc", "a\nB\nc", "a\nB\nc"},
		"both add at the end":   {"a", "a\nx", "a\ny", "a\ny\nx"},
		"we remove their line":  {"a\nb\nc", "a\nB\nc", "a\nc", "a\nB\nc"},
		"they emptied it":       {"a\nb", "", "a\nb\nc", "c"},
		"we empty it":           {"a\nb", "a\nb", "", ""},
		"the same line twice":   {"x\na\nx\nq\nx\na\nx", "1\nx\na\nx\nq\nx\na\nx", "x\na\nx\nq\nx\nb\nx", "1\nx\na\nx\nq\nx\nb\nx"},
		"one more of the same":  {"a", "a", "a\na", "a\na"},
		"one less of the same":  {"a\na\na", "a\na\na", "a\na", "a\na"},
		"letters of many bytes": {"é\n中\n🍸", "é\n中\n🍸\nx", "è\n中\n🍸", "è\n中\n🍸\nx"},
	} {
		if test.start == test.ours {
			t.Fatalf("%s: nothing changes", name)
		}
		edit := editBetween(test.start, test.ours)
		if !edit.isValid() {
			t.Errorf("%s: %+v isn't valid", name, edit)
		}
		got := edit.applyTo(test.theirs)
		if got != test.want {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
		// A browser that never got the reply sends the same edit again.
		if again := edit.applyTo(got); again != got && got != "" {
			t.Errorf("%s: the second time it made %q", name, again)
		}
	}
}

func TestNotesInTheDatabase(t *testing.T) {
	both, s := signedIn(t, "david", "ann")
	david, ann := both[0], both[1]
	long := strings.Repeat("a long line of a recipe\n", 400)
	david.sync(0, newList("r", david.home(), "Recipes"), change{"id": "chili", "parent": "r", "title": "Chili",
		"note": "beans\n" + long + "salt"})
	david.shareWith(ann, "ann", "r")

	// Both start from the same note, and neither has seen the other's change.
	rev := ann.sync(0).Rev
	david.sync(rev, change{"id": "chili", "noteEdit": noteEdit{0, []string{edge, "beans", "a long line of a recipe"},
		[]string{edge, "black beans", "onions", "a long line of a recipe"}}})
	got := ann.sync(rev, change{"id": "chili", "noteEdit": noteEdit{401, []string{"a long line of a recipe", "salt", edge},
		[]string{"a long line of a recipe", "pepper", edge}}}).get("chili")
	if got.Note != "black beans\nonions\n"+long+"pepper" {
		t.Fatalf("got %q", got.Note)
	}

	// The history has only the lines that changed.
	rows, err := s.db.Query("SELECT before, after FROM changes WHERE item_id = 'chili' ORDER BY number LIMIT 9 OFFSET 1")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var history []string
	for rows.Next() {
		var before, after string
		rows.Scan(&before, &after)
		history = append(history, before+" "+after)
	}
	want := []string{
		`{"note":{"at":0,"lines":["\n","beans","a long line of a recipe"]}} ` +
			`{"note":{"at":0,"lines":["\n","black beans","onions","a long line of a recipe"]}}`,
		`{"note":{"at":402,"lines":["a long line of a recipe","salt","\n"]}} ` +
			`{"note":{"at":402,"lines":["a long line of a recipe","pepper","\n"]}}`,
	}
	if !slices.Equal(history, want) {
		t.Fatalf("history:\n%s", strings.Join(history, "\n"))
	}

	// The longest note can be replaced as a whole, and nonsense is refused.
	full := strings.Repeat("x", maxNote)
	got = david.sync(0, change{"id": "chili", "noteEdit": editBetween(got.Note, full)}).get("chili")
	if got.Note != full {
		t.Fatalf("got %d characters", len(got.Note))
	}
	for name, edit := range map[string]any{
		"empty":           noteEdit{},
		"below 0":         noteEdit{-1, []string{"a", "b"}, []string{"a", "b"}},
		"far away":        noteEdit{1 << 62, []string{"a", "b"}, []string{"a", "x", "b"}},
		"other neighbour": noteEdit{0, []string{edge, "b"}, []string{"a", "b"}},
		"line breaks":     noteEdit{0, []string{"a", edge, "x", edge, "b"}, []string{"a", "b"}},
		"too long":        noteEdit{0, []string{edge, edge}, []string{edge, full + "x", edge}},
		"text":            "beans",
	} {
		if status, _ := david.post("sync", david.syncBody(0, []change{{"id": "chili", "noteEdit": edit}})); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
}
