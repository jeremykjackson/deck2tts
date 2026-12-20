package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const defaultBack = "https://i.imgur.com/Hg8CwwU.jpeg"

// Tabletop Simulator saved-object shapes, fields in the order TTS writes them.
type Transform struct {
	PosX   float64 `json:"posX"`
	PosY   float64 `json:"posY"`
	PosZ   float64 `json:"posZ"`
	RotX   float64 `json:"rotX"`
	RotY   float64 `json:"rotY"`
	RotZ   float64 `json:"rotZ"`
	ScaleX float64 `json:"scaleX"`
	ScaleY float64 `json:"scaleY"`
	ScaleZ float64 `json:"scaleZ"`
}

type CustomDeck struct {
	FaceURL      string `json:"FaceURL"`
	BackURL      string `json:"BackURL"`
	NumHeight    int    `json:"NumHeight"`
	NumWidth     int    `json:"NumWidth"`
	BackIsHidden bool   `json:"BackIsHidden"`
}

type ContainedCard struct {
	CardID    int       `json:"CardID"`
	Name      string    `json:"Name"`
	Nickname  string    `json:"Nickname"`
	Transform Transform `json:"Transform"`
}

type Object struct {
	Name             string                `json:"Name"`
	Nickname         string                `json:"Nickname"`
	CardID           int                   `json:"CardID,omitempty"`
	ContainedObjects []ContainedCard       `json:"ContainedObjects,omitempty"`
	DeckIDs          []int                 `json:"DeckIDs,omitempty"`
	CustomDeck       map[string]CustomDeck `json:"CustomDeck"`
	Transform        Transform             `json:"Transform"`
}

func tf(x float64, faceDown bool) Transform {
	t := Transform{PosX: x, PosY: 1, RotY: 180, ScaleX: 1, ScaleY: 1, ScaleZ: 1}
	if faceDown {
		t.RotZ = 180
	}
	return t
}

type item struct {
	qty  int
	name string
	url  string
}

func single(it item, back string, x float64, faceDown bool) Object {
	return Object{Name: "Card", Nickname: it.name, CardID: 100,
		CustomDeck: map[string]CustomDeck{"1": {it.url, back, 1, 1, true}}, Transform: tf(x, faceDown)}
}

func deck(nick string, items []item, back string, x float64, faceDown bool) Object {
	total := 0
	for _, it := range items {
		total += it.qty
	}
	if total == 1 {
		return single(items[0], back, x, faceDown)
	}
	o := Object{Name: "DeckCustom", Nickname: nick, CustomDeck: map[string]CustomDeck{}, Transform: tf(x, faceDown)}
	for i, it := range items {
		cid := (i + 1) * 100
		o.CustomDeck[fmt.Sprint(i+1)] = CustomDeck{it.url, back, 1, 1, true}
		for k := 0; k < it.qty; k++ {
			t := tf(0, faceDown)
			t.PosY = 0
			o.ContainedObjects = append(o.ContainedObjects, ContainedCard{cid, "Card", it.name, t})
			o.DeckIDs = append(o.DeckIDs, cid)
		}
	}
	return o
}

// ImageURL returns the large front image, optionally through the wsrv.nl
// cache: Tabletop Simulator's own downloads are refused by Scryfall.
func ImageURL(c *Card, proxy bool) string {
	u := strings.SplitN(c.LargeImage(), "?", 2)[0]
	if proxy {
		return "https://wsrv.nl/?url=" + strings.TrimPrefix(u, "https://")
	}
	return u
}

// BuildRequest is what the page sends.
type BuildRequest struct {
	List      string   `json:"list"`
	Commander string   `json:"commander"`
	Picked    []string `json:"picked"`
	DeckName  string   `json:"deckName"`
	Tokens    bool     `json:"tokens"`
	Proxy     bool     `json:"proxy"`
	Back      string   `json:"back"`
}

// BuildResult is what the page gets back.
type BuildResult struct {
	NeedCommander []string `json:"needCommander,omitempty"`
	JSON          string   `json:"json,omitempty"`
	FileName      string   `json:"fileName,omitempty"`
	Library       int      `json:"library"`
	Commanders    []string `json:"commanders"`
	Tokens        []string `json:"tokens"`
	Warnings      []string `json:"warnings"`
	SavedTo       string   `json:"savedTo,omitempty"`
	SaveError     string   `json:"saveError,omitempty"`
}

