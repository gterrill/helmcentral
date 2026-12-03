# ADR 0310: The blog card can open in a modal

## Status

Accepted (2026-12-02). Adds a second form to the snippet of
[ADR 0174](0174-passage-export-is-a-self-contained-card.md), played by the
player of [ADR 0250](0250-blog-player-runs-on-the-replay-controller.md).

## Context

The blog card sits in the post at the width of Ghost's content column, with a
stage 480 pixels tall. In a long post the map interrupts the writing, and a
post with several passages starts a WebGL map for each card as the page loads,
whether or not anyone plays them. The operator wanted the map behind a button
that opens it large.

## Decision

**An export option puts the card in a dialog behind a launcher.** The Export
menu's **Open from a map button** sets `modal` on the export input. Off, the
snippet is the card it always was. On, the snippet holds:

- **A launcher:** one row with a map icon, the title, the dates and "Play the
  passage". The title and dates are written into the HTML at export time, so
  the row reads before any script runs.
- **A native `<dialog>`** holding the unchanged card, with a close button in
  its head. `showModal()` puts it in the browser's top layer, so a theme's
  `overflow`, stacking and column width cannot clip or cover it, and the
  browser supplies Escape, the focus trap and the backdrop.
- **`HcPlayer.initModal`** in place of `initCard`.

**The map is made on the first open.** MapLibre measures its container when it
is created, and a closed dialog measures zero, so `initModal` calls `initCard`
from the launcher's first press, never on load. The same choice means a post
with several launchers loads no map until a reader asks for one.

**MapLibre loads on the first press too.** The modal snippet carries no
MapLibre `<link>` or `<script>`. It hands `initModal` the same pinned addresses
and SRI hashes, and the first press adds both to the page, then builds the card
when the script has loaded. While it loads, the dialog shows the title, the
dates and "Loading the map". Several launchers on one page share one load, and a
page that already has MapLibre, from an inline card or the theme, uses it as it
is. A post whose readers never press the button fetches none of the library's
800 KB.

**Opening plays; closing pauses.** The first open starts the replay as Play
does, waiting for the map to load as Play does. A later open resizes the map
and carries on from where closing paused it. A replay that had ended stays at
its end, with **Replay** on the button.

**No cooperative gestures in the dialog.** The inline card needs a modifier key
to zoom so that a reader can scroll the post past it. Inside the dialog nothing
behind the map scrolls, so the wheel and a pinch zoom the map directly.

**Closing is the reader's, and nothing is left behind.** A tap on the backdrop
closes the dialog only when the press began there too, so a pan that ends
outside the map keeps it open. Closing also puts away an open sign photo, whose
key handler listens on the whole page.

## When it can't run

The dialog shows the card's usual map error and logs the cause when the map
fails to start (no WebGL, say), when the card's data is unreadable, and when
the MapLibre script loads without defining the library. Those would fail the
same way again, so the setup runs once and a later press reopens the dialog on
the same message rather than stacking another map. The same holds for a
MapLibre script already on the page that finished without defining the library,
which fails at once rather than leaving the dialog loading.

A script that cannot be fetched is different, because the network may come
back. A failed script leaves the page, and the next press asks for it again,
clearing the error and showing "Loading the map" with the button back. Every
launcher on the page can retry, and launchers pressed together share the one
new request. A failure that lands while the dialog is closed is retried on the
next open the same way.

A reader who closes the dialog while the script is still loading, or reopens it,
causes no second load and no second map. The load that is in flight builds
the map for whichever open finds it done; if the dialog is shut by then, the
next open builds it and plays.

A stylesheet that fails is logged and named in the card's notice, and the map
still plays. The failed stylesheet also leaves the page, so a retried load asks for it again.
That holds when the page already has MapLibre too: the press still adds the
stylesheet if the page lacks this card's address, and a failure there shows the
same notice.

## What leaves the boat

Nothing new. The launcher repeats the title and dates the card already carries,
and the extra markup is counted against the 3 MB limit like the rest.

## Rejected

- **A poster image as the launcher.** A still of the track was mocked up beside
  the icon row. It costs 50 to 150 KB of the photo budget, about one sign photo,
  and the operator chose the icon row.
- **Replacing the inline card.** Some posts want the map in the text. The modal
  is an option, and the inline card stays the default.
- **A hand-built overlay `<div>`.** It would need its own focus trap, Escape
  handling and stacking fight with each theme. `<dialog>` is Baseline and does
  all three.
- **`command` and `commandfor` on the launcher.** They would open the dialog
  without script, but sit outside the project's Baseline 2024 target, and the
  player has to run on open anyway.

## Consequences

- Cards already pasted keep the inline form. Re-export to get the launcher.
- The player gains an entry point, and its built text is still checked for
  React and `/api/` addresses.
