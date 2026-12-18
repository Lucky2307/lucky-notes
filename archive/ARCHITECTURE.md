# Architecture plan — "Deck Post" + channel shell

Status: **proposal, nothing built.** Target: Debian 13 + Wayland on the Deck, OLED
panel (only display), behind **cloudflared**. Display design lives in `DISPLAY.md`;
this file is the service side.

---

## Topology

```
  friend's phone                the internet               the Deck (Debian 13)
┌───────────────┐            ┌──────────────┐          ┌────────────────────────────┐
│ /drop/<slug>  │──HTTPS────▶│ Cloudflare   │          │ cloudflared (ingress rule) │
│ static page   │            │ edge         │          │  deck.example.com          │
└───────────────┘            └──────┬───────┘          │            │               │
                                    │ tunnel           │            ▼               │
                                    └─────────────────▶│     127.0.0.1:8080         │
                                                       │     ┌────────────────────┐ │
                                                       │     │ app                │ │
                                                       │     │  /drop /api /admin │ │
                                                       │     │  SQLite + SSE      │ │
                                                       │     └────────────────────┘ │
                                                       │            ▲               │
                                                       │  cage Wayland session      │
                                                       │   └─ chromium --kiosk      │
                                                       │      ──▶ 127.0.0.1:8080/   │
                                                       └────────────────────────────┘
```

One origin. The display loads `http://127.0.0.1:8080/` **directly** — its event stream
never crosses Cloudflare. Only the public sender POSTs traverse the tunnel, and those
are ordinary request/response. No CORS, no second static host, no proxy-buffering
problem.

---

## Data model (deliberately tiny)

```
messages
  id          INTEGER PK
  kind        TEXT      'text' | 'doodle' | 'voice'
  body        TEXT      plain text, ≤ 500 chars, never HTML
  nick        TEXT      optional, ≤ 24 chars
  media_path  TEXT      nullable
  created_at  INTEGER   unix
  ip_hash     TEXT      salted sha256, nulled after 30 days
  status      TEXT      'queued' | 'shown' | 'hidden'
  shown_at    INTEGER   nullable

settings      -- JSON: slug, pinned channel, blank flag, dnd window, rotation weights
```

`last_seen_id` lives in the display's `localStorage`. No server-side cursor.

---

## API

Public (rate-limited, Turnstile, via the tunnel):

| Method | Path | Notes |
|---|---|---|
| `POST` | `/api/send` | `{body, nick?}` → `201 {id}`. 1 / 20 s per IP, 10 / day per IP. |
| `POST` | `/api/upload` | doodle / voice, `multipart`, 1 MB cap, 1 / 60 s per IP (M2) |
| `GET`  | `/api/page?after=<id>` | JSON fallback, `Cache-Control: no-store` |

Local only (display → `127.0.0.1:8080`, **not** routed through cloudflared):

| Method | Path | Notes |
|---|---|---|
| `GET`  | `/api/feed` | `text/event-stream` — `message`, `pin`, `blank`, `dnd`. Heartbeat comment every 20 s. |
| `GET`  | `/api/state` | full snapshot on display boot |

Admin (`Authorization: Bearer <token>`, also local-only or via a second tunnel hostname):

| Method | Path |
|---|---|
| `POST` | `/admin/hide/:id` |
| `POST` | `/admin/clear` |
| `POST` | `/admin/pin` `{channel}` |
| `POST` | `/admin/blank` (panic) |
| `POST` | `/admin/dnd` `{from, to}` |
| `POST` | `/admin/slug` (rotate share link) |

Keep the admin routes off the public hostname. A second cloudflared ingress rule
(`admin.deck.example.com` → same port, gated by token + Cloudflare Access if you want
belt and braces) is the cleanest split.

**Transport:** display uses **SSE on localhost** (no proxy in the way, so no buffering,
no timeouts beyond your own). The `/api/page` poll stays as a reconnect fallback.

---

## Display client

Specified in **`DISPLAY.md`**. Short version: one page, channel router, four modules
(`messages`, `wall`, `art`, `stats`), state machine `ambient → message → ambient →
deep-idle(#000)`, DND window, touch to cycle. The page never runs privileged and has
no portable way to power the panel — it doesn't need one, because black is off on OLED.

Service side keeps a small `iframe`-free contract: display asks `/api/state` at boot,
opens `/api/feed`, stores `last_seen_id`, and if more than 5 messages are pending
skips straight to the newest.

---

## Public page (`/drop/<slug>`)

- ~15 KB static HTML/CSS/JS, mobile-first: one textarea, optional nickname, Send.
- No account, no email, no cookies. Echo the last 3 messages from this session so
  people know it worked.
