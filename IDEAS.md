# Idea catalog

Tags: **S** ≈ an evening · **M** ≈ a weekend · **L** ≈ a week+.
★ = how much I'd actually want it on my own wall. Subjective, opinionated.

---

## Tier 1 — message-adjacent (same plumbing as your idea)

Everything here is "someone else's phone POSTs something, the Deck shows it".
Build the plumbing once, get all of these.

| Idea | What it is | Cost | ★ |
|---|---|---|---|
| **Deck Post** | Anonymous note appears on screen, fades after a minute, archived to a wall | S | ★★★★★ |
| **QR doorbell** | Big QR on screen → guest scans → sends a note from their phone in 10s. No link sharing | S | ★★★★★ |
| **Doodle pad** | Draw with a finger on your phone; strokes animate onto the Deck live | M | ★★★★★ |
| **Polaroid wall** | Notes accumulate into a collage; the screen becomes a growing mural | M | ★★★★ |
| **Voice note** | Hold to record 5s, plays on the Deck speakers with a waveform. Cursed, delightful | M | ★★★★ |
| **TTS pager** | Message gets read aloud by a synthesized voice (piper/espeak). Haunted house vibes | M | ★★★★ |
| **Soundboard** | Friends trigger sounds on your speakers. Chaotic. Needs hard rate limits | S | ★★★ |
| **Live poll** | "Pizza or tacos?" — friends vote from the link, bars animate on screen | M | ★★★ |
| **Ask the Deck** | Friends submit yes/no questions; the screen answers like a magic 8-ball | S | ★★★ |
| **AMA queue** | Questions stack up; you answer from your phone; answers appear | M | ★★★ |

**Note:** the QR code is the whole trick. A message wall nobody knows about is dead
weight; a QR code on the screen turns every person in the room into a user.

---

## Tier 2 — the screen as a homelab instrument

This is the category that earns its keep every single day, unlike messages.

| Idea | What it is | Cost | ★ |
|---|---|---|---|
| **Status board** | CPU/GPU temp, RAM, disk, containers up/down, uptime, net throughput, sparklines | M | ★★★★★ |
| **"Everything is fine" board** | One glanceable state: green = all services up, red + name = something's down. Enormous at 3am | S | ★★★★★ |
| **SSH attack map** | Geo-IP failed logins, arcs on a dark world map, live. Security canary + looks incredible | M | ★★★★ |
| **Live log ticker** | nginx access log / journald as a news ticker or fake CRT terminal | S | ★★★★ |
| **Download queue** | Active torrents / Steam downloads, progress bars | S | ★★★ |
| **Tailscale peers** | Who's connected, which devices are online | S | ★★★ |
| **Pi-hole / DNS stats** | Blocked count ticking up, top blocked domains | S | ★★★ |
| **Backup / cron heartbeat** | Last successful backup, next run, any failures | S | ★★★★ |

---

## Tier 3 — ambient art (what it does when nothing is happening)

| Idea | What it is | Cost | ★ |
|---|---|---|---|
| **Generative art** | Shaders/particles/perlin flow, runs forever, animated = OLED-safe | M | ★★★★★ |
| **Pixel clock** | Flip-clock or pixel-art clock, changes every minute | S | ★★★★ |
| **Photo frame** | Rotates a folder of photos; friends can upload via the same link | S | ★★★★ |
| **Mood light** | Full-screen solid color, changeable from the web page. Turns the Deck into a lamp | S | ★★★★ |
| **Weather-as-art** | Sky gradient + palette driven by real local weather | S | ★★★★ |
| **Aquarium / terrarium** | Little pixel creatures living on your screen | M | ★★★★ |
| **CRT terminal** | Fake (or real `btop`) terminal, scanlines, occasional fake commands | S | ★★★ |
| **Vinyl / lava lamp** | Rotating record with now-playing; or a shader lava lamp | M | ★★★ |
| **Countdown wall** | Release dates, birthdays, trips — big type, days remaining | S | ★★★ |
| **RSS / news ticker** | Headlines crawl along the bottom | S | ★★ |

---

## Tier 4 — Steam-native (only if you actually run Steam on this box)

Data is local: `~/.steam/steam/` (playtime, library), Steam Web API, or the client logs.
On Debian this tier is optional — skip it entirely if the Deck is purely a server.

| Idea | What it is | Cost | ★ |
|---|---|---|---|
| **Library shelf** | Your games as a rotating shelf of cover art, like a bookshelf | M | ★★★★ |
| **Playtime wall** | "You've spent 412 hours in this." Bar chart, mildly confronting | S | ★★★ |
| **Game of the day** | Random pick from the backlog with cover art and "why not" | S | ★★★★ |
| **Friends online** | Who's playing what, right now | S | ★★★ |
| **Achievement feed** | Recent unlocks, rare achievements | S | ★★★ |
| **"Deck is a server"** | Its own stats presented as a game HUD — temp, fan, wattage | S | ★★★★ |

---

## Tier 5 — interactive / multiplayer

| Idea | What it is | Cost | ★ |
|---|---|---|---|
| **Mini r/place** | 128×80 canvas, friends paint, one pixel per 30s | M | ★★★★★ |
| **Turn-based games** | Chess / Go / Connect-4 by mail, board on the wall | L | ★★★ |
| **Live drawing** | See Tier 1 doodle pad — the live-stroke version is the fun one | M | ★★★★★ |
| **Knock knock** | Button on the page pulses the screen + chimes, to get your attention from the room | S | ★★★ |
| **Shared grocery list** | Anyone adds items from their phone; big readable list on screen | S | ★★★★ |
| **Chore / reminder board** | Synced from a shared list, checkable from the phone | M | ★★★ |

---

## Combos worth considering

**The one I'd build:** *Deck Post + QR + channel rotation.*
Message channel when someone sends something → art channel when idle → status board
if a service dies → back to art. One page, four modules, feels alive.

**The one that pays rent:** *Status board + "everything is fine" + SSH attack map.*
No social dependency, useful every day, and the attack map is genuinely beautiful.

**The one that wins guests over:** *QR doorbell + doodle pad + TTS pager.*
People draw something stupid on their phone, it animates onto your wall, then a robot
voice reads it out. That's a party trick.

---

## Anti-ideas (sound good, aren't)

- **Full Home Assistant dashboard.** You already have HA on a phone. A wall panel is
  a different product; don't rebuild it here.
- **Video / streaming.** The Deck can do it, but it's a worse TV and it fights
  gamescope.
- **Crypto / stock ticker.** Noise you'll stop reading in three days.
- **"Notify me when the build finishes."** That's a phone notification, not a wall.
- **Anything requiring you to look at the screen while working.** You SSH in. The
  screen is for *other people* and for *glancing*, not for reading.
