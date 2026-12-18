# Lucky's Deck — screen + homepage project

Notes only. Nothing built. Read order: `PITCH.md` (plain-English what & why) → this →
`ARCHITECTURE.md` → `DISPLAY.md` → `IDEAS.md` → `QUESTIONS.md` (what's still open).

**v3:** your answers are in (Wayland, OLED, cloudflared, panel-only display, public +
secret link, SteamOS dual-boot kept but unused). Two findings from this round:

1. **Your `sudo tee .../eDP-1/dpms` → permission denied is the expected result, not a
   misconfiguration.** That attribute is refused while a Wayland compositor owns the
   connector. Dead end, closed.
2. **On OLED, a black pixel is an off pixel.** No backlight, nothing to leak. So "panel
   off" doesn't need DPMS at all — a fullscreen `#000` channel is equivalent for
   burn-in, glare and looks, needs no privileges, and always works. That deletes the
   hard part. The state machine this unlocks is in `DISPLAY.md`.

---

## 1. Verdict on your idea

**"Anyone with the link can leave an anonymous message that pops up on my Deck."**

Technically: **easy** — one small service, one static page, one display page. A weekend.
Socially: **the hard part**, and it's not code.

Why it's good:
- It's a *social object*. The screen is in a room; a message arriving is something
  other people can witness. Rare for a homelab toy.
- The Deck is already on. Marginal cost ≈ zero.
- The reverse direction is the real magic: **a QR code on the Deck screen** pointing at
  the drop link, so anyone in the room joins without you sending anything.

Why it goes quiet after ~10 days:
- Guestbooks fill up, then nobody visits.
- Anonymous + public URL = spam magnet the moment the link leaks. It will leak.
- You SSH in, so messages are invisible to *you* unless someone's near the Deck.

**Conclusion, which you've already landed on: build a screen with states/channels**, not
a message app. The screensaver is the resting state; a message interrupts it; then it
settles back. That's the whole product.

---

## 2. Platform — settled facts

| | |
|---|---|
| OS / session | Debian 13, GNOME, **Wayland** |
| Panel | internal, **OLED**, panel-only display, 1280×800 |
| Edge | **cloudflared** tunnel (no nginx in front) |
| Gateway | **public + secret link** (long random slug in the URL) |
| SteamOS | still installed, dual-boots, unused in server mode |
| DPMS | sysfs write refused (closed, see above) |

**What Debian being Debian means:** no immutability tax. apt, systemd units, `/etc`,
`/usr/local` all normal. No "survives the next OS image" checklist. That whole concern
is gone; ignore any SteamOS advice you see elsewhere.

**What cloudflared being the only edge means:** you have no nginx buffering to worry
about. And the display talks to `127.0.0.1:8080` directly, so its event stream never
touches Cloudflare at all — only the public POSTs do, and those are not streams. The
"SSE through a proxy" problem simply doesn't exist in this topology. (If you ever
expose the feed publicly: cloudflared only streams when `Content-Type: text/event-stream`
is set, and that was buggy before 2025.)

**What the dual-boot is good for:** a free recovery OS and a known-good boot if Debian
breaks. Two practical notes: occasionally boot it to pick up Deck firmware/BIOS (that
only arrives through SteamOS), and check `efibootmgr -o` if a Debian GRUB update ever
reorders the boot entries. Nothing else needed.

**What OLED means for design:** you're not protecting a backlight, you're protecting
*drawn bright pixels*. So the rules in `DISPLAY.md §5` are CSS rules: no static bright
frame for long, pixel-shift, dim, `#000` for off. Animated generative art is the
*ideal* screensaver on this panel, not a compromise.

**Display route, recommendation:** a dedicated **`cage` Wayland session**, selectable at
GDM (so GNOME is still there if you log out and pick it). Panel-only + OLED is exactly
the case where this wins: nothing else exists in the session to steal the screen, and
you lose nothing by not having GNOME, because black is off. Details + escape hatch in
`DISPLAY.md §4`.

---

## 3. Architecture

**A. Everything on the Deck, behind your cloudflared tunnel.** One box, no cost, data at
home, edge already exists. The app binds `127.0.0.1:8080`; cloudflared ingress points
your subdomain at it. `POST /api/send` (public, Turnstile, rate-limited) → SQLite →
`GET /api/feed` (SSE, localhost only) → display. Display page and API share an origin,
so no CORS.

Keep in pocket: **B.** small VPS if Deck uptime bugs you. "Always up" is the only thing
A can't give you, and it's the only real weakness. Not worth solving on day one.

---

## 4. What I'd build

**"Deck Post"** — the pitch is in `PITCH.md` (short, plain English). The spec is
`ARCHITECTURE.md` for the service side and `DISPLAY.md` for the screen: states, channel
modules, and how the panel is controlled.

---

## 5. Risks that are left

- **Spam.** Secret slug + Turnstile + per-IP rate limit + 500-char cap. Hash IPs, keep
  30 days.
- **XSS / injected content.** `textContent` only, no link previews (someone *will* send
  a horrible thumbnail), emoji allowlist.
- **It's a screen in your home.** Whatever's sent is visible to whoever's there.
  Queue-and-fade is the mitigation, blackout button is the backstop, DND window is the
  third.
- **Arrival at 3 a.m.** The fade-in-from-black and DND rule exist for exactly this.
  Don't skip them as polish.
- **This used to be "GNOME steals the screen"** — the `cage` session removes it. If
  you fall back to the in-GNOME kiosk window, that risk comes back and you'll need the
  five gsettings (`lock-enabled false`, `idle-delay 0`, banners off, etc.).
- **Deck reboots.** Display reconnects and replays unseen messages from `localStorage`.

---

## 6. Spike (short list — full version in `DISPLAY.md §6`)

1. `cage` + chromium kiosk comes up fullscreen on the panel, hardware-accelerated.
2. GDM autologin lands on that session, twice through a reboot.
3. `org.gnome.ScreenSaver.SetActive` from SSH blanks/wakes (optional bonus; only if you
   keep a GNOME session).
4. Touchscreen works under `cage` (channel cycling).

---

## 7. Open decisions

Everything still open — decisions, inputs I need, concerns to sign off, and spike
results — is in `QUESTIONS.md`. One place to answer; blanks mean "use the default".
