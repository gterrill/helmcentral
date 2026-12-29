# Anomaly detection

An engine that is struggling often shows it first as rpm that stumbles for a
second or two and then recovers, long before it quits. These checks watch for
that, and for other trouble that a normal gauge threshold never catches. Here
is what they cover:

- **Instruments:** An instrument that has quietly stopped telling the truth.
- **House bank:** A house bank that its alternators are still pushing after it
  has finished charging.
- **Engine pairs:** One engine of a pair pulling away from its twin at the same
  rpm.
- **Unusual engine readings:** A stretch where one engine's readings, taken
  together, look different from how that engine normally runs.
- **Unusual house bank readings:** A stretch where the house bank's voltage and
  current look different from how the bank normally behaves with the same things
  charging it.

Apart from the last two, each raises an ordinary alarm, with severity, dwell,
acknowledge, notifications and the alarm log behind it. Unusual engine and house
bank readings are a suggestion in your watch reports and never an alarm. See
[Alarms](alarms.md) for how the alarm system itself behaves.

See [Set up your vessel](../how-to/set-up-your-vessel.md) for picking the
engines and house bank that each check below watches.

## Sensor health

Three things can go wrong with a reading that a simple high/low threshold
never notices:

- **A frozen sensor:** The instrument network keeps hearing from the sender,
  but the number itself has stopped moving, even while the engine is clearly
  working (rpm swinging, well above idle). A coolant sender stuck reading 74°C
  forever looks fine on a gauge and hides a real overheat.
- **An impossible reading:** The value is outside anything a real sensor on a
  boat could ever report. Examples are a house bank at 400 volts or an engine
  at −40°C. That points to a dead or miswired sender, not a genuine reading.
- **A source gone quiet:** Something on the instrument network that was
  reporting steadily has stopped, mid-voyage, with nothing else on the network
  affected.

The impossible-reading and gone-quiet checks need nothing set up. They watch
whatever engines and batteries the boat is already publishing. The frozen check
needs at least one engine item assigned to a propulsion source (Settings →
SignalK), because it checks a stuck reading against that engine's own rpm.

Each of these alarms tells you which sensor it is about, by name, and what is
wrong with it, one line per sensor. For example:

- "Port Engine Starter Battery voltage 75.7 V · above the 70 V any 12, 24 or 48
  V bank reaches"
- "Port engine oil pressure has not changed in 15 minutes while rpm varied"
- "PORT START BATT has stopped sending"

When a gone-quiet device belongs to a piece of equipment, the alarm is on that
equipment instead. Every source an item holds is watched the same way: a tank
sender, an engine gateway, a generator's AC meter, the hot water heater's
temperature sensor. When one stops sending, you get an alarm titled for the
item, "Diesel tank Silent", or for the extra source, "Hot water heater
Temperature Sensor Silent" or "Generator AC Meter Silent". The card names the
item it is on, and the larger item it is part of, so a silent alternator reads
"Port alternator Silent" with "Port engine" under it. It says "Diesel tank has
stopped sending", or "Some of Diesel tank's readings have stopped" when another
device under the same source is still sending. A device that has only ever sent
a few readings doesn't count as still sending.

- **When it counts as quiet:** The same rules as the card above. A device that
  goes quiet with the engines, behind a shore charger that lost its power,
  or that you've told Helmcentral to ignore, raises nothing. An engine's own
  source going quiet raises its alarm when its connection has been lost, and
  nothing when the engines were simply switched off.
- **Several devices sending the same reading:** SignalK often passes on only one
  of them, such as one solar charger out of four. Helmcentral also checks whether
  the others are still sending, so a device SignalK passes over doesn't raise an
  alarm while it's working.
