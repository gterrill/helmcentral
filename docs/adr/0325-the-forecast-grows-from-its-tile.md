# ADR 0325: The Forecast Grows From Its Tile

## Status

Accepted (2026-12-30). Amends [ADR 0171](0171-one-router-owns-the-app-location.md): the
router tells its subscribers about a move through a presenter, which may
animate it.

## Context

Two dashboard tiles, Today & Now and Depth & Tide, open the Forecast page. The
page replaced the board in one frame, with nothing to show which tile it came
from or where Back would return.

The browser's View Transitions API draws that link by morphing one element
into another. Three facts shaped its use here:

- **Helmcentral is a single-page app.** The CSS-only form
  (`@view-transition { navigation: auto }`) covers full page loads, so the app
  has to start each transition itself.
- **The router is an external store.** React applies a
  `useSyncExternalStore` update synchronously, and `<ViewTransition>` animates
  only React transitions. The component would never run.
- **A captured element ignores taps.** By default the browser captures the
  whole page. In Chromium and WebKit a tap on the alarm banner then did
  nothing until the animation ended. Giving the banner its own transition name
  left it just as dead.

## Decision

### 1. The router hands each move to a presenter

`createAppRouter` takes an optional `present(move, show)`. The router still
writes the location and the address synchronously. Only the notification to
subscribers passes through the presenter, which calls `show` at once or inside
a transition. Subscribers read the latest snapshot, so a late or repeated
`show` cannot display an old location.

`navigate` accepts an `origin`, the id of the tile that was tapped. The router
passes it on and knows nothing of the DOM.

### 2. Only the tile and the page are captured

The root carries `view-transition-name: none` while the animation runs, and the
overlay lets taps through. The rest of the screen changes at once and stays
live. **An alarm can be acknowledged at any point in the animation.** Any later
transition has to keep this property.

### 3. The animation gives way whenever it would mislead

The move is instant, as before, when:

- the browser lacks the API, or the operator asks for reduced motion
- the browser has already animated the move, as the iOS swipe back does
- the forecast code has not loaded, since the tile would grow into a loading
  message
- a dialog or sheet is open, since the animation would paint over it
- the tile is off screen
- the page was not opened from a tile, or Back leads to another dashboard page

The app fetches the forecast code when the browser is idle after start-up, so
the first tap normally animates.

### 4. The presenter owns the scroll

The window scrolls every page. The short loading message used to clamp it to
the top as a side effect, and the early fetch removes that message. The
presenter therefore opens the forecast at its top, animated or not, and an
animated return puts the window back where the tile was tapped.

On Back, the browser restores the dashboard's scroll after `popstate` and
before it pictures the old page. The presenter reverses that for the one frame,
or a phone would show a blank stretch of the forecast shrinking away.

### 5. The API is an enhancement

The project targets Baseline 2024, and view transitions reached Baseline in
October 2025. The operator accepted the exception on 2026-12-30. An older
browser gets the instant change and no polyfill. Wall displays are left out.

## Alternatives rejected

- **`<ViewTransition>` with the router moved into React state.** ADR 0171 took
  the location out of React state for good reasons, and a 200 ms effect does
  not outweigh them.
- **A cross-fade of the whole page.** It captures the root, and the alarm
  banner with it.

## Consequences

- Rendering pauses while the Forecast page first draws. The page took that time
  before, but the operator may now see the tile hold still for it.
- Other pages keep the instant change. Each new one needs an origin, a surface
  and its own list of cases where it stays still.
