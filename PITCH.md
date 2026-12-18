# Deck Post — the pitch

**In one line:** your Steam Deck's screen becomes a living wall for the room — calm
art and quiet server stats when nothing's happening, and it wakes up when a friend
writes to it.

## The problem

The Deck is already sitting there, on, running your stuff. Its screen is off, because
the only way you talk to it is SSH. You have a beautiful OLED screen you never see.

## The idea

Two small halves:

- **On the Deck:** a full-screen page that never sleeps. When idle it drifts through
  dim, slow-moving art, a clock, and little live stats from your homelab. After 20
  quiet minutes it goes black — on OLED that's genuinely off.
- **On the web:** a plain little page at a secret link where anyone can leave an
  anonymous message. No account, no app.
- **The trick:** the Deck's own screen shows a QR code. Someone standing near it
  scans, types, sends — and the screen wakes, fades in, shows their note for a few
  seconds, then settles back to art. Later, everything is still pinned to the wall.

## Picture it

**2pm** — a slow, dim ribbon of colour drifts across the screen, CPU temperature tucked
in a corner. Nobody's touching it.

**9pm** — a friend types "your deck is a spaceship". The art fades out, the note fades
in big and bright for ten seconds, then the art comes back.

**3am** — it stays black. A tiny dot means one message is waiting. It's still there at
breakfast.

## Why it's different

A guestbook is a page you have to remember to visit. This lives in the room. The
message is the surprise; the art and stats are the everyday. It's less "website" and
more "a lamp that listens".

## What it costs you

Nothing new. Same box, same tunnel, same domain. One small service on the Deck, a
page behind your domain, no accounts, no apps, no monthly bill. Turn it off and
nothing else cares.

## Where it starts

All of the above is the destination. The first version is one thing: a black screen,
a note, twelve seconds, black again. The art, the stats and the QR code only happen if
that still makes you smile after a week. Order of work: `PLAN.md`.

**The sentence to remember it by:** a lava lamp that can receive texts.