- **A part that runs with its item:** Some parts only report while the item
  they're part of is running. An alternator is the usual one, and a watermaker
  that runs only with the generator is another. When a part's profile says so,
  Helmcentral judges it by whether its item is running, and not by the 60 second
  window above. While the item is off, the part raises nothing. While it runs,
  the part goes on alarm about three minutes after its last reading, which is
  120 seconds of silence and then the usual 60 second wait. It counts from when
  the item started if that's later, so a part that has been silent for hours
  isn't raised for the time the engine was off. The card says
  "Port alternator has stopped sending while Port engine is running". If
  Helmcentral can't tell whether the item is running, such as an engine whose
  whole connection has gone quiet, the part is watched like any other. A
  generator counts as running when it says it's running, warming up or cooling
  down, or when its AC meter shows power above zero. It counts as off only when
  it says stopped and its AC meter reads no power, so a generator you started at
  its own panel isn't taken for off. A reading that's more than two minutes old
  doesn't count, and nothing is judged while the instrument feed is down. See
  [Equipment profiles](../reference/equipment-profiles.md)
  for how to set it.
- **One alarm per item:** When a gateway that serves several items dies, each
  item has its own alarm. A device that sends readings for two items puts both
  on alarm.
- **The shared card:** "Instruments Silent" lists only the devices no item
  holds. A device that sends both item readings and other instrument readings is
  reported on its item alone.
- **No settings:** These alarms follow the item's sources, so they aren't in the
  rules list and Mate doesn't list them, and there's nothing to edit. They have
  a 60 second wait before they raise, and they carry no chart. The card keeps
  an **Ignore** button for the silent device, as the shared card has.
- **Sensors that send nothing:** A sensor that is still connected but sends no
  value raises no alarm. The tile or gauge shows a dash.

The names are the ones you give your batteries and engines, taken from their
equipment items. Where a source has no item, the card uses what the boat's own
instruments call it.

A Victron device that reaches Helmcentral through a GX shows the name you set
for it on the GX. If you haven't set one, the card says what kind of device it
is, such as "Victron charger" or "Victron solar charger". To give a device a
proper name, set one on the GX.

A serial instrument can send several kinds of data. A combined AIS, GPS and
instrument multiplexer is one example. It shows as one device on the card,
named for its connection. Here's how the card describes it:

- **All of it quiet:** The card says what the device carried: "Vesper Cortex
  has stopped sending AIS, position, heading, wind, depth, boat speed, log and
  weather".
- **Only part quiet:** The card lists what only that part carried. If the rest
  still arrives, it says "some of its data" instead.
- **The title:** The card is titled for the device ("Vesper Cortex Silent", or
  "Vesper Cortex Partly Silent" when some of it still sends). If more than one
  device has gone quiet, the title is "Instruments Silent". The title is set
  when the alarm is raised and doesn't change while it is up.
- **Ignoring it:** The card has one **Ignore** action for the whole device.

Some equipment goes quiet on purpose. A shore charger loses its power when you
disconnect shore power, and the card doesn't report it. When the boat's AC
input switches to battery, a device whose last report was within a minute of
the switch, before or after, is left out. This only works when something on the
boat reports the AC input source (a Victron GX does). Helmcentral does report
these cases:

- A device that goes quiet while you are on shore power.
- A device that goes quiet more than a minute from the switch.
- A device that stays quiet after you reconnect shore power.
- The instrument that reports the AC input, and anything behind it if it goes
  quiet too.

The impossible-reading check looks at batteries, not at chargers. On some
boats, a solar charger reports its panel array's voltage under a battery
number, and 76 volts is a normal array but an impossible battery. Sometimes
every device reporting a battery number is a charger, and each of those
chargers also feeds another battery number that a non-charger reports. In that
case, Helmcentral doesn't treat that number as a battery. A charger on its own
is still checked, and so is anything Helmcentral can't identify.

A charger on its own is the case you can fix by hand. Say a lone solar charger
reports its panel voltage under a battery number and keeps raising impossible
readings. Open **Settings → SignalK → Discovery** and find that battery number.
Choose **Mark as charger input**. Helmcentral then treats it as a charger's
input, not a battery, and stops checking it.

- Which rows offer it: Battery numbers that no item owns, that something has
  reported, and that Helmcentral doesn't already recognise as a charger input.
  Helmcentral refuses a number that an item owns or that a device known not to be
  a charger also reports, because it could be a real battery.
