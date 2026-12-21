# Plan — v0 first, everything else later

The rule: **ship the smallest fun thing, use it, then earn each next feature.** Anything
that isn't needed to watch a message appear on the Deck is "later".

`IDEAS.md` is the menu. This file is the order we eat it in.

**Decided:** Go. `luckyisk.com` is empty → the drop page lives at the root. The display
and wall are never public: the app listens on two ports, and only the public one is
tunnelled.

---

## v0 — one evening: a note appears

That's the whole feature. No art, no stats, no channels, no admin UI, no session work.

**What it does**

- Black screen on the Deck; notes pile up on it, newest on top.
- You open `luckyisk.com` on your phone, type, send.
- Drops from a random column above the top edge, falls onto whatever is below, and can
  tip over if its side catches another note. It settles on the pile and stays there.
- Notes are wrapped into roughly 3:2 blocks. When the pile fills the screen, the
  older half fades out and the newer half resettles.

**Two listeners, one process**

| Port | Bound to | Served to | What |
|---|---|---|---|
| 8080 | `127.0.0.1` | cloudflared → the internet | `GET /` form · `GET /api/mine` · `POST /send` |
| 8081 | `127.0.0.1` | the Deck's browser only | `GET /` display · `GET /wall` archive · `GET /api/feed` (SSE) · `GET /api/messages` (history) |

cloudflared points `luckyisk.com` → `http://localhost:8080`. Port 8081 is never in
any ingress rule, so the display and the wall cannot be reached from outside — no
auth, no token, no path trick needed. The public side simply doesn't have those routes.

**Scope**

