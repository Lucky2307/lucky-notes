# Open questions & concerns

> **Answered.** The decisions and facts from this file are folded into `PLAN.md`.
> Kept as the record — no need to edit further.

Everything I still need from you, in one place. Type after the **Answer →** line.
**Blank = go with the default (in bold).** Skip anything you don't care about.

Already settled (from your last message) — say so if any is wrong:

| | |
|---|---|
| OS / session | Debian 13, GNOME, **Wayland** |
| Panel | internal, **OLED**, panel-only display, 1280×800 |
| Edge | **cloudflared** tunnel (no nginx) |
| Who can send | **public + secret link** |
| Dual boot | SteamOS still installed, unused in server mode |
| Where it runs | **everything on the Deck** |
| Sysfs DPMS (`eDP-1/dpms`) | dead end — writing it is refused (expected) |

---

## A. Decisions — product behaviour

### D1. Quiet hours — is the screen in a room you sleep in?
- yes → 23:00–08:00, no sound, no wake, messages wait (**default**)
- no → no quiet window needed
- custom window / timezone: `______ to ______`, TZ `______`

**Answer →** No.

### D2. Sound when a message arrives?
- silent (**default**)
- soft chime (fades in, quiet)
- spoken aloud (TTS voice reads the message — fun, slightly creepy)

**Answer →** Silent for now, but the TTS sounds like a fun idea. Put that idea in the back for later.

### D3. Playback timing
Defaults: one message at a time, 8–10 s each, 1.2 s crossfade; more than 5 waiting → the
rest go quietly to the wall. Limits: 1 send / 20 s and 10 / day per person.
- keep defaults (**default**)
- tweak: duration `___` s, burst cap `___`, limits `___`

**Answer →** I don't expect high traffic to this (maybe 1 message every hour), so keep default.

### D4. The wall (archive) — how long do messages stay?
- forever (**default**)
- fade out after 30 days
- keep only the latest 200

**Answer →** Keep latest 200

### D5. What shows when idle?
- rotate the ambient pool: art → stats → clock (**default**)
- pin one channel: `________` (art / stats / clock / wall)
- channels to include in rotation, in order: `________________`

**Answer →** For now, keep it blank. But I do have an idea of showing random videos/photos/art (manually provided).

### D6. Names on messages
- optional nickname shown (**default**)
- strictly anonymous, no name at all
- nickname required (so you know who it's from, sort of)

**Answer →** Anonymous. No name whatsoever.

### D7. The secret link
- one shared link for everyone (**default**) — simplest; rotate it when it leaks
- a separate link per friend — you know whose leaked, and revoke just that one

**Answer →** One shared link.

### D8. Moderation
- show immediately in the room, you hide what's bad after the fact (**default**)
- hold every message for your approval first (safer, slower, more work for you)

**Answer →** Show immediately. I am mostly alone in my room.

### D9. How you control it (hide, blackout, pin, rotate link)
- small admin page on a separate hostname, token-protected (**default**)
- SSH commands only

**Answer →** SSH only.

### D10. First version scope
- text messages only, ship, then add doodles / voice notes (**default**)
- include the doodle pad from day one (draw with a finger on the phone)

**Answer →** Text messages only. Additional features later.

---

## B. Inputs I need (facts, not opinions)

### I1. Hostnames
Which hostname for the drop page and for admin? (e.g. `deck.example.com`,
`admin.deck.example.com`)

**Answer →** `luckyisk.com`

### I2. cloudflared setup
- dashboard-managed tunnel (Public Hostnames in the Cloudflare UI)
- local `config.yml` on the Deck (I write the ingress block)

**Answer →** Dashboard managed tunnel.

### I3. Backend language — what are you happy to maintain?
- Python 3 (already on Debian, no build, SQLite built in) (**default**)
- Go(one static binary)
- Node / Bun

**Answer →** Need further discussion, but thinking of Go or Rust.

### I4. How should the app run?
- native systemd service (**default**)
- Docker / compose (if you already run it on the Deck)

**Answer →** Docker compose.

### I5. Timezone and clock
TZ `________`, clock `24h / 12h` (default 24h)

**Answer →** 24h

### I6. Confirm the Deck never suspends
It's on AC 24/7 and sleep/suspend is disabled, right? (If it suspends, the server and
the screen both vanish.) `yes / no`

