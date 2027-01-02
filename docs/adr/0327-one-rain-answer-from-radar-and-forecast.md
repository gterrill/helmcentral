# ADR 0327: One Rain Answer From Radar And Forecast

## Status

Accepted (2027-01-02). Supersedes sections 5 and 7 of
[ADR 0126](0126-next-hour-rain-nowcast.md) for Current Conditions' rain line
and strip. Removes the `/radar` panel listed in
[ADR 0074](0074-deep-links.md).

## Context

The Windy page embedded another site's map. It answered no question by itself,
and the operator did not use its wind, temperature or pressure layers. They
asked for a rain radar tile built on RainViewer.

RainViewer's free API supplies thirteen pictures ten minutes apart, at zoom 7
and no deeper, and stopped supplying forecast pictures on 1 January 2026. Its
paid plan covers the app; its feature table lists no API access.

A radar tile would be a third source of rain timing beside WeatherKit's minute
forecast and Open-Meteo's. Two tiles on one screen could then disagree. At the
boat Open-Meteo's fifteen-minute figures are its hourly model cut into steps.

## Decision

### 1. The backend writes one answer, and both tiles print it

`GET /api/rain` returns the headline and the detail as finished text. Rain
Radar and Current Conditions show the same two strings. The sources are ranked
by question and never averaged:

1. **Raining now:** radar. Wet radar overrides a dry forecast.
2. **Start or stop within the hour:** the provider's nowcast, only when it
   declares `next_hour_source: "nowcast"`, and only as far as its points reach.
3. **The same without a nowcast:** the radar track, to 30 minutes past the
   newest picture.
4. **Later, or no steady movement:** the hourly forecast, as a chance, from 40
   percent. A shower in reach that cannot be timed is named as such before the
   chance, since it may arrive first.

Dry radar does not cancel a forecast. Showers form overhead and radar misses
drizzle, so a chance covering the present withholds the word "clear".

Three limits stop the answer promising more than it knows:

- **An old forecast:** With the internet down, a cached forecast can be days old.
  Models rerun about every 6 hours, so one fetched over 6 hours ago is not used.
- **Nothing after "clear":** "Clear until 2.40 PM" suggests that later rain was
  checked. When no forecast reaches past that time, the detail ends "no forecast
  after that".
- **A short gap:** A nowcast's rain stops only after two dry steps that last at
  least 10 minutes. One-minute points would otherwise call a 2 minute gap the end.

### 2. A track must prove itself before it gives a time

The track is the single shift that best carries the rain of half an hour ago
onto the rain now. Checked against later pictures at eight places, it beat "the
rain stays put" at six after 30 minutes. It lost at Sydney and Coffs Harbour, in
scattered showers, and was weaker everywhere at 60 minutes.

Helmcentral therefore works out the track again from the older pictures, runs it
forward half an hour and compares it with what came. If fewer than half the
blocks match, it gives no time. The 30 minutes count from the picture, because
that is what was tested.

On 2 January 2027 the check ran at 24 places on live pictures. It passed four.
At Weipa and Brest the track then beat "the rain stays put" over the next half
hour, and at Glasgow, where the rain stood still, the two tied. At San Francisco
both were poor: the check lowers the odds of a wrong time and cannot rule one
out. The search reaches about 60 knots in the tropics and 40 at 50 degrees.
Faster rain reads "Not moving steadily".

Under way, the rain's motion is taken relative to the boat. Without a fresh speed
and course there is no time.

### 3. Pixels are decoded once, in the backend

The raw colours map one to one onto dBZ. The backend decodes each new picture,
smooths it, and draws it as four strengths. Words are read from the same smoothed
field, so a speck too small to see cannot make a headline. The browser receives
finished images, because the wall browser has little memory and no WebGL2.

An unknown colour, a wrong size or an unfinished render is an error and never
reads as dry.

### 4. Nothing is fetched unless a screen asks

A request to `/api/rain` starts the fetch, at most one index read every two
minutes. Pictures live in memory and are lost on restart.

### 5. Land and names come from what is already aboard

The coast is the offline coastline ([ADR 0203](0203-offline-coastline-and-anchorage-shelter.md)). Town
names come from the `places` layer of the cached basemap tiles. A missing square
is shaded as unknown, never drawn as sea. The map is drawn behind the requests: an
answer waits three seconds for it at most, then goes out without it.

Picture addresses name the picture and the square it covers, so they stay the same
when a new one arrives. A screen fetches one new picture every ten minutes, and keeps
the other twelve and the map it has already decoded.

## What leaves the boat

RainViewer receives the boat's position rounded to two decimals, about a
kilometre, when either tile is open. Nothing else goes with it.

## When it can't run

| What fails | What the operator sees |
| --- | --- |
| No internet | The forecast answer, and "Radar pictures can't be reached" |
| Newest picture over 25 minutes old | The forecast answer, with the picture and its age |
| No radar in reach | The forecast answer, and "No weather radar reaches here" |
| Forecast fetched over 6 hours ago | It counts as missing, with its age as the reason |
| Forecast also missing | "Rain forecast unavailable" and the reason |
| Picture dated over 5 minutes ahead | The forecast answer, and a note about the boat's clock |

## Alternatives rejected

- **RainViewer's pictures straight from the browser.** Every screen would spend
  the shared request limit, and the two tiles could not share an answer.
- **An average of the sources.** A mean of "raining" and "dry" is true of neither.
- **Keeping the strip on hourly data with a label.** The operator chose that in
  ADR 0126. The bars still showed detail the model does not have, and they chose
  to drop them.
- **A chart or a time-and-distance graph as the tile.** Both were prototyped. The
  graph hid showers off its line, and the scope gave the answer at a glance.

## Consequences

- On Open-Meteo in Australia, Current Conditions has no rain bars.
- The limits of 25 minutes, 5 nm between picture anchors and half the blocks
  right are judgements, not measurements.
- RainViewer's terms limit this to personal use, and every picture carries its
  credit and link.
- `GET /api/weather-forecast` no longer returns `next_hour`. Plugins still supply
  it, and only the rain answer reads it.