| | |
|---|---|
| Language | Go (stdlib: `net/http`, `html/template`, `embed`, `encoding/json`; one package: `github.com/joho/godotenv` for `.env`) |
| Storage | one JSON file, keeps all messages (no storage cap); hashed anonymous-browser owner IDs for sender history. No database. |
| Transport | SSE on `/api/feed`, localhost only. No polling, no WebSockets. |
| Public routes | `GET /` form (with Open Graph / Twitter Card metadata) · `GET /api/mine` (this browser's visible notes) · `POST /api/mine/delete` (own note only) · `POST /send` · `GET /matter.min.js` · `GET /favicon.svg` · `GET /og.png` (1200×630 link-preview card) |
| Display routes | `GET /` (pile page) · `GET /wall` (message archive) · `GET /api/feed` (SSE) · `GET /api/messages?limit=N` (history) · `GET /api/media` (screensaver list/config) · `GET /media/<name>` (media files) · `GET /matter.min.js` |
| Physics | Matter.js 0.20 (vendored, MIT) — oriented boxes, friction, tipping; no build step |
| Config | `.env` in the working directory is loaded at startup (existing shell env wins; shared with Docker Compose, `.env.example` documents it): `PORT`/`PUBLIC_PORT=8080`, `DISPLAY_PORT`/`WALL_PORT=8081`, `DATA_DIR`, `MAX_LEN=280`, `MEDIA_DIR`/`MEDIA_HOST_PATH=media`, `IDLE_SECONDS=120`, `IMAGE_SECONDS=10`, `VIDEO_SECONDS=30` |
| Admin | CLI subcommands over SSH: `blackout on/off`, `hide <id>`, `clear` (admin routes: POST only, local Host + Origin check) |
| Rate limit | In-memory /send burst/cooldown per cookie owner + IP fallback; `RATE_LIMIT=off` disables |
| Size | ~500 lines total, including both HTML pages |

No slug: the drop page is the root, the domain is the link. If bots ever find it, the
char cap and killswitch are the answer — and a secret path is a one-line change later
if you change your mind.

**How you test it in 5 minutes**

1. `go run .` on the Deck.
2. Open `http://127.0.0.1:8081` in a browser on the Deck. Black.
3. Open `http://127.0.0.1:8080` on your phone (or the Deck's browser for now), send.
4. It falls in on the 8081 page immediately and stays in the pile.
5. Reload the page: the pile is still there.

No cage, no autologin, no Docker, no tunnel yet. A normal browser window is enough to
prove the idea. **This is the point of v0 — find out if it's fun before spending a minute
on plumbing.**

**Deliberately not included**

Auth · rate limits · Turnstile · cookies · slug · names · moderation · profanity filter ·
database · WebSockets · channels · state machine · art · stats · clock ·
sound · admin page · kiosk session · autologin · Docker · tunnel.

Every one of those is in this file's later sections, or in `archive/`.

**Acceptance**

> A friend sends a note from their phone and it shows up on the Deck before they finish
> putting the phone down.

If that isn't fun, no amount of architecture will save it.

---

## v1 — second evening: make it survive a reboot

Only after v0 has been used for a few days.

- `docker compose` (as you asked): one service, `./data` volume, `restart: unless-stopped`, multi-stage `Dockerfile` (Go 1.27.5 build → `scratch`, static binary; `go.mod` at 1.27.5), **both ports published only on `127.0.0.1`** using non-default host ports **18080 (public)** and **18081 (display/wall)** (`PUBLIC_PORT` / `WALL_PORT` override host side). Public listener has read/write/idle timeouts; display keeps SSE unbounded. Container listens on `0.0.0.0:18080` / `0.0.0.0:18081` via `BIND_ADDR=0.0.0.0` (the app default remains `127.0.0.1` for non-container runs). The display reaches `http://localhost:18081` on loopback; the internet only ever sees `18080` through the tunnel.
- cloudflared: add the Public Hostname in the dashboard → `http://localhost:18080`. Done, no config file. (The dashboard can't express "path-only" routing cleanly, so keep using the second port.)
- **Fix the GPU**: `sudo usermod -aG render,video deck`, log out/in, confirm with `vainfo`. Your `-13` means Chromium is on software rendering right now.
- Kiosk: `cage` session + GDM autologin, so the panel boots into `http://127.0.0.1:8081`. (Your nested test with the status bar doesn't count as proof — run it from a TTY or as a real session.)
- `/wall` is built: display-only scrollable archive of the last 200 visible messages
  (newest first, cream paper tiles, live-updated via the SSE feed), with a top-right
  `archive →` pill on the live wall and `← live wall` back link on the archive; hidden
  during blackout, never exposed on the public listener. (Also on 8081 only, never tunnelled.)
- Hardening that's actually needed at your traffic level: 280-char cap, 1 MB body limit, and the app-level `/send` burst/cooldown limiter (3 sends/20 s per browser then 30 s cooldown; 10/20 s per IP). Cloudflare edge rules can sit in front later if needed.

## v2 — the idle screensaver

The live wall becomes a shuffled, dimmed slideshow from `media/` (including subfolders,
walked recursively) after **2 minutes** with no touch and no new notes
(`IDLE_SECONDS=120`, `0` disables). Photos and videos are dropped straight into
`./media` or any subfolder (mounted read-only at `/media` in Docker; `MEDIA_DIR`).
Browser-native formats only — `.jpg .jpeg .jfif .png .webp .gif .avif` and
`.mp4 .webm .m4v .mov` — with no transcoding and no extra media tooling. The display
listener alone serves `/api/media` (config + items, **rescanned on every activation** so
new files show up without a restart) and `/media/<relative/path>`
(`http.ServeContent` with Range support for video, allowed extensions, plain non-hidden
path segments, resolved path kept inside the media folder, no symlinks). Nothing is
embedded; missing or empty folder means the screensaver never starts. Needs the GPU
`render,video` fix for smooth video.

Images hold **10 s** (`IMAGE_SECONDS=10`) and videos hold **30 s** (`VIDEO_SECONDS=30`)
with an ~0.8 s crossfade, a shuffle
bag with no immediate repeats, and media shown **contained over a blurred, dimmed
cover copy of itself** (photos get a random gentle motion per slide — zoom in,
zoom out, drift left, or drift right — without immediate repeats; videos stay static) (a second muted `<video>` clone for videos; plain letterbox
if that cannot play). Only the active slide is loaded/playing. Videos are muted and
`playsinline`; longer than 30 s picks a random start offset in `[0, duration − 30]`
and stops at the slot end, shorter ones loop to fill the slot. A slide that fails
to load is skipped for that session.

The screensaver is a fixed **overlay inside the live `/` page**, not a new page: the
pile and `/api/feed` SSE stay alive underneath. The idle timer is client-side and
resets on touch/pointer, drags, note drops, new messages, hide/clear, and blackout
changes; it only fires when nothing is falling, dragging, or held. `blackout`
overrides everything (overlay hidden, video paused/released). While the screensaver
is showing, ArrowRight on a keyboard or the right bumper (R1, standard Gamepad API
button index 5) on a Steam Deck skips to the next queued item and restarts that
slide's timer. A new `message` SSE
event wakes it first — video paused, sources cleared, overlay faded out — then the
note drops onto the existing pile. A touch/pointerdown on the screensaver wakes it
and that press is consumed (no accidental note grab). `hide`/`clear` update the
pile behind the overlay without waking it. `/wall` stays the archive and returns to
`/` after the same idle period.

## v3 — maybe, someday

TTS reading messages aloud (your D2 note) · doodle pad · homelab stats · channel
rotation · everything else in `IDEAS.md`. Only if v1 is still fun in a month.

---

## Decisions

### Language — Go

Stdlib `net/http` + `html/template` + `embed` + `github.com/joho/godotenv` (`.env`
loading), JSON file, `CGO_ENABLED=0`, ~8 MB static binary, `FROM scratch` image. Rust was the other option and is the right call only if
the practice is the point; the app is small enough that the language doesn't matter for
performance.

### JSON file, not SQLite

A file behind a mutex is correct for this personal wall, and all messages are kept
indefinitely with atomic temp-file + rename writes. `GET /api/messages` uses a backward-scan
`Store.Recent(limit)` so the last 40/200 visible notes stay cheap even as the file grows;
`After`/`Owned` use binary search on the append-ordered IDs. `?limit` is capped at 200
per request, not in storage. Swap to SQLite (`modernc.org/sqlite`, pure Go) the day the
archive gets genuinely large or you want search/pagination/concurrent writers — not
before. Hidden messages stay in the JSON (flagged `hidden`) unless `clear` wipes all.

### SSE, not polling

The display is a separate process (Chromium), so the handler that receives `POST /send`
has to tell the page. Push, not poll: stdlib `http.Flusher` on the server plus a
subscriber map (~40 lines), `EventSource` in the page (three lines). Instant,
auto-reconnects, and replays anything missed via `Last-Event-ID` (the event `id:` is the
message id). A stalled subscriber whose buffer fills is evicted and its stream closed so
it reconnects; both pages resync from `/api/messages` on reconnect to pick up hide/clear
state too. A `: ping` heartbeat every 20 s keeps the connection honest. WebSockets
would add a dependency for a direction you don't need — only server → display is pushed.

### Rate limiting — send burst then cooldown

`POST /send` is limited in memory (no new dependencies/persistence) by a `Limiter` in
`main.go`: per anonymous browser-owner hash (`sha256` of `deck_anon`) allow **3 sends in
20 s**, then a **30 s cooldown**; a looser per-IP fallback allows **10 sends in 20 s** then
30 s cooldown (catches cleared cookies / no-cookie clients). Both buckets are probed
before either is consumed, and validation errors (empty/too long) don't burn quota.
`CF-Connecting-IP` is used for the client IP when present (cloudflared), otherwise the
TCP peer. Exceeded sends get `429` + `Retry-After` seconds + friendly JSON/form error
(“Slow down — try again in 30s.”); the no-JS form preserves the typed body. Reads and
`/api/mine/delete` are not limited. Denied requests do not create buckets, so random
cookies during an IP cooldown cannot grow the map; idle buckets (>1 h) are swept at most
once a minute rather than per request. `RATE_LIMIT=off` disables the limiter for
seeding/tests. Cloudflare edge rules can be added later as an outer bot/DDoS layer.

### Routes — two ports

`luckyisk.com` (port 8080, tunnelled) is only the drop form at `/`, `GET /api/mine`,
`POST /api/mine/delete` and `POST /send` (plus the vendored `/matter.min.js` and fonts
needed by the form). The display (`/`), feed (`/api/feed`) and history (`/api/messages`)
live on port 8081, bound to loopback and never referenced by cloudflared. That's how
"don't expose the display or wall" is enforced: they aren't on the public listener at
all.

### Anonymous sender history

The form remembers a visitor's own visible notes without an account. On `GET /` or
`POST /send`, if the browser has no valid `deck_anon` cookie, the server mints a 32-byte
random token (`crypto/rand`, base64url, 43 chars) and sets it `HttpOnly`,
`SameSite=Lax`, `Path=/`, one-year expiry, and `Secure` when TLS or
`X-Forwarded-Proto: https` is present. Only the token's SHA-256 hex hash is stored in
`messages.json` as an `owners` map (`hash -> []messageID`); the raw token never hits
disk. `Store.Add` records new IDs under the owner without any storage cap/eviction, and
`Clear` empties messages and owners. `GET /api/mine` reads only the
cookie (never an owner parameter) and returns that browser's non-hidden notes newest
first, same `id`/`body`/`created_at` JSON shape as `/api/messages`; hidden notes and
notes removed by `clear` disappear from it.
`POST /api/mine/delete` accepts only the cookie owner's own note ID (`Store.HideOwned`),
marks it hidden, and broadcasts the normal `hide` SSE event so the Deck removes it from
the wall too; other visitors' IDs and missing cookies get 404. `web/drop.html` fetches
`/api/mine` after each send / on load and renders a **personal Matter.js wall** (see
Look). It's device/browser-local by design: clearing cookies, incognito, another
browser/device or a shared browser means a separate/visible-to-others history.
Old `messages.json` files without `owners` load fine.

Both listeners serve three self-hosted OFL webfonts (`/fonts/caveat-latin.woff2`,
`/fonts/fraunces-latin.woff2`, `/fonts/instrument-sans-latin.woff2`) through an explicit
allowlist, plus the embedded clover favicon at `/favicon.svg` (linked from drop, display
and wall pages); nothing else under `web/fonts/` is reachable. `POST /send` returns JSON when
`Accept: application/json` (the browser form uses this) and still redirects to `/` as a
no-JS fallback.

### Look — paper & ink on an ink-wash night sky

The display is **pure black** with a sparse star field: 84 deterministic stars that pop
on and off at their own random rhythms (five uneven on/off patterns, random durations
and negative delays) and 5 occasional long, fast falling stars that sweep **down-left**:
each star appears at a point, its head streaks down the path and flares bright just
before vanishing, while its trail stretches from the appearance point to meet it; the
full tail then stays in place and phases out on its own (pure CSS compositor
animations, paused during blackout and reduced to a still star field with no falling
stars under `prefers-reduced-motion`). Notes are
**slightly translucent cream paper tiles** scaled another ~25% smaller (tighter padding, max font 44 / min 16, height target 34% of viewport) so more fit on screen, with irregular hand-cut corners, faint diagonal colored-pencil
hatching, a small hand-drawn swash under the text, paper-grain shading, soft shadow,
**Caveat** dark-ink handwriting and one deep colored-pencil accent per note (amber,
sage, dusty rose, periwinkle, terracotta) picked deterministically from the message id
so colours survive a reload. Each note also has a small right-aligned relative timestamp
at its bottom-right corner (just now, a minute ago, 3 hours ago, 2 days ago, …), derived
from `created_at` and refreshed every 30 s; notes aged 3 hours or less carry a pulsing
accent-colored glow (`.note.fresh::before`), which drops off automatically once they
age past 3 hours. Incoming notes also play the embedded notification chime
(`/msg_notif.mp3`, served on the display listener only and played by the live display
and archive pages on SSE `message` events). Landing plays a brief accent ring and glow; evicted or
hidden notes fade out with a slight blur. The display waits for Caveat to load (1.8 s
fallback) before replaying history, so the 3:2 box measurements use the real glyphs.
The drop form is a cream paper composer card on a warm near-black desk backdrop
(`#050505` with a low amber radial falloff and grain), headed “leave @lucky a note”
(also the page `<title>`), with a Fraunces headline, **Instrument Sans** UI text and
amber accents. The public `<head>` also carries Open Graph + Twitter Card
(`summary_large_image`) metadata pointing at the embedded 1200×630 `/og.png` card
(cream note on the dark desk with the clover, headline, sample handwritten note and
dashed paper-plane trail), served only on the public listener so pasted luckyisk.com
links unfurl with a rich preview. Sending posts in the background with no
reload and no query flag. Instead of a popup panel, the **whole cream composer card**
folds into a paper dart: an overlay matched to the card's exact bounds, radius and paper
shading (showing the just-sent note text for the first beat) fades the text, clips its
two paper wings from the full box into the dart silhouette around the card's centre,
and shrinks to dart size (~0.76 s). While this runs the real composer is hidden and the
hint says “folding it up…”. The dart then glides to the top-right corner (~2.8 s) along
a curved flight path with one large full loop around the middle; it slows down through
the twist (half speed, with short smooth ramps) then speeds back up along the exit,
rotating through the loop to follow the path. A **dashed cream trajectory trail** is
drawn on a separate full-viewport SVG layer behind the page content: an SVG path copies
the exact flight path (including the loop) and a masked stroke-reveal animation (same
time/arc-length frames as the plane) extends it right up to the plane’s centre as it
flies, so it behaves like a pencil tracing behind the plane. After the flight ends the
complete trace stays in place and simply fades out over ~0.65 s. Afterwards the cleared composer returns
with a soft ~0.8 s fade-in and leaves focus alone: there is no autofocus or programmatic
`focus()`, so the text box is only focused when the user taps it and mobile keyboards
do not pop up on load or after sending. Enter sends (matching the mobile keyboard's
send key), Shift+Enter adds a newline, and Ctrl/Cmd+Enter still sends; an unfinished
draft is saved to `localStorage` as you type, restored on refresh, and cleared after a
successful send. A
screen-reader-only status announces the send, while validation errors appear inline in
the hint line. After the plane lands (or when existing notes load), the hint line
becomes two short tips: “drag a note to move it around” and “hold a note still for 2
seconds to delete it” (`.note.tips`, preserved newlines). This browser's own visible
notes live directly on the **existing page
background** (no separate wall panel or header): a fixed full-viewport Matter.js layer
sits behind `main` (z-index 0 vs 1), so the warm dark desk background, radial falloff
and grain stay exactly as they are while this browser's notes drop in a staggered stream
(~0.5 s between drops, `DROP_GAP = 500`, without waiting for each note to settle first)
as 3:2 cream paper tiles (Caveat ink, colored-pencil accents, floor and side walls,
hidden roof clamp, seeded placement) and pile along the bottom of the viewport. The
header,
hint and composer card render above them; only the paper composer card catches pointer
events, so notes partly covered by the box/text still visually sit behind them while
clicks with visible notes work. Notes can be dragged with mouse/touch via Matter's
`MouseConstraint` (the stage's wheel preventDefault is removed so page scrolling still
works); holding still trembles/swells the tile after 1 s and implodes it at 2 s (moving
>10 px cancels), which calls `POST /api/mine/delete` so the note is hidden in the store
and the Deck removes it via SSE `hide`. The wall layer is hidden when there are no
notes, refreshed from `/api/mine` after each send (after the plane animation), and
adapts to a 390 px phone width. Under `prefers-reduced-motion` the plane animation is
skipped, notes appear already settled, and decorative motion and transitions are
disabled.

### The pile — Animal Stack physics

Each note is a solid box simulated with **Matter.js** (`web/matter.min.js`, vendored
into the binary, served only on the display port). Every note is wrapped to be
**roughly 3:2**: font size scales with text length, then the box width is chosen by
measuring the real wrapped height and picking the width whose width:height ratio is
closest to 1.5 (binary search, since line count only steps down as width grows) —
words never split, the width stays ≤ 78vw, and short notes widen slightly to hit 3:2.
It falls under gravity, bounces (restitution 0.12), tips if its side catches another
note, and settles with friction. Floor + left/right walls keep notes on screen (walls
sit in a collision category the cursor cannot pick). A hidden hard ceiling sits 60% of
the screen height above the top edge (`ROOF_GAP`), checked after every physics step: any
note crossing it is moved back to the limit with its upward speed turned into a small
downward bounce, so hard throws or drags far above the display always come straight
back and even the tallest note stays fully out of sight at the limit.
Notes can be grabbed and moved directly with the cursor — or touch on the Deck — via
Matter's own `MouseConstraint` (spring stiffness 0.2; cursor switches `grab` →
`grabbing`, grabbed note lifts above the pile). The render loop wakes on press and runs
while a note is held, queued drops wait for the drag to end, and a released note falls
and settles under gravity. Holding a note still deletes it: after **1 s** of stillness
the tile trembles and swells ~7% (`.holding`), and after **2 s** it plays an implosion
collapse (`.imploding`, ~0.38 s), leaves the physics pile at once, and is hidden in the
store through `POST /api/admin/hide` so it stays gone after reload; moving more than
10 px or releasing early cancels the gesture for that press. Swell and implosion are
composed into the note's translate/rotate transform (scale appended around its own
centre, `--base-transform` frozen for the collapse), so both happen strictly in place.
After an implosion the
mouse constraint ignores regrabs until the next fresh press.

The drop half is chosen from the **occupied note area per half** (`sideLoads()`): the
next note drops on the emptier side (a seeded coin flip breaks a tie), and inside that
half its column comes from `seeded(id)`, with a ±3.4° starting tilt. Everything is
deterministic, so a reload replays the same columns and pile. One note falls at a time;
the next starts when the current one sleeps, after the pile has settled enough to read
the new loads.

Pile cap: when any note rises above **6% from the top** (`CEILING_FRACTION`) — the
screen is full — the **older half** of the pile fades out at once and the newer half
wakes and resettles. `hide` removes a note and wakes the pile to close the gap; `clear`
releases everything; blackout is a curtain over a pile that still exists.

The display rebuilds the pile from `GET /api/messages` on load and on un-blackout by
replaying arrivals synchronously (same seeded columns, engine stepped to rest), then
runs rAF only while bodies are awake — idle costs nothing. `prefers-reduced-motion`
settles each arrival synchronously and snaps it in. A resize reloads the page so boxes
match the new pixel sizing.

**D5 (blank when idle) is superseded:** the screen shows the pile while there is
activity, then after 2 minutes idle the v2 media screensaver overlay takes over as the
OLED burn-in mitigation.

---

## What your spike already settled

- **Wayland, touchscreen works, `cage` runs.** Route B is alive.
- **`amdgpu_cs_ctx_create2 failed (-13)`** = no GPU access, EACCES. Add yourself to
  `render` and `video`. Harmless for black-and-text, fatal for video in v2.
- **Status bar visible** = it ran nested inside GNOME, not as a session. Not a failure;
  just not the real test. v1 does the real one.
- **`SetActive` from SSH works** = you already have a working "screen off" button today,
  before any of this is built.

---

## Open

Nothing. v0 is built — run it, use it for a few days, then v1 only if it's fun.
