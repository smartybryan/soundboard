# Voice Board

A soundboard for practicing character voices while recording an audiobook.
Each button is one character: a name, notes on how they sound, and a reference
clip you record in the browser or upload. Click a button (or press its number key)
to hear the voice again before you read their lines.

## Run it

```bash
go run .
```

Then open <http://localhost:8080>.

Flags:

- `-addr` — where to listen (default `localhost:8080`)
- `-data` — folder for `board.json` and the `sounds/` folder (default `./data`)

Recording uses the microphone, which browsers only allow on `localhost` or HTTPS.
If you open the board from another device by IP address, use upload instead
(or put it behind HTTPS).

Settings can also come from the environment: `SOUNDBOARD_ADDR`, `SOUNDBOARD_DATA`,
and `SOUNDBOARD_PASSWORD`. When a password is set, the browser asks for it
(any user name works). Always set one on a server others can reach.

## Deploy

```bash
make deploy
```

This builds a Linux binary, copies it to `bryan@oyd:/home/bryan/soundboard`
and restarts it there on `127.0.0.1:8083`. The first time, it stops and asks you
to create `soundboard.env` with a password on the server. See
[deploy/DEPLOY.md](deploy/DEPLOY.md) for that and for the HTTPS proxy setup.
`make build` makes just the zip in `dist/`.

## Using it

- **+ New voice** — add a character. Record a sample with **● Record**, or
  **Upload file…** (MP3, M4A, WAV, OGG, WebM, FLAC; up to 50 MB).
- **Click a voice** to play it; click again or press `Esc` to stop.
  Keys `1`–`9` and `0` play the first ten.
- **Practice bar** — after you play a voice, record your own take and
  **Compare** plays the reference followed by your attempt. Takes are kept only
  in the page and are not saved.
- **Arrange** — drag voices to reorder them, click one to edit it, or click
  its ✕ to delete it (with its sound; this can't be undone).
- **✎ Edit** in the practice bar opens the voice you're practicing, to rename it,
  replace its sound, or delete it.

Recording turns off the browser's echo cancellation, noise suppression and auto
gain so the clip sounds like your performance. Use headphones while recording.

Note: Chrome and Firefox can't play AIFF files; Safari can. Convert those to M4A or WAV.

## Data

Everything lives in the `-data` folder: `board.json` holds the buttons in board
order and `sounds/` holds one file per button. Back up that folder to keep your voices.

## API

| Method | Path | Body |
| --- | --- | --- |
| GET | `/api/buttons` | |
| POST | `/api/buttons` | `{"name","notes","color"}` |
| PATCH | `/api/buttons/{id}` | `{"name","notes","color"}` |
| DELETE | `/api/buttons/{id}` | |
| PUT | `/api/buttons/{id}/sound` | multipart form, file in field `sound` |
| GET | `/api/buttons/{id}/sound` | |
| PUT | `/api/order` | `{"ids": [...]}` (every id, in the new order) |

## Develop

```bash
go test ./...
```

The web UI in `web/` is embedded into the binary, so rebuild after changing it.
