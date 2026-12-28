# ADR 0274: The Anchor Watch Learns the Local Tide from Its Own Sounder

## Status

Accepted (2026-11-09). Amends [ADR 0272](0272-the-low-water-clearance-is-worked-out-on-the-server-and-mate-reads-it.md):
the depth at the next low can now come from the sounder's own readings at this
anchorage instead of the tide station's prediction. The server still holds the
one calculation, the page and Mate still read it, and every rule in ADR 0272
about inputs, staleness, rounding and the gate carries over.

Amended 2026-11-10 (see the section below): the page reads the calibration as one
tide panel and tints the ground the boat has crossed, instead of shading what it
has not.

Amended 2026-12-22 (see the section below): the calibration runs at a berth too,
and the Depth & Tide tile shows it.

Amended 2026-12-28 (see the last two sections): `get_tides` carries the
calibration near the berth, and the offset search widens from 30 to 90 minutes
either way.

It builds on position-based tide providers working through the source identity
below. A provider with no stations, which names its "station" by the boat's
rounded position, is one source like any other: the calibration needs no station
coordinates and no station list, and its heights may be negative.

## Context

On 2026-11-08 the boat lay in Great Keppel. At 10.18 AM the sounder read 4.6 m
and the station, Middle Island, stood at 3.68 m, falling to a 0.64 m low at
2.45 PM. The line took the station's fall and projected 1.6 m. The sounder
bottomed at 2.36 m. Two things were wrong, and they need different fixes:

- **The water here has its own range.** At the anchorage it rose and fell about
  0.83 of what Middle Island predicts.
- **The boat moves over the seabed.** At 40 m of rode the swing circle is about
  65 m across, so a change in depth is part tide and part seabed.

Comparing depth against time alone mixes the two. Comparing readings taken over
the same patch of seabed at different heights of tide separates them. The
design note and the prototype are in `docs/research/local-tide-calibration.md`.

## Decision

### 1. What it learns, and from what

While an anchor watch is set the server fits

    depth = seabed[cell] + k × tide(t + offset)

to the sounder's readings. `tide` is the station's prediction (the provider's
highs and lows, cosine-interpolated). A cell is a 2.5 m square of seabed in an
east/north frame from the anchor. `k` is the share of the station's range the
water here has. `offset` is how far ahead the station's curve is read: a positive
offset is a local tide that runs earlier than the station's, a negative one
later. It is searched across plus and minus 90 minutes (30 until 2026-12-28): a
coarse pass in 5 minute steps, then every minute (the recording interval) around
each step that fits better than its neighbours. Every fit searches the whole span, so the offsets that stay plausible are
decided by the readings alone.

The fit is Huber-weighted least squares, solved by iterative reweighting. `k`
comes from the readings within a cell, so a swinging boat that crosses a cell
at two heights of tide separates tide from seabed. The minutes just after
the drop, while the boat settles on its chain, are not skipped: the Huber
weights already count them down. A fit whose `k` has no detectable tide in it,
meaning `k`'s 95% interval includes zero, is a failed fit (`implausible_fit`)
and is never used. There is no fixed range for `k`.

