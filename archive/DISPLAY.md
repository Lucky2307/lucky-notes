# The display — state machine and module contract

This is the part you actually asked for: **screensaver when idle, message wall when
something arrives**. Your instinct is right, and it's the shape I'd build. This file
specifies it. No code yet.

---

## 0. The OLED realisation (this simplifies everything)

On an OLED panel there is no backlight. **A pure black pixel is an off pixel.** So:

- "Panel off" and "showing `#000`" are the same thing for burn-in, glare and looks.
- You do **not** need DPMS to protect the screen. You need to *not draw bright static
  content*. That's a rendering decision, not a kernel one.
- `sudo tee` into `eDP-1/dpms` failing is therefore a non-event. That path is dead on
  modern atomic KMS + a Wayland compositor anyway (the driver refuses the legacy
  attribute while the connector is owned). Stop digging there.

Consequence: **the black channel is the off switch.** It always works, needs no
privileges, and on your panel is indistinguishable from powered down. Everything below
is built on that, and real DPMS becomes an optional 1–2 W optimisation, not a
requirement.

---

## 1. States

| State | What's on screen | Brightness | Entered by |
|---|---|---|---|
| `deep-idle` | `#000`, nothing else | min | 20 min with no events |
| `ambient` | rotating art / clock / stats | dim | boot, after a message, on touch |
| `message` | one message at a time, then the wall | normal | new message arrives |
| `pinned` | one channel, held | normal | admin `POST /admin/pin` |
| `blank` | `#000` | min | admin panic |

Priority: `blank` > `pinned` > `message` > `ambient` > `deep-idle`.
`dnd` is not a state, it's a flag: messages still queue, but nothing wakes the screen
and nothing makes a sound.

```
                    ┌──────────── 20 min no events ────────────┐
                    ▼                                          │
            ┌────────────┐        ┌───────────┐        ┌───────▼────┐
            │ deep-idle  │◀───────│  ambient  │◀───────│  message   │
            │  #000      │        │ dim, art  │        │  bright    │
            └────────────┘        └───────────┘        └────────────┘
                  ▲                     ▲                    ▲
                  │                     └── 90 s after queue empties
                  └──────── new message: instant wake ───────┘
```

Transitions worth spelling out:

- **Arrival from `deep-idle`**: fade from black over ~1.5 s. Never a hard cut at 3 a.m.
  Fade-in to 40 % brightness first, then settle. This is the single detail that makes
  the whole thing feel deliberate rather than alarming.
- **Queue playback**: one message at a time, 8–10 s each, 1.2 s crossfade. A burst of
  five messages doesn't become a wall of text nobody reads.
- **After the queue**: go to `ambient`, not straight to black. The screen should look
  like it's thinking, not like it died.
- **Touch / controller input**: cycles the ambient channel manually, resets the idle
  timer. The panel is a touchscreen; use it.
- **DND**: 23:00–08:00 by default. Messages queue silently; a single dim dot in the
  corner is the only evidence, and it clears when you look at it in the morning.
