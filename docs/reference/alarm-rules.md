# Alarm rules reference

This page lists the built-in alarm rules Helmcentral ships, and the extra
values it computes for a rule or a gauge to bind to. See
[Alarms](../features/alarms.md) for what a rule is, how severities work, and
how transports and dwell/deadband behave.

## Derived values

You can build a rule on any of these the same way as on a direct instrument
reading. They appear alongside everything else when you're choosing what a
rule or a gauge should watch, each under its own path. When there isn't enough
history to answer, they report nothing rather than zero:

| Path | Units | What it is |
| --- | --- | --- |
| `helmcentral.environment.pressureRate` | Pa/s | The barometer's rate of change over the last three hours. 100 Pa/hr is 1 mb/hr. |
| `helmcentral.environment.pressureChange3h` | Pa | The plain three-hour tendency, the figure marine forecasts quote. |
| `helmcentral.environment.squashZoneIndex` | none | 1 when the wind has climbed 10 knots in three hours while the barometer stayed within 1 mb and the direction held. Bind it with "above 0.5". |
| `helmcentral.environment.pressureChange12h` | Pa | The twelve-hour barometric tendency. |
| `helmcentral.environment.pressureChange24h` | Pa | The twenty-four-hour barometric tendency, the figure the weather-bomb rule below reads. |
| `helmcentral.environment.stormIndex` | none | 1 when the barometer has fallen 4 mb or more in three hours and sits under 1009 mb, 0 otherwise. Bind it with "above 0.5". |
| `helmcentral.environment.severeThunderstormIndex` | none | 1 when the barometer has fallen 4 mb or more in three hours, 8 mb or more in twelve hours, and sits under 1005 mb. Bind it with "above 0.5". |
| `helmcentral.propulsion.fuelEconomy` | m/m³ | The whole boat's distance per unit fuel, rather than one engine's. |
| `helmcentral.fuel.volume` | m3 | Fuel aboard, summed across every tank that reports both a level and a capacity. Empty when no tank reports both. |
| `helmcentral.fuel.timeToEmpty` | s | Fuel aboard divided by the current total burn. Empty while stopped, with the engines off, or with no fuel volume to divide. |
| `helmcentral.fuel.rangeAtCurrentBurn` | m | Fuel aboard times the boat's current distance per unit fuel. Empty under the same conditions as fuel economy or fuel volume, whichever is absent. |
| `helmcentral.environment.forecastWindWarningLevel` | none | The official wind warning in force for the vessel's zone, ranked: 0 none, 1 strong wind or small craft, 2 gale, 3 storm. Absent until the first fetch lands, and again after thirty minutes without one. |
| `helmcentral.environment.forecastSurfWarning` | none | 1 when a hazardous surf warning is in force for the zone, 0 otherwise. Absent under the same conditions as the wind level. |
| `helmcentral.anomaly.sensor.frozenCount` | none | How many engine-correlated readings are stuck while the engine is clearly working. 0 means the check ran and found nothing. Needs at least one engine item assigned to a propulsion source in Settings → SignalK. |
| `helmcentral.anomaly.sensor.outOfRangeCount` | none | How many engine or battery readings are outside anything physically possible. Battery numbers reported only by chargers are not counted. Needs no setup. |
| `helmcentral.anomaly.sensor.silentSourceCount` | none | How many previously steady sources on the instrument network have gone quiet, leaving out devices an equipment item holds, which raise their own alarm on the item. Leaves out engine computers, equipment that switches off with the engines, and SignalK plugin outputs, so turning the engines off does not raise it. A network gateway going quiet is still raised. Needs no setup. |
| `helmcentral.anomaly.propulsion.<name>.stumbleCount` | none | How many times that engine's rpm dipped and recovered at a steady throttle in the last ten minutes, leaving out dips that hit both engines of a twin together. 0 means the engine is being watched and has not stumbled. Needs no setup. There is one per engine that reports rpm. |
| `helmcentral.anomaly.battery.fullBankCharging` | none | 0, 1 or 2: whether the house bank is being charged past where it needs to be, and how far. Needs a house bank chosen under Settings → SignalK → Roles. |
| `helmcentral.anomaly.engines.<name>.<reading>Residual` | °C, kPa or none | One engine's gap from its peers for one reading (coolant temperature, oil pressure, boost pressure, engine load, or the transmission's own oil pressure/temperature), less the gap that engine normally runs. Absent until several weeks of history have taught Helmcentral what normal is for your boat. Needs at least two engines set up. |

These need the boat to be publishing an outside barometer reading and, for
the squash-zone index, true wind speed and direction. If these inputs are
missing, the value stays absent and doesn't satisfy a rule.

Each of these needs some history before it reports anything:

- **Three-hour barometer paths:** The rate, the three-hour tendency and the
  storm signature need thirty minutes of history.
- **Twelve-hour tendency:** It needs eleven and a half hours.
- **Twenty-four-hour tendency:** It, and the weather bomb rule, need
  twenty-three and a half hours.
- **Severe-thunderstorm signature:** It needs whatever the twelve-hour
  tendency needs, because it reads both windows at once.

All of them clear when Helmcentral restarts, because the history they're built
from is kept in memory rather than on disk.

The fuel-economy and fuel paths go absent for a second reason as well. If any
reading they're built from has stopped updating for more than two minutes, the
derived path reports nothing. Those readings are a fuel tank's level or
capacity, an engine's fuel rate, and speed over ground. Helmcentral won't
report a number computed from a source that's no longer telling the truth. A
rule bound to one of these paths never fires on stale arithmetic. It sees no
value, the same as if the path had never been published at all.