- When the mark stops applying: A mark only counts while no item owns the number
  and no device known not to be a charger reports it. If you give the number to
  an item, or a battery monitor starts reporting on it, Helmcentral checks it as a
  battery again. The row says which, and keeps your mark in case that changes
  back. A device Helmcentral doesn't recognise yet doesn't cancel your mark.
- If nothing has reported the number since Helmcentral started, the row says the
  mark waits.
- Taking it back: **Unmark charger input** is on every row you marked. A number
  Helmcentral recognised on its own says **Charger input, not a battery** and has
  no button.

Say you know a sensor is dead and you don't want it watched, such as a broken
exhaust temperature sender. You can exclude it from its own alarm card with an
**Ignore** action named for that sensor. See
[Set up your vessel](../how-to/set-up-your-vessel.md#excluding-a-sensor-you-know-is-dead).

## Charging into a full house bank

This watches for the house bank being driven higher by its alternators or
chargers after it has already finished charging. It looks for a high state of
charge, a pack voltage at or above the warning point, and real current still
flowing in. That is the pattern behind a battery management system (BMS)
tripping its protection disconnect mid-voyage. The bank looks fully charged,
and the charging sources don't know it, so the BMS eventually has to step in. A
second, tighter tier watches for the bank being driven further still, toward
the point where a BMS would act.

It needs a house bank chosen under Settings → SignalK → Roles. The bank's
equipment item also needs its cell count and a battery profile, so that
Helmcentral knows what "full" and "too high" mean for your own pack chemistry.

## Engine differentials

This check applies when two or more engines run matched at the same rpm.
Helmcentral compares each engine's coolant temperature, oil pressure, boost
pressure, load and transmission readings against the others. A gap that grows
well past what your own boat normally runs points to a developing fault on one
side, before it becomes a breakdown. Port always running a little warmer than
starboard is normal, and Helmcentral learns that. Port suddenly running ten
degrees warmer than usual at the same rpm is not normal.

These alarms stay switched off until Helmcentral has learned your boat's own
normal gap from several weeks of history. Once raised, they stay up until a
steady run shows the difference has really gone away. They don't clear the
moment the numbers touch back down.

It needs at least two engine items assigned to propulsion sources in Settings →
SignalK.

## Unusual engine readings

Helmcentral learns what's normal for each engine from that engine's own
history, and points out a stretch when its readings stop looking like that. It's
a suggestion to take a look. It never raises an alarm, and it never says why.
Here's how it works:

- **What it learns:** For each engine, at each 200 rpm band, it learns the usual
  coolant temperature, oil pressure, boost, load and fuel rate. It also learns
  gear oil pressure and temperature and exhaust temperature. It learns how they
  move together too. That's how it notices oil pressure that's fine on its own
  but low for that load. It works with a single engine, because the engine is
  compared with itself.
- **What counts as unusual:** Three minutes or more in a row. Helmcentral names
  the reading that stood out most. It gives that figure against the usual one at
  that rpm, in your units. For example: "Port engine oil pressure ran low from
  2.10 AM to 2.40 AM: 280 kPa against a usual 340 kPa at 1,800 to 2,000 rpm."
- **Where you see it:** In an **Unusual** block of a [watch report](watches.md),
  below what needs a look, and only when the watch covers Instruments. It's never
  counted as something to look at. You can also ask Mate, and an
  [outside assistant](outside-assistants.md) can read it once you switch that on
  for its token.
- **What it learns from:** Your InfluxDB history over the last 90 days, for the
  minutes the engine ran steadily. That means at or above 900 rpm, coolant above
  65°C, ten minutes into the run, and rpm and coolant steady for the last five
  minutes. Minutes close to an alarm for that engine are left out, so a fault
  isn't learned as normal. So are the minutes of a stretch you've said was real,
  and the days of a repair you've logged with a start date. See
  [Telling it what you think](#telling-it-what-you-think).
- **How much it needs:** An hour of steady running from at least two separate
  runs at an rpm band before it judges that band. Until then the report says so,
  for example "Not judged: 1,400 to 1,600 rpm has 22 minutes of history, needs
  60". A band you stop using keeps its last normal for about six months,
  unless you've since marked a stretch real, or logged a repair, from the time it was learned.
- **When it updates:** Every 24 hours, and straight away when you change the
  InfluxDB settings, add, remove or re-number an engine, or switch a reading on
  or off.

The house bank is learned the same way, in its own right. See
[Unusual house bank readings](#unusual-house-bank-readings).

It needs InfluxDB set up under **Settings → InfluxDB**. Without it the watch
report leaves the block out, and Settings and Mate say "No learned normal:
InfluxDB is not set up." If you keep a bucket of
one-minute averages, name it in **One-minute bucket (optional)**. Otherwise
Helmcentral works the minutes out from your main bucket. See
[Keep a longer history in InfluxDB](../how-to/keep-longer-history-in-influxdb.md).

### How it decides a minute is unusual

Helmcentral measures each steady minute against what that engine usually does at
that speed, using a measure called Mahalanobis distance. Here's how it works:

- **What it learns:** For each engine and each 200 rpm band, it learns the usual
  value of each reading, and how the readings move together. Oil pressure falls
  as the coolant warms, for example.
- **The score:** Each steady minute gets a distance from the band's usual. It's
  measured in the readings' own usual spread, and it allows for readings that
  normally move together. Two readings that rise together don't count twice.
- **Why that matters:** A minute can be unusual when every reading is inside its
  own limits but the combination isn't. Say oil pressure is normal for the rpm,
  but low for that coolant temperature. Checking each reading on its own would
  miss it.
- **The line:** A minute is unusual when its distance is past the larger of two
  figures. One is the distance that only 1 in 200 of the band's own training
  minutes went over. The other is the distance that chance alone would pass 1
  time in 100.
- **A stretch:** Three unusual minutes in a row make a stretch. The reading named
  in the report is the one that added most to the distance.
- **Faults in the history:** Once it has learned a band, it drops the most extreme
  of the training minutes and learns again, so a fault nobody noticed doesn't
  become normal.

### Telling it what you think

A stretch in a watch report has three small buttons under it: **Real**,
**Normal** and **Don't know**. Your answer shows under the stretch afterwards, as
"You said: real", and you can change it at any time. A stretch that falls across
two of your answers shows the one that covers most of it. (For **Don't know** it reads
"You said: don't know".) Here's what each answer does
the next time Helmcentral learns:

- **Real:** You agree something was wrong. Helmcentral leaves those minutes out of
  what it learns, the same way it leaves out minutes near an alarm, so the fault
  isn't learned as normal.
- **Normal:** That's how the engine runs. Helmcentral never points out those
  minutes again, and it keeps them in what it learns, even where it would otherwise
  have set them aside as strange. That promise is for those minutes only. The same
  pattern on another day can be raised again, until the engine has run that way
  enough for Helmcentral to learn it. An alarm for that engine still wins: the
  minutes near one stay out of what it learns.
- **Don't know:** Helmcentral keeps your answer and changes nothing.

A **Real** or **Normal** answer starts a new round of learning within a minute. Mate
sees your answer too, so it won't raise a stretch you called normal as worth a look
again.

A repair you log can tell it the same thing. When you log a repair on an engine
(**Inventory → Equipment**, the engine's own page, **Add log entry**), the **Started
showing** date says when the fault first showed. The engine's readings from the
start of that day until the end of the repair's date are left out of what it learns.
The days run on the boat's clock. Leave the date blank and nothing is left out.

If the engine is renumbered or removed before you answer, Helmcentral says the
engine is no longer set up and keeps nothing. If the boat's time zone isn't known
when it learns, a repair's dates can't be placed. It says so, and keeps the normal
it had.

### Which readings it uses

Helmcentral decides from the readings themselves. It leaves a reading out in
five cases:

- **It never changes:** A sender stuck on one value.
- **It's often missing:** It's absent from more than a fifth of the steady running minutes.
- **It's impossible:** It reports values no real sender could give.
- **Two devices report it:** Both send the same minutes at the same time, so
  Helmcentral can't tell which one to believe.
- **The sender changed:** The reading moved to a new device that has less than an
  hour of history. Helmcentral keeps the bands it has, without that reading, and
  starts to use it once the new device has an hour of running. It reads that one
  device from then on and never a second one in its place. If that device goes
  quiet while the engine runs, the report says so and Helmcentral relearns at the
  next update.

**Settings → InfluxDB** lists each engine's readings, and the house bank's, with
the reason beside any it left out. A sender you repair starts to count by itself once it has an hour of
running.

You can also switch a reading off there yourself. The switch uses the same list
as **Ignored sensors**, so a sender you ignore is left out here as well. A reading
you switch off is never judged or named, even in a band learned before you
switched it off. That band says it is relearning at the next update. The rpm and
coolant readings are what Helmcentral uses to tell when the engine is running
steadily. If you switch one off, the engine isn't judged, the page says which
reading is off, and the switch stays there for you to turn it back on.

### Where it stops

- **A change in how you run:** A new propeller, a different fuel or a new habit
  changes what's normal. Until Helmcentral has learned it, it can read as unusual.
- **A cause:** It says which reading and which way. It doesn't say what's wrong.
- **A live alarm:** It looks at a stretch afterwards, when a report or Mate asks.
- **Small changes:** A change smaller than about 1°C or 10 kPa is never called
  unusual, however steady the reading has been. A coolant sender that sits on one
  value and now and then dips a degree won't set it off.

## Unusual house bank readings

Helmcentral learns what's normal for your house bank from the bank's own
history, and points out a stretch when its readings stop looking like that. It's
the same kind of suggestion as for the engines: it never raises an alarm, and it
never says why. A bank that sags on a quiet night, or charges at less than it
usually does from the same source, shows up even when no alarm threshold has
been crossed. Here's how it works:

- **What it learns:** The bank's voltage and current, and how they move together,
  for each combination of what's charging it and how full it is. It also takes in
  the alternators' current added together, the shore charger's current and the
  inverter's AC load, for whichever of those the boat has. That's how it
  notices a voltage that's fine on its own but low for the current the bank is
  taking.
- **What's charging:** Four things, any number at once. Shore power counts when
  the shore charger draws more than half an amp from the dock. Solar counts at
  100 W or more, and keeps counting until it falls under 50 W. The generator counts when the inverter's AC input draws more than
  100 W, and that reads as "AC input" if you haven't chosen a generator. The
  engines count when any engine's revolutions are above zero. With none of them,
  the bank is "with nothing charging".
- **When a reading is missing:** An engine publishes nothing while it's off. The
  charger publishes no shore input while the dock is unplugged. A solar controller
  publishes nothing at night. Helmcentral reads each of those as that source being
  off, and doesn't judge those readings, only uses them to tell what's charging.
  Helmcentral never fills a gap in with a zero.
- **How full:** Four bands of charge: under 40 %, 40 to 60 %, 60 to 80 % and 80 to
  100 %. A bank on solar at 70 % is compared with itself on solar at 70 %.
- **What counts as unusual:** Three minutes or more in a row. Helmcentral names
  the reading that stood out most. It gives that figure against the usual one in
  your units, for example "House bank voltage ran low from 2.10 AM to 2.40 AM:
  25.6 V against a usual 26.1 V with nothing charging, 60 to 80 % charge."
- **Where you see it:** In the same **Unusual** block of a
  [watch report](watches.md) as the engines. The two share its two lines, worst
  first. You can also ask Mate, and an [outside assistant](outside-assistants.md)
  can read it once you switch that on for its token.
- **What it learns from:** Your InfluxDB history over the last 90 days, for the
  minutes when the same things had been charging for the last ten. Minutes close
  to an alarm are left out. That means any alarm on the bank, an alternator, the
  shore charger, the inverter, solar or the generator, such as a battery
  management fault, and the full-bank charging warning. A rule of yours
  for the bank's voltage or charge going below a limit isn't one, because a low
  bank is the bank being used. A high one is. So are the
  minutes of a stretch you've said was real. So are the days of a repair logged
  on the bank or on any of those items with a start date. See [Telling it what you think](#telling-it-what-you-think).
- **How much it needs:** An hour of such minutes from at least two separate runs
  before it judges a combination. A run is an unbroken spell with the same things
  charging, and a gap of up to five minutes doesn't end it. Until then the report
  says so, for example "Not judged: the house bank on solar and generator, 60 to
  80 % charge has 22 minutes of history, needs 60". A combination you stop using
  keeps its last normal for about six months.
- **When it updates:** Every 24 hours. It also updates straight away when you
  change the InfluxDB settings or switch a reading on or off. The same goes when
  you choose or change the house bank, an alternator, the shore charger, the
  inverter or the generator.

It needs a house bank chosen under **Settings → SignalK**, and InfluxDB set up
under **Settings → InfluxDB**. Without a bank, Settings says "No house bank is
chosen." and the engines are learned as usual. A boat with a bank but no engines
is learned too.

A few things work as they do for the engines:

- **Your answers:** You answer a stretch with **Real**, **Normal** or **Don't
  know**, and the answer is used the same way.
- **Readings it leaves out:** A reading that never changes, is often missing or is
  impossible is left out. **Settings → InfluxDB** lists the bank's readings with
  the reason beside any it left out, and a switch for each. The alternators are one
  row, "Alternator current", and its switch turns all of them off together. The inverter's load is one row
in the same way, whatever the names it is published under.
- **Readings that come and go:** The shore charger's current and the inverter's load
  are learned only for the combinations where they report. A minute missing one of
  them in a combination that normally has it isn't judged, and a sender that goes
  quiet there is reported as gone quiet.
- **The alternators:** They are judged together, as one total of whichever report
  that minute. If one alternator's sender dies while you motor, the total, or the bank's
  current, shows as running low. If none report, the minute isn't judged.

Where it stops:

- **While the charging changes:** The first ten minutes after something starts or
  stops charging aren't judged, because the bank is still settling.
- **A new bank or a changed setup:** A different battery bank, or a changed
  charger, changes what's normal. Until Helmcentral has learned it, it can read as
  unusual.
- **A cause:** It says which reading and which way. It doesn't say what's wrong.
- **A live alarm:** It looks at a stretch afterwards, when a report or Mate asks.

## Engine stumble

Hold the engine at a steady throttle. If rpm dips 40 rpm or more (or 3% of the
steady figure, whichever is greater) for a few seconds and then comes back,
that's a stumble. One now and then is nothing. A run of them, with the throttle
untouched, means the engine isn't getting what it asks for. Helmcentral
counts the stumbles on each engine over the last ten minutes. When the count
reaches three, it raises a warning titled with the engine's name (for example,
"Port Engine RPM Dips"). The card gives the count and the worst dip, for
example "6 RPM dips in 10 min · up to 140 rpm below 1170 rpm". The warning
clears once ten minutes pass without a stumble. Helmcentral reports what the
engine did. It doesn't know why.

What doesn't count:

- **A throttle change:** If rpm drops and stays down, you moved the lever.
- **Low rpm:** Anything under 800 rpm is ignored, so idling and shutdown never
  trip it.
- **A dip on both engines of a twin at about the same moment:** Both propellers
  unloading on the same wave is the sea, not an engine. A dip on one engine
  alone still counts, and a single-engine boat gets no such filtering.

This needs nothing set up. From the moment Helmcentral starts, it watches every
engine the boat reports rpm for, and the warning is already switched on. An
engine that first appears later gets its own warning then. An engine with an
equipment item is titled with the item's name. Otherwise, the title uses the
engine's own identifier ("Port"). You can edit or remove the alarm rule in
Alarms like any other, and a restart doesn't undo removing it.