- **Boot**: `ambient` immediately (so you can see it's alive), `deep-idle` after 20 min.

---

## 2. Channel module contract

The point of "modular" is that adding an idea never means touching the router.

```js
// each channel is one file, default export
export default {
  id: 'messages',
  kind: 'reactive',        // 'reactive' = has priority when it has content
                           // 'ambient'  = joins the idle rotation
  priority: 100,
  weight: 0,               // ambient rotation share, relative
  minDuration: 3000,       // ms before the router may switch away

  async init(ctx) {},      // once, at load. ctx = { api, settings, bus }
  show(root, ctx) {},      // mount into the display root
  hide(root) {},           // unmount, cancel timers
  onEvent(evt) {},         // 'message', 'pin', 'blank', 'brightness'
  onTick(now) {},          // optional, ~1 Hz, for clocks/counters
}
```

Router logic is ~40 lines: pick the highest-priority channel that reports it has
content; otherwise rotate the ambient pool by `weight`, holding each for its
`minDuration` (or a per-channel `duration`).

Channels to write, in the order I'd add them:

1. `messages` — reactive, the whole point
2. `wall` — the archive grid, ambient
3. `art` — generative, ambient, animated (the actual screensaver)
4. `stats` — homelab board, ambient
5. `clock` — ambient, the one you'll leave on at night

---

## 3. How the panel actually gets controlled

Ranked by what I now know works on your box.

| # | Method | Works? | Notes |
|---|---|---|---|
| 1 | **Black channel** (`#000` fullscreen) | **yes, always** | No privileges, compositor-agnostic, OLED-equivalent to off. Primary. |
| 2 | `org.gnome.ScreenSaver.SetActive(true/false)` | yes, in a GNOME session | gnome-shell implements it: `true` → screen shield, `false` → `screenShield.deactivate()`. **Requires `lock-enabled false`**, otherwise `false` won't wake it without a password. |
| 3 | `org.gnome.Mutter.DisplayConfig` `PowerSaveMode` | untested | Real DPMS, saves ~1–2 W. Property may be read-only. Worth one attempt. |
| 4 | `chvt 2` / `chvt 1` | yes, needs root | Moves the VT away from the compositor; panel goes dark. Heavy, but bulletproof. |
| 5 | sysfs `eDP-1/dpms` | **no — tested, EACCES** | Dead end. Don't revisit. |

**Remote control from SSH** needs the graphical user's session bus, not your SSH bus:

```sh
export DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus
dbus-send --session --type=method_call --dest=org.gnome.ScreenSaver \
  /org/gnome/ScreenSaver org.gnome.ScreenSaver.SetActive boolean:true
```

That's your "turn the Deck screen off before bed" button, and it's two lines in a
script. Note it only exists if you keep a GNOME session (routes A/C). With `cage`
there's no gnome-shell, so you rely on the black channel — which, again, is free.

---

## 4. Session setup — the recommendation

Since the panel is **display only**, the cleanest thing is a *separate Wayland session*
that is not GNOME at all, but still selectable at the login screen:

```
/usr/share/wayland-sessions/deckpost.desktop
    Name=Deck Post
    Exec=cage -s -- chromium --kiosk --app=http://127.0.0.1:8080 \
         --ozone-platform=wayland --no-first-run --no-default-browser-check \
         --disable-features=Translate --user-data-dir=/home/deck/.local/share/deckpost-kiosk
```

Then: GDM autologin → `DefaultSession=deckpost` → the Deck boots straight into your
page, fullscreen, with **nothing else in the session**. No lock screen, no
notifications, no update dialog on top, no focus stealing — the entire class of
"wall display rots in a month" bugs disappears.

Escape hatch, because you will need one: log out and pick GNOME from the session menu,
or `systemctl start gdm` over SSH. The page is identical either way, so switching
routes is a 10-line file, not a rewrite.

Why not just autostart a kiosk window inside GNOME? You can (route A in `NOTES.md`),
and it's fine. But on a panel-only OLED box you gain nothing from GNOME and inherit
four ways for it to cover your screen. `cage` is less code and fewer failure modes.

**The one thing you lose with `cage`**: no `gsd-power`, so brightness is
`/sys/class/backlight/*/brightness` + a udev rule or a narrow sudoers entry. That's M2,
not M1 — start at a fixed low brightness and move on.

---

## 5. Burn-in rules (bake these into the CSS, not into a policy doc)

- No bright static element for more than ~60 s. Ever. If a channel can't animate, it
  must not be ambient.
- Global pixel shift: translate the whole layer by ±2 px every 30 s. Invisible,
  effective.
- Cap large-area luminance: backgrounds ≤ 15 % grey, no big white panels.
- Night dim 22:00–08:00: multiply brightness by 0.35.
- The `wall` channel scrolls slowly rather than sitting still.
- `deep-idle` is `#000`, not `#111`. On OLED that's the difference between off and on.

---

## 6. What to verify before building (replaces the old spike list)

1. `echo $XDG_SESSION_TYPE` → confirm `wayland` (you said it is; just make it a fact in
   the notes).
2. `cage -s -- chromium --kiosk https://example.com` on the panel: does it come up,
   fullscreen, at 1280×800, hardware-accelerated? (Go/no-go for route B.)
3. Does `dbus-send ... SetActive boolean:true` blank the panel **from SSH**, with
   `DBUS_SESSION_BUS_ADDRESS` pointed at `/run/user/1000/bus`? Does `false` wake it?
   (This is the only one I'd call genuinely uncertain.)
4. Boot → autologin → kiosk, with no desktop. Reboot twice. Does it land on your page
   both times?
5. Does the Deck's touchscreen work under `cage`? (Channel cycling depends on it.)
6. `ls /sys/class/backlight/` → note the device name for later brightness work.

---

## 7. Open decisions

Moved to `QUESTIONS.md` (D1–D5 cover quiet hours, arrival sound, playback timing, wall
retention, and what the screen shows when idle).
