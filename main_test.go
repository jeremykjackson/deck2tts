package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseLine(t *testing.T) {
	cases := map[string]Entry{
		"1 Sol Ring (SLD) 2807 *F*":                           {1, "Sol Ring", "sld", "2807", false},
		"9 Mountain (SLD) 2543":                               {9, "Mountain", "sld", "2543", false},
		"1x Path to Exile #Removal":                           {1, "Path to Exile", "", "", false},
		"1 Inspiring Overseer (PLST) SNC-18":                  {1, "Inspiring Overseer", "plst", "SNC-18", false},
		"1 Witch Enchanter // Witch-Blessed Meadow (MH3) 239": {1, "Witch Enchanter // Witch-Blessed Meadow", "mh3", "239", false},
		"1 Kenrith, the Returned King (ELD) 303 *CMDR*":       {1, "Kenrith, the Returned King", "eld", "303", true},
		"The Jolly Balloon Man (DSK) 359":                     {1, "The Jolly Balloon Man", "dsk", "359", false},
	}
	for in, want := range cases {
		if got := ParseLine(in); got != want {
			t.Errorf("ParseLine(%q) = %+v, want %+v", in, got, want)
		}
	}
}

func TestParseListSections(t *testing.T) {
	main, cmdrs := ParseList("Commander\n1 A (X1) 1\n\nDeck\n1 B\n2 C (X1) 2\n\nSideboard\n1 D\n")
	if len(cmdrs) != 1 || cmdrs[0].Name != "A" || len(main) != 2 || main[1].Qty != 2 {
		t.Fatalf("got main=%+v cmdrs=%+v", main, cmdrs)
	}
}

// mock Scryfall with a handful of cards.
func mockScryfall(t *testing.T) *httptest.Server {
	card := func(name, set, cn, typ string, parts ...string) map[string]any {
		c := map[string]any{"object": "card", "name": name, "oracle_id": "o-" + name, "set": set, "collector_number": cn,
			"type_line": typ, "image_uris": map[string]string{"large": "https://cards.scryfall.io/large/front/x/y/" + name + ".jpg?123"}}
		var ap []map[string]string
		for _, p := range parts {
			ap = append(ap, map[string]string{"component": "token", "uri": "https://api.scryfall.com/cards/" + p})
		}
		if ap != nil {
			c["all_parts"] = ap
		}
		return c
	}
	db := []map[string]any{
		card("The Jolly Balloon Man", "dsk", "359", "Legendary Creature — Human Clown"),
		card("Ertha Jo, Frontier Mentor", "otj", "203", "Legendary Creature — Kor Advisor", "merc"),
		card("Sol Ring", "sld", "2807", "Artifact"),
		card("Mountain", "sld", "2543", "Basic Land — Mountain"),
		card("Hornet Queen", "m15", "184", "Creature — Insect", "insect"),
		card("Smothering Tithe", "rna", "22", "Enchantment", "treasure"),
		card("Inspiring Overseer", "snc", "18", "Creature — Angel"),
		card("Atsushi, the Blazing Sky", "neo", "134", "Legendary Creature — Dragon Spirit", "treasure"),
	}
	tokens := map[string]map[string]any{
		"merc":     {"object": "card", "name": "Mercenary", "oracle_id": "t1", "power": "1", "toughness": "1", "image_uris": map[string]string{"large": "https://cards.scryfall.io/large/front/t/1/merc.jpg"}},
		"insect":   {"object": "card", "name": "Insect", "oracle_id": "t2", "power": "1", "toughness": "1", "image_uris": map[string]string{"large": "https://cards.scryfall.io/large/front/t/2/insect.jpg"}},
		"treasure": {"object": "card", "name": "Treasure", "oracle_id": "t3", "image_uris": map[string]string{"large": "https://cards.scryfall.io/large/front/t/3/treasure.jpg"}},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" || r.Header.Get("Accept") == "" {
			w.WriteHeader(400) // what Scryfall does without these headers
			return
		}
		switch {
		case r.URL.Path == "/cards/collection":
			var body struct{ Identifiers []map[string]string }
			json.NewDecoder(r.Body).Decode(&body)
			var data []map[string]any
			for _, id := range body.Identifiers {
				for _, c := range db {
					if (id["set"] != "" && id["collector_number"] != "" && c["set"] == id["set"] && c["collector_number"] == id["collector_number"]) ||
						(id["name"] != "" && strings.EqualFold(c["name"].(string), id["name"])) {
						data = append(data, c)
						break
					}
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"data": data})
		case r.URL.Path == "/cards/named":
			q := r.URL.Query().Get("fuzzy")
			for _, c := range db {
				if strings.EqualFold(c["name"].(string), q) {
					json.NewEncoder(w).Encode(c)
					return
				}
			}
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]string{"object": "error"})
		case strings.HasPrefix(r.URL.Path, "/cards/"):
			if tk, ok := tokens[strings.TrimPrefix(r.URL.Path, "/cards/")]; ok {
				json.NewEncoder(w).Encode(tk)
				return
			}
			w.WriteHeader(404)
		default:
			w.WriteHeader(404)
		}
	}))
}

const sample = `Deck
1 The Jolly Balloon Man (DSK) 359
1 Ertha Jo, Frontier Mentor
1 Sol Ring (SLD) 2807 *F*
9 Mountain (SLD) 2543
1 Hornet Queen
1 Smothering Tithe
1 Atsushi, the Blazing Sky
1 Inspiring Overseer (PLIST) 271
1 Not A Real Card

Sideboard
1 Lightning Bolt`

