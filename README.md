# Deck to Tabletop

Paste a Moxfield deck export and get a **Tabletop Simulator** saved object:

- your **exact printings** (Secret Lair, borderless, whatever the list says)
- the **commander** as its own face-up card next to the library
- a **token deck** with every token your cards make
- images that actually load in Tabletop Simulator (see [Why wsrv.nl](#why-wsrvnl))

It's one small program with no installer. Run it and a page opens in your browser:
paste, press **Generate**, and the file lands in Tabletop Simulator's Saved Objects folder.

## Download

Grab the file for your computer from the [latest release](../../releases/latest):

| Computer | Download |
|---|---|
| Mac with Apple silicon (M1 and newer) | `deck2tts-macos-apple-silicon.zip` |
| Mac with Intel | `deck2tts-macos-intel.zip` |
| Windows | `deck2tts-windows-x64.zip` (`-arm64` for ARM PCs) |
| Linux | `deck2tts-linux-x64.tar.gz` (`-arm64` for ARM) |

Unzip it and run `deck2tts` (`deck2tts.exe` on Windows).

**First launch warnings.** The app isn't code-signed, so:
- **Mac:** right-click the file → **Open** → **Open**. Or in Terminal: `xattr -d com.apple.quarantine deck2tts`
- **Windows:** "Windows protected your PC" → **More info** → **Run anyway**

A small terminal window stays open while it runs; close it, or press **Quit** on the page, when you're done.

## Use

1. In Moxfield open your deck → **More → Export → Copy for Moxfield**.
2. Paste into the page and press **Generate**.
3. In Tabletop Simulator: **Objects → Saved Objects**, then spawn the deck.

Details:
- Lines like `1 Sol Ring (SLD) 2807` keep that printing. Lines without a set use Scryfall's default.
- The commander is found from a `Commander` section or a `*CMDR*` tag. If neither is there, type it in the
  Commander box, or the page lists the legendary creatures in the deck for you to pick (two for partners).
- Sideboard and maybeboard sections are left out.
- If a printing can't be found (Moxfield's `PLIST` codes, for one), the card uses its default printing and the page says so.
- Files are never overwritten: a second save of the same deck becomes `Deck (2).json`.
- If the Saved Objects folder isn't where the app expects it, use **Download JSON**, or start it with
  `deck2tts -out "/path/to/Saved Objects"`.

Why paste instead of a Moxfield link? Moxfield has no public API and blocks outside programs from reading
decks (private decks also need your login), so the export is the reliable way in.

## Why wsrv.nl

Scryfall turns away Tabletop Simulator's own image downloads, so images pointed straight at Scryfall fail
with "400 Bad Request" in the game. By default the app points each image at the free
[wsrv.nl](https://wsrv.nl) image cache, which serves the same Scryfall image. Untick the option on the page
if your copy of the game loads Scryfall images directly.

## Options

```
deck2tts [-port 0] [-no-browser] [-out folder] [-scryfall https://api.scryfall.com]
```

## Build from source

Needs Go 1.22 or newer; no other dependencies.

```
go test ./...
go build -o deck2tts .
```

Releases are built by GitHub Actions: push a tag like `v1.0.0` and the workflow attaches Mac, Windows and
Linux downloads to the release.

## Credits

Card data and images come from [Scryfall](https://scryfall.com). This app follows Scryfall's API guidelines:
it identifies itself and paces its requests. It isn't affiliated with Scryfall, Moxfield, Wizards of the Coast or
Berserk Games. Magic: The Gathering is a trademark of Wizards of the Coast.
