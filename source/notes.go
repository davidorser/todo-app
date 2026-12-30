package main

import (
	"errors"
	"slices"
	"strings"
)

// Changing a note line by line, so that two people can work on it at once.
//
// A browser sends only the lines that it changed, together with the unchanged line
// on each side. The `patch` command does the same: the lines around a change show
// where it belongs, even if someone else has added lines further up meanwhile.

// noteEdit replaces some lines of a note with others.
type noteEdit struct {
	At  int      `json:"at"`  // where Old starts, as a position in linesOf
	Old []string `json:"old"` // the first and last are the unchanged neighbours
	New []string `json:"new"` // starts and ends with the same two
}

// edge stands for the start and the end of a note, so that every line has a
// neighbour on each side. No real line can contain a line break.
const edge = "\n"

var errBadEdit = errors.New("a change to a note makes no sense")

func linesOf(note string) []string {
	return slices.Concat([]string{edge}, strings.Split(note, "\n"), []string{edge})
}

// inner leaves out the first and the last line.
func inner(lines []string) []string {
	return lines[1 : len(lines)-1]
}

// editBetween finds what changed between two texts that aren't the same. It skips
// the lines that are equal at the start, then those at the end. The browser does the
// same in noteEdit in app.js.
func editBetween(before, after string) noteEdit {
	old, now := linesOf(before), linesOf(after)
	start := 0
	for start+2 < min(len(old), len(now)) && old[start+1] == now[start+1] {
		start++
	}
	oldEnd, newEnd := len(old)-1, len(now)-1
	for min(oldEnd, newEnd)-1 > start && old[oldEnd-1] == now[newEnd-1] {
		oldEnd--
		newEnd--
	}
	return noteEdit{At: start, Old: old[start : oldEnd+1], New: now[start : newEnd+1]}
}

func (e noteEdit) isValid() bool {
	if len(e.Old) < 2 || len(e.New) < 2 {
		return false
	}
	for _, line := range slices.Concat(inner(e.Old), inner(e.New)) {
		if strings.Contains(line, "\n") {
			return false // only the neighbours can be an edge
		}
	}
	return e.At >= 0 && e.At <= maxNote+1 &&
		e.Old[0] == e.New[0] && e.Old[len(e.Old)-1] == e.New[len(e.New)-1]
}

// applyTo returns the note with the edit made. The note may have changed since the
// browser got it, and nobody's text may get lost.
func (e noteEdit) applyTo(note string) string {
	old, now := inner(e.Old), inner(e.New)
	if note == "" {
		return strings.Join(now, "\n")
	}
	lines := linesOf(note)
	// This function can use the variables around it, such as lines.
	replace := func(at, count int, with []string) string {
		return strings.Join(inner(slices.Concat(lines[:at], with, lines[at+count:])), "\n")
	}

	place, away := nearest(lines, e.Old, e.At)
	donePlace, doneAway := nearest(lines, e.New, e.At)
	if place != -1 && (donePlace == -1 || away <= doneAway) {
		return replace(place, len(e.Old), e.New)
	}
	if donePlace != -1 {
		return note // it was made already, but the browser never got our reply
	}
	// The neighbours have changed, so look for the lines alone.
	if len(old) > 0 {
		if place, _ = nearest(lines, old, e.At+1); place != -1 {
			return replace(place, len(old), now)
		}
	}
	if len(now) == 0 {
		return note // someone else changed the lines that this would have removed
	}
	if place, _ = nearest(lines, now, e.At+1); place != -1 {
		return note
	}
	// Someone else changed the same lines. Keep both, one below the other.
	return replace(min(e.At+1+len(old), len(lines)-1), 0, now)
}

// nearest looks for some lines among others. It returns the place that is closest to
// `at`, and how far away that is, or -1 if they aren't there. If a note repeats the
// same lines, and someone else moved them meanwhile, that can be the wrong one.
func nearest(lines, part []string, at int) (place, away int) {
	place, away = -1, -1
	for i := 0; i+len(part) <= len(lines); i++ {
		distance := max(i-at, at-i) // Go has no abs for whole numbers
		if slices.Equal(lines[i:i+len(part)], part) && (place == -1 || distance < away) {
			place, away = i, distance
		}
	}
	return place, away
}

// noteLines is what the history keeps of a changed note: the lines of one side of a
// noteEdit. Putting the old lines back in place of the new ones reverts it.
type noteLines struct {
	At    int      `json:"at"`
	Lines []string `json:"lines"`
}