func TestBuildPickerThenJSON(t *testing.T) {
	srv := mockScryfall(t)
	defer srv.Close()
	sf := NewScryfall(srv.URL)

	res, err := Build(sf, BuildRequest{List: sample, Tokens: true, Proxy: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.NeedCommander) != 3 { // Balloon Man, Ertha Jo, Atsushi
		t.Fatalf("candidates = %v", res.NeedCommander)
	}

	res, err = Build(sf, BuildRequest{List: sample, Picked: []string{"The Jolly Balloon Man"}, Tokens: true, Proxy: true, DeckName: "Test: Deck"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Library != 15 || len(res.Commanders) != 1 || res.Commanders[0] != "The Jolly Balloon Man" {
		t.Fatalf("library=%d commanders=%v", res.Library, res.Commanders)
	}
	if strings.Join(res.Tokens, ",") != "Mercenary,Insect,Treasure" {
		t.Errorf("tokens = %v (Treasure should appear once)", res.Tokens)
	}
	if res.FileName != "Test Deck.json" {
		t.Errorf("file name = %q", res.FileName)
	}
	w := strings.Join(res.Warnings, " | ")
	if !strings.Contains(w, "default printing for Inspiring Overseer") || !strings.Contains(w, `"Not A Real Card"`) {
		t.Errorf("warnings = %v", res.Warnings)
	}

	var out struct{ ObjectStates []Object }
	if err := json.Unmarshal([]byte(res.JSON), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.ObjectStates) != 3 {
		t.Fatalf("objects = %d", len(out.ObjectStates))
	}
	lib, cmd, tok := out.ObjectStates[0], out.ObjectStates[1], out.ObjectStates[2]
	if lib.Name != "DeckCustom" || lib.Transform.RotZ != 180 || len(lib.DeckIDs) != 15 || len(lib.ContainedObjects) != 15 {
		t.Errorf("library object wrong: %s rotZ=%v ids=%d", lib.Name, lib.Transform.RotZ, len(lib.DeckIDs))
	}
	mountains := 0
	for _, c := range lib.ContainedObjects {
		if c.Nickname == "Mountain" {
			mountains++
			if _, ok := lib.CustomDeck[itoa(c.CardID/100)]; !ok {
				t.Errorf("Mountain CardID %d has no CustomDeck entry", c.CardID)
			}
		}
	}
	if mountains != 9 {
		t.Errorf("mountains = %d", mountains)
	}
	if cmd.Name != "Card" || cmd.Nickname != "The Jolly Balloon Man" || cmd.Transform.PosX != -2.2 || cmd.Transform.RotZ != 0 {
		t.Errorf("commander object wrong: %+v", cmd)
	}
	if tok.Nickname != "Tokens" || tok.Transform.PosX != 2.2 || len(tok.DeckIDs) != 3 {
		t.Errorf("token object wrong: %+v", tok)
	}
	face := lib.CustomDeck["1"].FaceURL
	if face != "https://wsrv.nl/?url=cards.scryfall.io/large/front/x/y/Ertha Jo, Frontier Mentor.jpg" {
		t.Errorf("face url = %q", face)
	}
	if lib.CustomDeck["1"].BackURL != defaultBack {
		t.Errorf("back = %q", lib.CustomDeck["1"].BackURL)
	}
}

func TestCommanderSectionAndBox(t *testing.T) {
	srv := mockScryfall(t)
	defer srv.Close()
	sf := NewScryfall(srv.URL)
	// commander typed in the box while also present in the list: removed from library
	res, err := Build(sf, BuildRequest{List: "1 Sol Ring (SLD) 2807\n1 The Jolly Balloon Man\n", Commander: "The Jolly Balloon Man (DSK) 359"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Library != 1 || len(res.Commanders) != 1 {
		t.Fatalf("library=%d commanders=%v", res.Library, res.Commanders)
	}
	var out struct{ ObjectStates []Object }
	json.Unmarshal([]byte(res.JSON), &out)
	if out.ObjectStates[0].Name != "Card" { // one-card library becomes a single card
		t.Errorf("single-card library should be a Card, got %s", out.ObjectStates[0].Name)
	}
	if !strings.HasPrefix(out.ObjectStates[0].CustomDeck["1"].FaceURL, "https://cards.scryfall.io/") {
		t.Errorf("proxy off should use the direct URL")
	}
}

func TestSaveUniqueNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	p1, _ := saveUnique(dir, "Deck.json", "a")
	p2, _ := saveUnique(dir, "Deck.json", "b")
	if filepath.Base(p1) != "Deck.json" || filepath.Base(p2) != "Deck (2).json" {
		t.Fatalf("%s %s", p1, p2)
	}
	if b, _ := os.ReadFile(p1); string(b) != "a" {
		t.Fatal("first file was overwritten")
	}
}

func TestSameOrigin(t *testing.T) {
	r := httptest.NewRequest("POST", "http://127.0.0.1:5555/api/build", nil)
	r.Host = "127.0.0.1:5555"
	r.Header.Set("Origin", "https://evil.example")
	if sameOrigin(r) {
		t.Fatal("foreign origin accepted")
	}
	r.Header.Set("Origin", "http://127.0.0.1:5555")
	if !sameOrigin(r) {
		t.Fatal("own origin refused")
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }
