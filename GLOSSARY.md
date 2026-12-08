# Helmcentral

Helm and remote monitoring for one vessel: live instrument data, alarms,
anchoring, passages, the boat's records, and Mate, the onboard assistant.

## Offline coastline

**Offline coastline**:
The charted shoreline and reefs Helmcentral keeps on board for the area the
boat is cruising, so questions about land and shelter answer without internet.
_Avoid_: Chart data, shoreline extract, land polygons

**Coverage**:
The part of the world the offline coastline currently holds: every square
within 200 nm of the boat, plus squares kept from earlier in the cruise.
_Avoid_: Region, extract, area

**Coverage square**:
One 1° latitude by 1° longitude square of coverage, the unit that is fetched,
dated and updated on its own.
_Avoid_: Cell, tile, chunk

**Inland square**:
A coverage square with no part of it within 20 nm of the sea. It is not
downloaded, since no shelter estimate can reach it from the water.
_Avoid_: Land square, dry square

**Edits since**:
The number of coastline or reef changes made to the public map inside
coverage after it was downloaded; what decides whether an update is worth it.
_Avoid_: New version, staleness

## Shelter

**Shelter estimate**:
Mate's reading of which wind directions an anchorage is protected from,
worked out from the offline coastline alone.
_Avoid_: Wind protection, shelter rating

**Sheltered arc**:
A run of compass directions in a shelter estimate from which the anchorage is
sheltered, partly sheltered or exposed, e.g. sheltered 030°–190°.
_Avoid_: Sector, protection range

**Reef shelter**:
Shelter that comes only from reef lying upwind, which changes with the tide
and never counts as better than partial.

## Equipment

**Equipment item**:
A physical piece of the boat's gear, such as an engine, a battery, the
generator or the hot water heater. It may report through several sources and
be part of another item.
_Avoid_: Device, instance, source

**Profile**:
What Helmcentral knows about a sort of gear: its kind, its operating limits,
its maintenance schedule and whether it reports only while the item it is part
of runs. A profile is either a make and model, such as a Yanmar 4JH engine, or
the generic one for a kind.
_Avoid_: Template, equipment type

**Generic profile**:
The built-in profile for a kind with no make or model, such as "Alternator". The
operator can edit it but not delete it. It is what an item has until the
operator names its make and model, which they never have to. An item with no
profile chosen is Other.
_Avoid_: Default profile, blank profile

**Kind**:
What sort of gear an equipment item is (engine, alternator, battery, heater),
taken from its profile.
_Avoid_: Type, category, group

**Vessel**:
The boat itself, as the equipment item that holds every source no other item
has claimed, such as depth, position and wind. It is listed in Inventory, where
it can be renamed. It owns no source, can't be removed and is part of nothing.
_Avoid_: Own ship, self

**Part of**:
How one equipment item sits inside another, as each engine's starter battery
is part of that engine. An item is part of at most one other. Removing the
larger item leaves its parts as items of their own.
_Avoid_: Child, sub-item, component

**Source**:
One place on the boat's network where an equipment item reports, such as the
generator's own readings, its start switch or the AC meter on its output. An
item may have several sources, never two of the same sort; a source belongs to
one item.
_Avoid_: Path, instance, signal

**Network device**:
One sender on the boat's network, such as an engine gateway or the GX, as
SignalK names it. One network device may report for several items' sources.
_Avoid_: $source, talker, source

**Reading**:
One value a source reports, such as engine RPM, boost or a battery's state of
charge.
_Avoid_: Signal, path, leaf

**Switch**:
A source that turns an equipment item on or off, such as the heater's switch on
the GX or the generator's start. A switch that powers one item belongs to that item.
_Avoid_: Relay, switch item

**Circuit**:
An equipment item that is a switch feeding more than one item, such as one
breaker for both bilge pumps, or the switch that joins the two starter
batteries.
_Avoid_: Breaker, shared switch

## Alarms

**Network alarm**:
An alarm raised by another device on the boat's network, such as the chart
plotter or an engine gateway, rather than by Helmcentral's own alarm rules or watches.
_Avoid_: Bus notification, SignalK alarm, external alarm

**Alarm kind**:
What a network alarm reports, independent of which device sent it or when,
e.g. every Perpendicular Passed alarm is one kind.
_Avoid_: Alarm type, alarm path

**Ignored alarm**:
An alarm kind the operator has told Helmcentral never to show, until they
restore it; it never reaches the board, notifications, Mate or history.
_Avoid_: Muted, silenced, suppressed, hidden alarm

**Safety alarm**:
An alarm that can never be ignored: a kind such as man overboard, fire,
flooding, collision, distress or anchor dragging, or any alarm the sending
device marks as an emergency.
_Avoid_: Critical alarm, emergency alarm

## Server

**Server vitals**:
How long Helmcentral's own work takes and how its process is doing: SQLite
statement and transaction times, pool waits, heap, garbage collection and
goroutines. Recorded always and written once a minute to a file in the data
folder. They describe the server, never the boat.
_Avoid_: Telemetry (that is boat data), metrics, performance counters
