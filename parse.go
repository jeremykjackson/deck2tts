package main

import (
	"regexp"
	"strconv"
	"strings"
)

// Entry is one line of a deck list.
type Entry struct {
	Qty  int
	Name string
	Set  string // lower case, "" if none
	CN   string // collector number as written, "" if none
	Cmdr bool   // tagged *CMDR*
}

// Key identifies a printing (or a name lookup) in the card cache.
func (e Entry) Key() string {
	if e.Set != "" && e.CN != "" {
		return e.Set + "|" + strings.ToLower(e.CN)
	}
	k := "name:" + strings.ToLower(e.Name)
	if e.Set != "" {
		k += "|" + e.Set
	}
	return k
}

var (
	reQty    = regexp.MustCompile(`(?i)^(\d+)\s*x?\s+(.+)$`)
	reTag    = regexp.MustCompile(`\*[A-Za-z]+\*`)
	reHash   = regexp.MustCompile(`\s#\S.*$`)
	reSet    = regexp.MustCompile(`^(.+?)\s+\(([A-Za-z0-9]{2,6})\)\s*(\S+)?$`)
	reCount  = regexp.MustCompile(`\s*\(\d+\)$`)
	reCmd    = regexp.MustCompile(`^(commanders?|command zone)$`)
	reMain   = regexp.MustCompile(`^(deck|main ?deck|mainboard|main|companion)$`)
	reSkip   = regexp.MustCompile(`^(sideboard|maybeboard|considering|tokens|attractions|stickers)$`)
	reDigits = regexp.MustCompile(`^\d`)
)

// ParseLine reads "1 Sol Ring (SLD) 2807 *F*" style lines. A line with no
// quantity counts as one copy.
func ParseLine(line string) Entry {
	line = strings.TrimSpace(line)
	qty, rest := 1, line
	if m := reQty.FindStringSubmatch(line); m != nil {
		qty, _ = strconv.Atoi(m[1])
		rest = m[2]
	}
	e := Entry{Qty: qty}
	for _, t := range reTag.FindAllString(rest, -1) {
		if strings.EqualFold(t, "*CMDR*") {
			e.Cmdr = true
		}
	}
	rest = reTag.ReplaceAllString(rest, "")
	rest = strings.TrimSpace(reHash.ReplaceAllString(rest, ""))
	if m := reSet.FindStringSubmatch(rest); m != nil {
		rest = strings.TrimSpace(m[1])
		e.Set = strings.ToLower(m[2])
		e.CN = m[3]
	}
	e.Name = rest
	return e
}

// ParseList splits a pasted export into the library and any commanders.
// Sideboard, maybeboard and similar sections are skipped.
func ParseList(text string) (main, cmdrs []Entry) {
	section := "main"
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		head := strings.TrimPrefix(line, "//")
		head = strings.TrimRight(strings.TrimSpace(head), ": ")
		head = strings.ToLower(reCount.ReplaceAllString(head, ""))
		switch {
		case reCmd.MatchString(head):
			section = "cmd"
			continue
		case reMain.MatchString(head):
			section = "main"
			continue
		case reSkip.MatchString(head):
			section = "skip"
			continue
		}
		if !reDigits.MatchString(line) || section == "skip" {
			continue
		}
		e := ParseLine(line)
		if section == "cmd" || e.Cmdr {
			cmdrs = append(cmdrs, e)
		} else {
			main = append(main, e)
		}
	}
	return
}