- Turnstile invisible widget. On failure show "queue full", never a raw error.
- `noindex`, no previews, no embeds.
- Slug: 24+ random chars. It *is* the credential. Rotate if it leaks.

---

## Deployment on Debian

**App service** — native, systemd system unit (or compose if you already run it):

```
/srv/deckpost/            app + deps
/srv/deckpost/data/       SQLite + media
/etc/systemd/system/deckpost.service     → 127.0.0.1:8080 only
```

**Tunnel** — cloudflared already runs; add ingress. Managed tunnels use the dashboard
(Public Hostnames), config-file tunnels use:

```yaml
# ~/.cloudflared/config.yml (or /etc/cloudflared/config.yml)
ingress:
  - hostname: deck.example.com
    service: http://127.0.0.1:8080
    # optional: strip and lock down admin paths here
  - hostname: admin.deck.example.com
    service: http://127.0.0.1:8080
  - service: http_status:404
```

Nothing else in front. No nginx, no Caddy, no TLS on the box — Cloudflare terminates.

**Display session** — a custom Wayland session running `cage` (not inside GNOME), with
GDM autologin pointed at it. Exact `Exec=` line and escape hatch in `DISPLAY.md §4`.
No gsettings needed; there is no desktop to interfere.

---

## Notes on the edge (cloudflared-specific)

- **The display never goes through the tunnel** — SSE is localhost. Don't add nginx;
  the "proxy buffering kills SSE" advice you'll find online doesn't apply here.
- If you ever expose `/api/feed` publicly: `Content-Type: text/event-stream` is what
  makes cloudflared stream instead of buffering (pre-2025 builds were buggy; current
  ones are fine). Not needed for this design.
- **Uploads**: cap body size in the app. Cloudflare also caps request body (100 MB on
  free, far above your 1 MB), but don't rely on the edge for your limit.
- **Client IP**: you need the real sender IP for rate limiting. cloudflared sets
  `CF-Connecting-IP` / `X-Forwarded-For`; trust those only on requests arriving via the
  tunnel, and only if nothing else can reach the port. Binding `127.0.0.1` is what makes
  that safe.
- **Turnstile** needs your site key + secret key; verification is one POST to
  `siteverify` from the app. Works fine from the Deck (outbound only).
- Consider a Cloudflare WAF rate-limit rule on `POST /api/send` as a second layer, but
  the app's own SQLite limiter is the one that must be right.

---

## Security checklist

- [ ] Every user string rendered as `textContent`. No `innerHTML`, ever.
- [ ] Profanity filter on write *and* a hide button. Filter early, moderate late.
- [ ] Turnstile on `/api/send` and `/api/upload`.
- [ ] Rate limit per hashed IP; hash includes a per-install salt.
- [ ] `CSP: default-src 'self'; img-src 'self' data:; media-src 'self'; style-src 'self'; frame-ancestors 'none'`
- [ ] Admin token: 32 random bytes, constant-time compare, never sent to the display page.
- [ ] `/admin/*` not reachable on the public hostname.
- [ ] Uploads: size cap, mime allowlist, re-encode images, served from a path that never executes.
- [ ] No internal hostnames/services in the public page, feed, or error bodies.
- [ ] Browser runs with a throwaway profile, no saved logins.
- [ ] Blackout reachable in one tap from your phone. That's the panic button.
- [ ] Rate-limit state survives restart (SQLite, not a Map).

---

## Milestones

**M0 — Spike (~30 min, no code).** The six checks in `DISPLAY.md §6`. Record results at
the top of `DISPLAY.md`. Decides whether the display boots straight to `cage` or you
fall back to an in-GNOME kiosk window.

**M1 — MVP (one weekend)**
- App: SQLite, `POST /api/send`, `GET /api/feed` + `/api/state`, `/admin/*`, systemd unit.
- cloudflared ingress for `deck.` and `admin.`.
- `/drop/<slug>` with Turnstile + rate limit.
- Display: router + `messages` + `wall` + `art` + `deep-idle` black + DND.
- `cage` session + autologin; survives reboot.
- Ship to friends. **Stop. Use it for a week before adding anything.**

**M2 — only if you still like it**
- QR code in ambient mode pointing at `/drop/<slug>`.
- `stats` channel (homelab board — the one that earns rent).
- Doodle pad or voice notes.
- Brightness control (udev rule on `/sys/class/backlight`, or `gsd-power` D-Bus if on GNOME).

**M3 — garden or graveyard.** Whatever's left in `IDEAS.md`. New channel = new file,
never a new dependency.

---

## Non-goals for v1

Accounts, phone push notifications, multi-display, DMs, editing, threads, reactions,
analytics, a frontend framework, a build step, a "proper" admin UI. Each is a reason
the project stalls.