Gonum (`gonum.org/v1/gonum`, the Student's t quantile only) is the first maths
dependency, kept to that one import.

### 2. What it records

The poll tick gathers the depth and the GPS antenna's position every 5 seconds.
At the end of each minute the server stores the median of that minute's depths
(at least half the samples the poll interval would give, 6 at 5 seconds), and the median position in `tide_calibration_readings`, keyed by the watch's `set_at`:

| Column | Meaning |
| --- | --- |
| `set_at_ms` | The watch the minute belongs to. |
| `t_ms` | The middle of the minute, Unix milliseconds. |
| `lat`, `lon` | The antenna's position. No transducer offset. |
| `depth_m` | Median depth of the minute. |

The primary key is `(set_at_ms, t_ms)`. About 1,400 rows a day, in the same
SQLite file as the anchor trail, so the feature needs no InfluxDB. Rows are kept
for good; nothing prunes them.

The highs and lows go in `tide_calibration_extremes` (`set_at_ms`, `source`,
`t_ms`, `height_m`, `high`), upserted when a chart's content changes. The source
is the provider and station id; for a position-based provider the id is the
rounded position, so a boat that moves starts another source. A chart supersedes
what the same source stored for the span it covers, whether its times or its
heights changed, and the extremes before that span stay. Charts are told apart
by a hash of their content. The fit uses the current source's extremes alone, so
a change of source mid-stay is never spliced: readings the new source does not
reach are not used, and the hours reported say so. The fit builds its
tide curve from these, so a stay of several days keeps its history after the
chart has moved on, and a stored stay can be fitted on its own. That is why the
readings carry no station height of their own. A reading is stored whether or not
the chart can be read at that moment; only the fit waits for it.

- **Drop** starts a new `set_at` and so a fresh set of readings.
- **Adjust** keeps `set_at`. The readings stay, and the cells are recomputed
  from the corrected anchor position on the next request.
- **Raise** stops recording and keeps what was stored. Nothing deletes it.
- **A restart** loses only the minute in hand. The worker loads the stay from
  SQLite once and makes the first fit in the background. Until it publishes,
  the page and Mate say the calibration is being worked out
  (`working_it_out`).

### 3. Noise

No filter drops readings. A filter that rejects spikes in time order throws away
real readings when the boat swings onto a different patch of seabed, so the
Huber weights of the fit count spikes down instead, and a test pins that spikes
move the estimate less than its interval. The median over a minute's
five-second samples has already removed most spikes before a minute is stored.

The stay's noise level is the floor of the solver's scale. It is the robust scale
(1.4826 × MAD) of the readings' deviations from a straight line fitted to the
minutes around each, which is the tide taken out. A sounder that reports in steps
of 0.1 m scatters by about a twentieth of a metre about that line, so a run of
readings that agree exactly does not turn every other reading into an outlier.

### 4. How sure it is

Neighbouring minutes agree with each other, so the fit treats the lag-1
autocorrelation of its residuals as lost information: the effective sample size
is `n(1-ρ)/(1+ρ)`, and the variances grow by its inverse. That gives a 95%
interval on every prediction from the Student's t distribution.

The time offset is not known exactly early on, and the early offset swings the
answer by tenths of a metre. Every offset the readings cannot rule out at the
95% level (a likelihood-ratio test) goes into the prediction, and the interval
widens to take in all of them. The backtest on the first version, which picked
one offset and trusted it, called a stay ready after 65 minutes at 1.75 m when
the sounder went on to read 2.36 m.

### 5. What it predicts

For the next low and the next high:

- the cell where the boat lies now (that of the latest stored minute, no
  older than the sounder's staleness limit plus one recording minute);
- the shallowest cell sounded, for the low, and the deepest, for the high. Cells
  are ranked by the side of their interval the operator can be sure of: the
  shallowest has the lowest upper bound, the deepest the highest lower bound.
  A cell the boat crossed once by GPS jitter has a wide interval and does not win
  on a lucky value.

The fit reads the station's curve at `t + offset`, so the local tide reaches the
station's extreme at `t - offset`. Each figure is `seabed + k ×` the extreme's
height, with its 95% half-width, and it is reported at that local time: the low
and high times the page and Mate give are the station's less the offset. The next
low and high are the first whose local time is still ahead, walking the stored
extremes, so a local low that falls after a station low that has passed is not
skipped and a time that has gone by is never reported. The high
is separate. When it can't be predicted (the curve doesn't reach it, or there is
no upcoming high) the high-water figures are empty with their own reason, and the
low stands. The 0.2 m
allowance in the verdict (the boat may never lie on that exact spot at low water) and the 0.2 m difference that earns the shallowest and
deepest spots a line are one operator-agreed constant. The
station estimate stays as ADR 0272 has it, the depth now less the predicted
fall, with no interval.

### 6. Readiness

No hard-coded hours or metres. The calibration is ready when the 95% half-width
on the next-low prediction for the boat's own cell is narrower than the
operator's low-water clearance margin. With the margin at zero there is nothing
to judge by, and no threshold stands in: the reason is `no_clearance_set`. Until
then the panel uses the station
estimate and says why the calibration is not ready:

- `too_few_readings`: the interval is wide because the readings are few. The
  server projects when it will be ready (see the amendment).
- `readings_too_scattered`: one reading's own 95% scatter is wider than the
  margin, so more readings narrow the interval only slowly. A noisy sounder
  keeps the interval wide and says so.
- `implausible_fit`, `no_recent_reading`, `no_tide_curve`, `unavailable`: the
  readings show no tide, the latest minute is stale, the tide curve or the store
  is the problem.

Once ready, the panel shows the calibrated figures with their interval, for
example "2.4 m ±0.2", and the hours of readings count up.

### 7. The verdict

`too_shallow` when the bottom of the 95% interval of the most cautious
low-water figure is under draft plus margin. The most cautious figure is the
lowest bottom of:

- the calibrated depth over the boat's cell;
- the station estimate, which has no interval, so its bottom is itself;
- the shallowest sounded cell plus 0.2 m.

The 0.2 m allowance comes from the backtest, below. ADR 0272's other rules hold:
the clearance is judged as displayed, below zero is always too shallow, the
gate is unchanged, and a failed poll keeps the last answer marked stale.

The headline stays the figure for where the boat lies now. When the shallowest
sounded spot (or the station) set the verdict, the line says so and shows that figure: the station estimate
without an interval, or the shallowest spot with its own. The shallowest
sounded spot also shows when it is at least 0.2 m shallower than the headline,
and the deepest for high water when it is at least 0.2 m deeper.

### 8. High water

The same fit gives the depth at the next high, for the boat's cell and for the
deepest cell sounded, each with its interval. There is no verdict and no
warning on it.

### 9. The tide-match note

Once calibrated, when the calibrated and station depths for the next low differ
by more than the margin, the answer carries a note for Mate (the page no longer
prints it; the Calibration line's share of range says the same): "The tide here doesn't follow
Middle Island (11 km away): it runs 64% of its range." The distance is from the
station's coordinates (the provider's chart, or its station list when a
station-based chart has none) to the anchor, and is left out if neither has them.
A tide with no station, a model for the boat's position, reads "The tide here
doesn't follow the tide model" with no distance. The test for such a provider is
the station id being a position, in one function, until the plugin's explicit
position-based flag is wired. An empty station list counts as a failed search
and is tried again when the chart changes. Before
calibration nothing extra shows.

### 10. Mate

The page's answer carries no method field: a calibration with `ready` set is the
calibrated one. `get_vessel_status` `low_water` gains a `method` label (`station`
or `calibrated`, derived from that), `depth_at_low_half_width`, `cautious_source`
and a `calibration` block: ready or the reason it is not, hours of readings used (the span of the readings the fit used, not the stay), the
tide here as a percentage of the station's with its interval, how many minutes
later the tide here runs than the station's (negative means earlier), the shallowest sounded spot, the next high and the deepest sounded
spot (each a value with its half width), the station's name and distance, and
the tide-match note. The station name and distance are
Mate's alone; the page does not receive them. The page does receive k and the
minutes later, since the amendment. On the wire, each interval figure
is `{value_m, half_width_m}`. Figures are in the
operator's units and times are boat-time labels, as elsewhere in the tool.
None of the calibration's figures is given until it is ready. The Anchor Watch
screen sentence tells Mate to name the method and quote the ±.

## Evidence

The prototype replayed the 2026-11-08 Great Keppel stay minute by minute. Over
the whole stay `k` settled at 0.83 to 0.85 and the model fitted every reading
to within 2 cm.

The backtest ran on every anchor-watch stay from 2 to 8 November: Western Bay,
Rescue Bay, Island Head Creek and both Great Keppel stays, each against its
nearest BoM station. There were 11 low-water estimates.

| Lows | Median error | More than 0.1 m too deep |
| --- | --- | --- |
| Station estimate | 0.27 m | 4 |
| Calibrated | 0.19 m | 6 |
| Lowest of calibrated, station, and shallowest + 0.2 m | 0.27 m | 1 |

- **Open bays behave.** The calibrated figure was mostly within 0.3 m and
  beat the station's median.
- **Island Head Creek broke every method.** The stream turned the boat end for
  end, read 4.9 to 12.7 m, and at low water the boat lay over ground it had
  not crossed. Every estimate was 3 m or more too deep. No figure for where the
  boat lay could have warned of it. That is why the verdict uses the cautious
  figure and not the headline alone, and why the map tint of sounded cells is
  the next piece of work.
- **Unseen ground is the norm.** At 6 of the 11 lows and 10 of the 12 highs,
  most readings near the extreme were over cells not crossed when the estimate
  was made.

## Failure modes

- **Under way, or no stay held:** no recording, no calibration; the station
  estimate stands with no calibration block. (Until 2026-12-22 this read "no
  watch". A boat anchored or moored without a watch now records into a docked
  stay; see the last section.)
- **The store cannot be read, or the tide chart cannot be fetched:** the
  calibration comes back `unavailable` with the cause, and the station estimate
  stays on screen under its own label. Nothing stands in for the missing
  figures.
- **The tide curve does not reach the readings or the next extreme:**
  `no_tide_curve`.
- **The boat has not given a minute within the sounder's staleness limit plus a minute:** `no_recent_reading`; the
  boat's own cell is unknown.
- **Unsounded ground:** no fit can sound seabed the boat has not crossed. The
  cautious figure and the shallowest-spot line cover what the boat has crossed.
  The tint on the map will show what it has not.

## Not in this decision

The keel line, the rode planner's depth at high water, reusing `k` at a saved
place and a transducer offset setting.

## The map shows what has been sounded

The Anchor Watch map tints, in one colour, every 2.5 m cell the boat has
recorded a minute in during this stay (amended 2026-11-10: it first shaded the
cells not crossed). The tint carries no depth: it only says how much of the
circle the calibration can speak for. Every recorded minute's cell counts, whether or not the fit used it.

The worker publishes the cells before it asks for the tide chart, so they appear
whether or not the fit succeeds. The stay keeps its distinct cells as minutes
arrive, and rebuilds them from the new origin if the anchor is corrected.
`GET /api/anchor-watch/sounded-cells` reads that publication. It returns
`status` (`no_watch`, `not_ready` while nothing is published for this watch and
anchor, or `ready`), `cell_m`, the anchor as `origin_lat` and `origin_lon`, and
`cells` as `[i, j]` pairs counted east and north from the anchor. Like the fit,
it reads no store and takes no lock the recorder holds. The page polls it once a
minute while a watch is set, shades nothing until the answer is `ready`, and
shades nothing if the answer's origin is not the anchor it is drawing. For
display only, the map also treats an uncrossed cell between crossed cells as
crossed (opposite neighbours north and south, east and west, or on a diagonal),
so single-cell holes fill in without the band growing; the route and the
calibration see only the cells actually crossed. The tinted area is cut to the
swing circle and drawn as merged blocks, with no cell grid lines. The layer sits under the alarm
ring, the trails and the markers, takes no pointer input, and is hidden during
Adjust because it is built from the committed anchor and radius.

## Consequences

- The Anchor Watch page and Mate give one figure with one stated method.
- The calibration learns only from this watch's own readings, so it needs hours
  at anchor. It helps least at the moment the operator most wants it, just
  after the drop, and says so.
- A tide station far from the anchorage no longer misleads silently: the note
  says how much of the range the water here runs.
- A single background worker fits the stay after each stored minute, coalescing
  wake-ups. It is woken by a stored minute or a changed watch or anchor, never by
  the tick, so a tide provider that is down is asked at most once a minute. It
  calls no plugin with its lock held, and publishes the result. A request only predicts from the published
  fit: no chart fetch, no store read, no lock the recorder holds. After an Adjust
  or a new Drop the page says the calibration is being worked out until the
  worker has published a fit for that anchor.
- Old stays' readings are kept and never pruned.

## Amendment 2026-11-10: the tide panel and the tint

Operators found the five tide lines confusing: two different high waters, a
plus-or-minus of 0.0, and depth and clearance on separate lines. With a
low-water verdict the panel is now three lines.

- **The tide:** the station's name and the direction, as before.
- **The figures at the boat:** the next high and low in time order, each with
  its time and depth, and the clearance under the keel after the low. Before the
  calibration is ready they are the station's: the high's time with the "est."
  depth at the boat, and the station-based low. The station's own heights drop
  out. A plus-or-minus appears only when it reads 0.1 or more in the operator's
  units. When the verdict is too shallow, the red line carries the clearance and
  this line leaves it off.
- **The Calibration line:** the share of the station's range ("83% of range"),
  how many minutes earlier or later the tide here turns than the station's
  (left off when it rounds to 0), and the hours of readings. The answer now
  carries `k` and `later_min` for it. Not ready, the line says "Calibration in
  progress (ready at ~6.40 PM)" when the server could project a time, and the
  hours so far when it could not. Any other reason is worded as before.

The method line, the separate high-water line with the deepest sounded spot and
the printed tide-match note are gone from the page. The shallowest-spot line and
the too-shallow warning stay. Mate's payload is unchanged.

The projected ready time (`ready_at`, `too_few_readings` only) comes from the
readiness test in section 6. Two terms of the half-width narrow with the square
root of the readings: the cell's own scatter and the uncertainty in `k`. The
third, how far the offsets the readings cannot yet rule out put the figure from
the best fit's, does not. The server projects only the narrowing part, against
the room the margin leaves once the fixed part is taken out: hours needed =
hours so far × (narrowing part / room) squared. If the fixed part alone reaches
the margin, more readings never get there and the server sends no time. It
counts from the end of the fit's data, so the time holds still between fits,
and the server sends it only when it falls strictly between 10 minutes and 24
hours after the request. Sooner is noise and later is too loose to quote, so the
page then shows the hours so far. The page shows a weekday when the time falls on
another day at the boat. It is a guess, and each fit recomputes it.

The server holds the other two calculations on that line, so the page does
none of its own. The answer carries `tide_direction`: the station's, until the
calibration is ready, then "Rising" when the local high comes before the local
low and "Falling" when it comes after (with no local high, the station's stands).
It also carries one high, `high_tide_time`, `depth_at_high_m` and, for a
calibrated high, `depth_at_high_half_width_m`. Before the calibration is ready
that high is the station's, worked out from the same reading and depth as the
low, so the two share one calculation and one stale mark. Once ready it is the
calibrated high, and the calibration block no longer repeats it. The answer's
`deepest_sounded`, `deepest_differs` and `station_match_note` no longer reach the
page either; Mate reads them from the server's own structure.

The tint now fills the ground the boat has crossed, in cyan, instead of
darkening the rest. On satellite imagery the old dark shade was invisible, and
the gold trail covered the band it left clear. Cyan stands apart from the trail
and from sand and mud.

## Amendment 2026-12-22: the calibration runs at a berth too

The calibration only learned while an anchor watch was set, so a boat on a mooring
or alongside a wall gave the operator the station's estimate and nothing more.
The tide at a berth runs its own share of the station's range as surely as it
does at anchor, and the operator wants that figure there. The fit itself does not
change. What changes is which stay it learns from.

### The stay

A stay is the run of minutes one fit learns from, and it has a key and an origin.
A watch's key is its `set_at` and its origin the anchor. A **docked stay** is the
run of minutes recorded while the boat is anchored or moored with no watch set.
Its key is the time of its first stored minute and its origin that minute's median
position. `tide_calibration_readings` and `tide_calibration_extremes` keep their
shape, and `set_at_ms` now means "the stay's key". A new table,
`tide_calibration_docked_stays` (`set_at_ms`, `origin_lat`, `origin_lon`), holds
each docked stay's origin. The server writes a docked stay together with its first
minute, so a stay never exists without a reading, and a tick that never stores a
minute starts nothing.

### Which stay a minute joins

- **A watch is set:** the watch's stay, as before, moored or not.
- **No watch, and the boat is anchored or moored:** the docked stay the server
  holds, if it can resume; otherwise a new one starts with the next minute stored.
  After a restart the server holds none, so it reads the latest docked stay from
  the store and applies the same test.
- **Any other state:** nothing is recorded and the minute in hand is dropped. The
  held stay stays in memory. Nothing ends it explicitly; it ends when the next
  anchored or moored tick fails the test below.

A docked stay **resumes** when its last stored minute is no more than an hour
old and the boat is within 100 m of the position of that last minute. The test
measures from the last minute and not from the stay's origin, because a boat
swinging on its chain can lie 100 m or more from its first minute, on the far
side of the swing, and still be at the same berth. The origin stays the frame the
cells are measured from. A boat that motors for five minutes and returns to the
same berth keeps its stay. A boat that leaves for the afternoon, or moves to
another berth, starts a new one, and the old stay's rows stay untouched. A watch
raised at a berth resumes the docked stay under the same test, measured from the
stay's last minute before the watch.

### What reads it

The worker fits the watch's stay when a watch is set, else the held docked stay.
The published fit is served only for the key and origin it was made for, so a fit
from an ended stay is never served for a new one: the answer says the calibration
is being worked out until the worker publishes one. The low-water answer and
Mate's `get_vessel_status` use the same calibrator, still behind the gate that
asks for an anchored or moored boat or a watch. With no watch, the calibrator
serves the held stay only if the boat in the answer's own state still passes the
resume test against it; with no usable position it gives no calibration. Mate's notes say "anchorage or
berth".

The calibration still waits for a clearance margin, set in Anchor Watch settings.
With none set it answers `no_clearance_set`, docked or not.

`GET /api/anchor-watch/sounded-cells` stays with the watch and answers `no_watch`
at a berth. The map tint is not extended.

### The tile

The Depth & Tide tile shows the Calibration line, worded as the Anchor Watch
panel words it, under the tide, whenever the low-water answer carries a
calibration block. It reads the same query as the drawer, so the two share one
poll, and asks for it only while the boat is anchored or moored or a watch is set.
After a failed poll the line stays, faded and marked "not updated since", as the
panel marks it. The line is one truncated row, 20 px with its gap. The tile hides
it below 18rem, where the height floors are unchanged. From the 290 px step up the
floors rose by 20 px (333, 317 and 297 px became 353, 337 and 317 px), whether or
not a calibration is showing, so the tile never overflows when one arrives.

### The forecast page

Today's Tide chart on the forecast page shows the same line under the station
name, from the same query and under the same gate. Unlike the tile's, it wraps.
The line describes the tide where the boat lies now, so other days and the
forecast for another place leave it out. The curve and its extremes stay the
provider's prediction. A second, calibrated curve was left out of scope.

### Failure modes

- **Position flagged or stale, or no sounder depth:** no minute is stored, and the
  stay is neither started nor ended by it.
- **The store cannot be read:** the docked path logs the failure once and its
  recovery once, records nothing meanwhile, and asks for the latest stay again
  no more than once a minute.
- **Sounder or GPS silent for over an hour at the berth:** the next stored minute
  starts a new stay.
- **A mooring that swings more than 100 m:** each wide swing fails the resume
  test and starts a new stay. The limit separates one berth from the next. Widen
  it if a mooring turns out to swing further.
- **A berth for weeks:** the stay grows without pruning, as watches do.

## Amendment 2026-12-28: `get_tides` carries the calibration near the berth

Asked when to leave to get back to the berth at slack water, Mate quoted the tide
station's times and sent the operator to a tidal stream atlas for the difference.
The calibration already had the answer. `get_vessel_status` carried it, and
`get_tides`, the tool Mate reads tide times from, did not.

`get_tides` now adds a `local_tide` block when the boat is anchored, moored or
under a watch, has a fresh position, and the place asked about lies within 500 m
of it. A marina's named position isn't the berth's, and the tide's timing doesn't
change across one marina. A watch still set more than 500 m from the boat gives
no block, because its calibration belongs to the place left behind. The block
comes through the same check as `get_vessel_status`, so the two agree.

- **Ready:** each high and low also gets the time it comes here, the station's
  time plus the calibrated minutes, and `direction_here` says whether the tide
  here is rising or falling. No local height is given. A water that falls inside
  the days asked for only once it gets here is listed too.
- **Not ready:** the block says why.
- **Another tide:** the calibration carries the provider and station id it was
  measured against. If `get_tides` resolved another, it gives no local times and
  says so. Two stations can share a name, so the name is not the test. A tide
  model's id is a rounded position, which can change inside 500 m, so for a model
  the provider alone must match.
- **Timing at the limit of the search:** no local times, no `direction_here`, and
  no minutes or share of range. The block says what the readings do show; see the
  next section.
- **Unreadable:** if the check fails, or has no depth, draft or tide to work
  from, the station times stand and the block says the calibration could not be
  read.
- **Boat's state unreadable:** nothing then ties the place asked about to the
  boat, so the block says it could not be checked whether this is the boat's own
  berth or anchorage, and that the times are the station's. It says so for every
  place asked about, near the boat or far from it.

The minutes are the best fit's, but the fit keeps every offset the readings can't
rule out. The block gives the smallest and largest of them as
`tide_minutes_later_min` and `tide_minutes_later_max`. When they differ, Mate
hears the range and says "about". No width of range withholds the time, unless
the range reaches the limit of the search.

The block tells whoever reads it that the boat lies within 500 m of the place
asked about. `get_tides` is also offered to outside assistants, so a token that
has `get_tides` without `get_vessel_status` gets no block.

Left out: the learned timing isn't kept for a place the boat has left. Once the
boat is under way, or more than 500 m off, `get_tides` gives the station's times
alone, even for the berth it left that morning.

## Amendment 2026-12-28: the search widens to 90 minutes

The berth's calibration read "30 minutes later", which was the end of the search
and not a measurement. A separate fit of 13 hours of recorded depths put the tide
there about 35 minutes behind the station's. The operator chose to widen the
search to 90 minutes either way.

### An offset at the limit is not a measurement

A tide further off than 90 minutes still fits best at 90, so the last offset
searched says only that the search ran out. The server marks the calibration
when that happens, and `get_tides` gives no local times:

- **The best offset is the limit, and the readings rule out the station's own
  time:** the tide here runs "at least" so many minutes later or earlier than the
  station's. The figure is the nearest offset the readings allow, 90 when they
  allow no other.
- **The range reaches the limit in any other way:** the readings do not settle
  yet how far the tide here runs from the station's.

`get_vessel_status` follows the same mark: it says why the timing is unknown and
leaves out the minutes, the share of range and the times of the next low and high.
The page still shows the fit's minutes, so there 90 can mean more than 90.

### What it costs

- **Readiness comes a little later.** Early in a stay a wider search leaves more
  offsets the readings can't rule out, so the interval stays wide for longer. The
  Great Keppel stay became ready after 2 h 30 min instead of 2 h 20 min. In
  simulated stays the wait grew by about a quarter of an hour.
- **An early figure can still be wrong.** The interval is a 95% one. In simulated
  stays of up to 200 minutes, with a tide less than 90 minutes off, 6 to 8% of
  ready lows fell outside it, and under 1% were more than half a metre out. With
  the 30 minute search and a tide 45 minutes off, 75% fell outside.
- **A short stay can fit two offsets.** Where the station has a double high water,
  offsets over an hour apart can both fit, and the coarse steps scored the wrong
  one better in about 1% of simulated fits. The fine pass now runs around every
  low point of the coarse one.
- **Each fit takes two to four times as long.** On a laptop a warm refit went from
  9 to 38 ms for an 80 hour stay and from 14 to 23 ms for a week. The worker
  refits once a minute.
- **The curve must reach 90 minutes past each reading.** The providers' charts
  start a day back and run about a week ahead, so no reading is lost to it.