**Answer →** Yes. SSH/servers runs all the time, but currently screen still go off.

### I7. Word filter language(s)
English only, or also `________`?

**Answer →** No need to filter language.

---

## C. Concerns to sign off

Each one is already mitigated in the plan — I just want a yes that you're OK with it.

### C1. The link will leak eventually
It's on the public internet with no accounts. Mitigations: 24+ char random slug,
invisible Turnstile, per-IP rate limits, 500-char cap, one-tap hide and slug rotation.
**OK?** (`yes / no`)

**Answer →** No need for mitigations. Though I'm thinking of having the char cap and a killswitch.

### C2. If the Deck is down, the drop page is down too
The site lives on the Deck (and so does the tunnel). During a reboot or outage, senders
get a plain "can't reach it" page and their message is not saved — nothing queues
elsewhere. Acceptable for v1? (A VPS would fix it later if it annoys you.)
**OK?** (`yes / no`)

**Answer →** Yes, server is only up when the deck is up.

### C3. Rate limits vs guests on your Wi-Fi
Everyone at your place shares one public IP, so an IP-only limit would treat your
guests as one person. Fix: a loose IP limit + an anonymous browser-token cookie on the
drop page. It's a functional cookie, no tracking. **OK?** (`yes / no`)

**Answer →** No. See answer C1.

### C4. The screen is public to the room
By default anything sent shows automatically when it arrives — including something
you'd rather your family didn't see at 9pm. You can hide it or blackout from your
phone, and quiet hours pause it. (Or pick hold-for-approval in D8.) **OK?** (`yes / no`)

**Answer →** Yes.

### C5. Kiosk session = no desktop on the panel
Running the screen as a dedicated `cage` session means GNOME isn't there on the panel
anymore. To get a desktop you log out and pick GNOME (or `systemctl start gdm` over
SSH). **OK?** (`yes / no`)

**Answer →** Yes.

### C6. `cage` on the Deck's GPU is unverified
It's the first spike item. If it misbehaves, fallback is a kiosk window inside GNOME —
works the same, just needs the lock/notification/blanking keys and has slightly more
ways to get covered by something. **OK with that fallback?** (`yes / no`)

**Answer →** Yes.

### C7. No notifications on your phone
Your phone won't buzz. Senders just see "sent" on the page; you find out by walking
past the screen (or by the chime if D2 enables it). **OK?** (`yes / no`)

**Answer →** Yes.

### C8. Burn-in rules rule out static bright stuff
No fixed bright clock or static white dashboard sitting for hours. Everything idle is
dim, moving or shifting by a pixel; black is the resting state. That's the deal on
OLED. **OK?** (`yes / no`)

**Answer →** Yes.

---

## D. Spike results — optional, when you're next at the Deck

Full detail and reasoning in `DISPLAY.md §6`. Blank = "not checked yet"; I'll build for
route B and keep the GNOME fallback ready.

### S1. Session type
`echo $XDG_SESSION_TYPE` → expect `wayland`. Result: `______`

**Answer →** Wayland.

### S2. Does `cage` + Chromium come up?
`cage -s -- chromium --kiosk https://example.com` (needs `apt install cage chromium`):
fullscreen, 1280×800, looks smooth? (go / no-go for the clean route)

**Answer →** It does come up all smooth, though the status bar is still there and the terminal shows `amdgpu: amdgpu_cs_ctx_create2 failed. (-13)` 

### S3. Blank/wake from SSH (only matters for the GNOME fallback)
With `DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus`, does
`dbus-send ... org.gnome.ScreenSaver.SetActive boolean:true` blank the panel and
`boolean:false` wake it? (`yes / no / skipped`)

**Answer →** Yes.

### S4. Reboot test
GDM autologin → Deck Post session → lands on the page, twice in a row? (`yes / no / skipped`)

**Answer →** Skipped.

### S5. Touchscreen under `cage`
Does tapping the panel register? (needed for tap-to-cycle channels) (`yes / no / skipped`)

**Answer →** Yes.

### S6. Hardware details
`ls /sys/class/backlight/` device name: `____________`; page resolution / DPR seen:
`____________`

**Answer →** Skipped.