The exception is an engine that has been shut down. Engines stop sending
anything when they're turned off. So an engine that has gone completely quiet
for more than two minutes counts as off, and it's left out of the total burn,
provided other devices on the same connection are still live. With every
engine off there is no burn, and the figures have no value and no age, so a
stale-data rule doesn't fire for them.

That needs another device on the engines' connection still reporting. If the
engines are on a connection of their own, they read as stale instead, because
a failed connection looks the same. If only its fuel rate has stopped, or if
its whole connection has gone quiet, the figures go absent as above.

A rule bound to one of a switched-off engine's own readings (revolutions, oil
pressure and so on) is treated the same way: it sees no value, and a stale-data
rule doesn't fire for it. If the engine's whole connection has gone quiet
instead, the rule sees the readings go stale as usual.

## Rules on a part that runs with its item

A rule on a reading of a part that runs with its item, such as an alternator
that's part of an engine, reads as off while that item is off. It doesn't fire on
a threshold or on stale data, as a rule on a switched-off engine doesn't. The
moment the item runs, or when Helmcentral can't tell whether it runs, the rule
reads as usual. A gauge, gauge group or lamp on one of the part's readings shows
a dash in place of STALE while its item is off, as it does for a switched-off
engine. A reading that's still arriving, such as a sensor cooling after
shutdown, keeps showing. The Alternator tile isn't changed. A part whose
profile doesn't say it runs with its item, such as a starter battery, is never
read as off. See [Equipment profiles](equipment-profiles.md).

## Heavy-weather rule set

From *Surviving the Storm*. Both arrive switched off. See
[Alarms](../features/alarms.md#the-heavy-weather-rule-set) for why.

| Rule | Fires when | Severity |
| --- | --- | --- |
| Squash zone | The squash-zone signature above holds | warn |
| Tropical barometer anomaly | Three-hour tendency past -1.5 mb | alert |

## The Law of Storms rule set

From R. J. Ellis, "Secret Law of Storms", worldstormcentral.co (Rules for
storms and gales page). Six of the seven arrive switched on. See
[Alarms](../features/alarms.md#the-law-of-storms-barometer-rules) for which
one doesn't and why.

| Rule | Fires when | Severity |
| --- | --- | --- |
| Barometer up 6 mb in three hours | Three-hour tendency past +6 mb | warn |
| Barometer down 6 mb in three hours | Three-hour tendency past -6 mb | warn |
| Barometer up 10 mb in three hours | Three-hour tendency past +10 mb | alarm |
| Barometer down 10 mb in three hours | Three-hour tendency past -10 mb | alarm |
| Storm signature | Barometer down 4 mb in three hours with pressure under 1009 mb | alert |
| Severe thunderstorm signature | Barometer down 4 mb in three hours and 8 mb in twelve hours with pressure under 1005 mb | alarm |
| Weather bomb | Twenty-four-hour tendency past -24 mb | emergency |

## Anomaly detection rule set

See [Anomaly detection](../features/anomaly-detection.md) for what each of
these watches for and what setting it up needs. Impossible-reading,
gone-quiet and engine-stumble arrive switched on with no setup at all. The
rest arrive as each one's own setup is completed. The engine differential
pairs arrive switched off until a steady run has taught Helmcentral your
boat's own normal gap.

| Rule | Fires when | Severity |
| --- | --- | --- |
| Frozen sensor reading | Any frozen-count above 0 | alert |
| Impossible sensor reading | Any out-of-range count above 0 | alert |
| Instrument Silent (titled with the device's name when only one is quiet, for example "Vesper Cortex Silent") | Any silent-source count above 0, for devices no equipment item holds | warn |
| Equipment Silent (one per item and source, titled for the item, for example "Diesel tank Silent" or "Hot water heater Temperature Sensor Silent") | The device behind that source is quiet for 60 seconds. Not in the rules list, and not editable | warn |
| Pump Still On, or Pump May Still Be On (one per pump, on the pump's item) | A pump hasn't read off 10 seconds after Helmcentral told it to stop. The second title is for a switch Helmcentral can't read. Clears when the switch has read off for 3 seconds. Not in the rules list, and not editable | alarm |
| Charging into a full house bank | Full-bank charging level 1 or higher | warn |
| House bank overcharge risk | Full-bank charging level 2 (switched off until tuned) | alarm |
| Engine RPM dips (one per engine, titled with its name, for example "Port Engine RPM Dips") | Stumble count of 3 or more, clearing when it falls back to 0 | warn |
| Engine running hotter/cooler, oil/boost pressure high/low, load high/low | That reading's residual past its learned band (switched off until a baseline is learned) | alert |

The three sensor rules don't show their count. Their cards, banner and
notifications name each failing sensor and say what's wrong with it, one line
each, using the names of the equipment items they're assigned to. The title is
the rule's own.

## Forecast warning rule set

Reads the ranked forecast-warning values above. All four arrive switched on.
See [Alarms](../features/alarms.md#the-forecast-warning-rules).

| Rule | Fires when | Severity |
| --- | --- | --- |
| Forecast wind warning | Any wind warning is in force | warn |
| Forecast gale or storm warning | The warning is a gale or worse | alarm |
| Forecast surf warning | A hazardous surf warning is in force | alert |
| Forecast warnings unavailable | No successful fetch for thirty minutes | alert |