var reBadFile = regexp.MustCompile(`[\\/:*?"<>|]+`)

// Build turns a request into the Tabletop Simulator JSON.
func Build(sf *Scryfall, req BuildRequest, progress func(string)) (*BuildResult, error) {
	main, cmdrs := ParseList(req.List)
	for _, l := range strings.Split(req.Commander, "\n") {
		if strings.TrimSpace(l) != "" {
			e := ParseLine(l)
			e.Qty = 1
			cmdrs = append(cmdrs, e)
		}
	}
	if len(main) == 0 && len(cmdrs) == 0 {
		return nil, fmt.Errorf("paste a deck list first")
	}
	warnings, err := sf.Resolve(append(append([]Entry{}, main...), cmdrs...), progress)
	if err != nil {
		return nil, err
	}
	keep := func(list []Entry) []Entry {
		var out []Entry
		for _, e := range list {
			if sf.Get(e) != nil {
				out = append(out, e)
			}
		}
		return out
	}
	main, cmdrs = keep(main), keep(cmdrs)

	// A commander given separately may also be in the list: take one copy out.
	removeOne := func(name string) bool {
		for i := range main {
			if sf.Get(main[i]).Name == name {
				main[i].Qty--
				if main[i].Qty == 0 {
					main = append(main[:i], main[i+1:]...)
				}
				return true
			}
		}
		return false
	}
	for _, c := range cmdrs {
		removeOne(sf.Get(c).Name)
	}

	if len(cmdrs) == 0 {
		for _, name := range req.Picked {
			for _, e := range main {
				if sf.Get(e).Name == name {
					one := e
					one.Qty = 1
					cmdrs = append(cmdrs, one)
					removeOne(name)
					break
				}
			}
		}
	}
	if len(cmdrs) == 0 {
		var cands []string
		seen := map[string]bool{}
		for _, e := range main {
			c := sf.Get(e)
			tl := c.TypeLine
			if (strings.Contains(tl, "Legendary") && (strings.Contains(tl, "Creature") || strings.Contains(tl, "Planeswalker"))) ||
				strings.Contains(strings.ToLower(c.OracleText), "can be your commander") {
				if !seen[c.Name] {
					seen[c.Name] = true
					cands = append(cands, c.Name)
				}
			}
		}
		if len(cands) == 0 {
			return nil, fmt.Errorf("no commander found: type it in the Commander box")
		}
		return &BuildResult{NeedCommander: cands, Warnings: warnings}, nil
	}

	back := strings.TrimSpace(req.Back)
	if back == "" {
		back = defaultBack
	}
	res := &BuildResult{Warnings: warnings}
	var libItems []item
	var all []*Card
	for _, e := range main {
		c := sf.Get(e)
		libItems = append(libItems, item{e.Qty, c.DisplayName(), ImageURL(c, req.Proxy)})
		res.Library += e.Qty
		all = append(all, c)
	}
	name := strings.TrimSpace(req.DeckName)
	if name == "" {
		name = sf.Get(cmdrs[0]).DisplayName()
	}
	var objs []Object
	if len(libItems) > 0 {
		objs = append(objs, deck(name, libItems, back, 0, true))
	}
	for i, e := range cmdrs {
		c := sf.Get(e)
		all = append(all, c)
		res.Commanders = append(res.Commanders, c.DisplayName())
		objs = append(objs, single(item{1, c.DisplayName(), ImageURL(c, req.Proxy)}, back, -2.2*float64(i+1), false))
	}
	if req.Tokens {
		var tokItems []item
		for _, t := range sf.Tokens(all, progress) {
			label := t.Name
			if t.Power != "" {
				label += " " + t.Power + "/" + t.Toughness
			}
			tokItems = append(tokItems, item{1, label, ImageURL(t, req.Proxy)})
			res.Tokens = append(res.Tokens, t.Name)
		}
		if len(tokItems) > 0 {
			objs = append(objs, deck("Tokens", tokItems, back, 2.2, false))
		}
	}
	if total := res.Library + len(res.Commanders); total != 100 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Heads up: %d cards in total, not 100", total))
	}
	b, err := json.MarshalIndent(map[string]any{"ObjectStates": objs}, "", " ")
	if err != nil {
		return nil, err
	}
	res.JSON = string(b)
	res.FileName = strings.Join(strings.Fields(reBadFile.ReplaceAllString(name, " ")), " ") + ".json"
	return res, nil
}
