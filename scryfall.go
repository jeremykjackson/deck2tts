package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Card holds the Scryfall fields the app uses.
type Card struct {
	Object          string            `json:"object"`
	Name            string            `json:"name"`
	PrintedName     string            `json:"printed_name"`
	OracleID        string            `json:"oracle_id"`
	Set             string            `json:"set"`
	CollectorNumber string            `json:"collector_number"`
	TypeLine        string            `json:"type_line"`
	OracleText      string            `json:"oracle_text"`
	Power           string            `json:"power"`
	Toughness       string            `json:"toughness"`
	ImageURIs       map[string]string `json:"image_uris"`
	CardFaces       []struct {
		Name        string            `json:"name"`
		PrintedName string            `json:"printed_name"`
		TypeLine    string            `json:"type_line"`
		ImageURIs   map[string]string `json:"image_uris"`
	} `json:"card_faces"`
	AllParts []struct {
		Component string `json:"component"`
		URI       string `json:"uri"`
	} `json:"all_parts"`
}

// LargeImage is the card's front image at "large" size.
func (c *Card) LargeImage() string {
	if u := c.ImageURIs["large"]; u != "" {
		return u
	}
	if len(c.CardFaces) > 0 {
		return c.CardFaces[0].ImageURIs["large"]
	}
	return ""
}

// DisplayName is the front face's name for double-faced cards.
func (c *Card) DisplayName() string {
	if c.ImageURIs == nil && len(c.CardFaces) > 0 {
		return c.CardFaces[0].Name
	}
	return c.Name
}

func (c *Card) names() []string {
	n := []string{c.Name, c.PrintedName}
	for _, f := range c.CardFaces {
		n = append(n, f.Name, f.PrintedName)
	}
	var out []string
	for _, s := range n {
		if s != "" {
			out = append(out, strings.ToLower(s))
		}
	}
	return out
}

// Scryfall is a small, polite client: it identifies itself, sends an
// Accept header and spaces out requests as Scryfall asks.
type Scryfall struct {
	Base  string
	HTTP  *http.Client
	mu    sync.Mutex
	cache map[string]*Card
	warn  map[string]string // per-entry warning, re-reported on every build
	last  time.Time
}

const userAgent = "Deck2TTS/1.0 (+https://github.com/jeremykjackson/deck2tts)"

func NewScryfall(base string) *Scryfall {
	return &Scryfall{Base: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 45 * time.Second}, cache: map[string]*Card{}, warn: map[string]string{}}
}

func (s *Scryfall) do(method, u string, body []byte, gap time.Duration) ([]byte, int, error) {
	if wait := gap - time.Since(s.last); wait > 0 {
		time.Sleep(wait)
	}
	defer func() { s.last = time.Now() }()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("could not reach Scryfall: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if resp.StatusCode == 429 {
		time.Sleep(2 * time.Second)
		return s.do(method, u, body, gap)
	}
	return b, resp.StatusCode, err
}

// Resolve looks up every entry, by exact printing when a set and number are
// given, falling back to the card's default printing. It returns warnings
// for anything that fell back or was not found.
func (s *Scryfall) Resolve(entries []Entry, progress func(string)) (warnings []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var todo []Entry
	for _, e := range entries {
		k := e.Key()
		if s.cache[k] == nil && !seen[k] {
			seen[k] = true
			todo = append(todo, e)
		}
	}
	for i := 0; i < len(todo); i += 75 {
		batch := todo[i:min(i+75, len(todo))]
		if progress != nil {
			progress(fmt.Sprintf("Looking up cards %d of %d", min(i+75, len(todo)), len(todo)))
		}
		var ids []map[string]string
		for _, e := range batch {
			switch {
			case e.Set != "" && e.CN != "":
				ids = append(ids, map[string]string{"set": e.Set, "collector_number": e.CN})
			case e.Set != "":
				ids = append(ids, map[string]string{"name": e.Name, "set": e.Set})
			default:
				ids = append(ids, map[string]string{"name": e.Name})
			}
		}
		body, _ := json.Marshal(map[string]any{"identifiers": ids})
		b, code, err := s.do("POST", s.Base+"/cards/collection", body, 550*time.Millisecond)
		if err != nil {
			return warnings, err
		}
		if code >= 400 {
			return warnings, fmt.Errorf("Scryfall answered %d for a card lookup", code)
		}
		var res struct {
			Data []*Card `json:"data"`
		}
		if err := json.Unmarshal(b, &res); err != nil {
			return warnings, fmt.Errorf("unreadable answer from Scryfall: %w", err)
		}
		for _, e := range batch {
			for _, c := range res.Data {
				if e.Set != "" && e.CN != "" {
					if c.Set == e.Set && strings.EqualFold(c.CollectorNumber, e.CN) {
						s.cache[e.Key()] = c
						break
					}
					continue
				}
				if contains(c.names(), strings.ToLower(e.Name)) && (e.Set == "" || c.Set == e.Set) {
					s.cache[e.Key()] = c
					break
				}
			}
		}
	}
	for _, e := range todo {
		if s.cache[e.Key()] != nil {
			continue
		}
		b, code, err := s.do("GET", s.Base+"/cards/named?fuzzy="+url.QueryEscape(e.Name), nil, 110*time.Millisecond)
		if err != nil {
			return warnings, err
		}
		var c Card
		if code == 200 && json.Unmarshal(b, &c) == nil && c.Object == "card" {
			s.cache[e.Key()] = &c
			if e.Set != "" {
				s.warn[e.Key()] = fmt.Sprintf("Used the default printing for %s (%s %s not found)", e.Name, strings.ToUpper(e.Set), e.CN)
			}
		} else {
			s.warn[e.Key()] = fmt.Sprintf("Could not find %q, left it out", e.Name)
		}
	}
	reported := map[string]bool{}
	for _, e := range entries {
		if w := s.warn[e.Key()]; w != "" && !reported[e.Key()] {
			reported[e.Key()] = true
			warnings = append(warnings, w)
		}
	}
	return warnings, nil
}

// Get returns a resolved card, or nil.
func (s *Scryfall) Get(e Entry) *Card { return s.cache[e.Key()] }

// Tokens fetches every token the given cards make, once each.
func (s *Scryfall) Tokens(cards []*Card, progress func(string)) []*Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	var uris []string
	seenURI := map[string]bool{}
	for _, c := range cards {
		for _, p := range c.AllParts {
			if p.Component == "token" && !seenURI[p.URI] {
				seenURI[p.URI] = true
				uris = append(uris, p.URI)
			}
		}
	}
	var out []*Card
	seen := map[string]bool{}
	for i, u := range uris {
		if progress != nil {
			progress(fmt.Sprintf("Finding tokens %d of %d", i+1, len(uris)))
		}
		t := s.cache["uri:"+u]
		if t == nil {
			// Point token URIs at the configured base (lets tests use a mock).
			fetch := u
			if strings.HasPrefix(u, "https://api.scryfall.com") {
				fetch = s.Base + strings.TrimPrefix(u, "https://api.scryfall.com")
			}
			b, code, err := s.do("GET", fetch, nil, 110*time.Millisecond)
			if err != nil || code != 200 {
				continue
			}
			var c Card
			if json.Unmarshal(b, &c) != nil || c.Object != "card" {
				continue
			}
			t = &c
			s.cache["uri:"+u] = t
		}
		k := t.OracleID
		if k == "" {
			k = t.Name
		}
		if !seen[k] && t.LargeImage() != "" {
			seen[k] = true
			out = append(out, t)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
