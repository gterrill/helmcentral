# Mate

Mate is a chat assistant that answers passage-planning questions. It uses the
same live data the rest of the dashboard already has: your position, the
forecast providers you've configured, and the tide station you've picked.
Ask it something like:

> We're at Hook Reef. Should we visit Tongue Bay or Blue Pearl Bay first
> over the next two days?

It looks up both places and checks wind and tide for each. Then it comes back
with a short answer and a comparison table, in the units and time zone the rest
of the dashboard uses.

The answer appears as Mate writes it, rather than after the whole reply is
ready. While Mate is still working, a small box under your question shows what
it's doing: what it's thinking, and a line naming what it's looking up ("Tongue
Bay · tides at Mackay…"). When the answer begins, the box folds into one line
above it. See
[What Mate did](#what-mate-did). Mate holds back its first paragraph until it
knows whether those words are the answer or only something it said before going
to look something up, so a short answer appears whole and a long one starts a
moment after Mate begins writing.

A new conversation opens with a short list of what Mate can check, so you can
see what to ask about. The list covers position and wind, instrument history,
watching a reading for a few minutes, nearby vessels, forecasts and tides,
passage estimates, your passages and season, places, equipment and
maintenance, and your documents.

Mate answers one question at a time in each conversation. Here is how that
works:

- **Send is greyed out:** It stays greyed out until the answer is in or you
  stop it.
- **A question that arrives mid-answer:** Suppose a question arrives by voice,
  from Help or from a selection, while the sheet is still answering. It waits in
  the box, with "Mate is still answering the last question." above it, and you
  send it once the answer is in.
- **A question from another device:** One that reaches Mate from another device
  gets the same sentence, rather than a second answer.

Mate keeps writing the answer even if you switch to another panel or the sheet
closes. When you come back, you'll find it still arriving or already finished,
footer and all. Only the stop button next to a question cancels it, and leaving
the page never does. If you've moved on by the time it finishes, a toast tells
you Mate answered (or couldn't), with a button that takes you straight to that
conversation.

## Asking Mate

There are two ways in:

- **The Mate panel:** The sidebar's Mate panel is the full conversation view.
  It has a list of past conversations down one side and the current thread on
  the other, like any chat app.
- **The sheet:** The header's sparkle button, on every panel and every
  dashboard page, opens Mate as a sheet over whatever you're looking at. That
  way, asking a question about the forecast doesn't mean leaving it.

Both talk to the same conversations. The sheet is the quick channel for a
question that doesn't need its own screen. It keeps adding to the current
conversation, no matter how long you leave it, until you press its "New
conversation" button. Its "Open in Mate" button hands that thread to the full
panel and takes you there, for when a question turns into a longer working
session.

Both always open on a fresh, blank conversation. Neither resumes the last
active thread, and nothing is saved until you send a question, so
opening Mate and changing your mind leaves nothing behind. The one exception
is a reply that's already being written when you close and reopen the sheet
mid-answer, which keeps arriving as it was.

To pick up an earlier conversation, choose it from the panel's list, or use the
sheet's search. The search icon in its header opens a quick list of your 8 most
recent conversations. You can also type to find a conversation by any word in
it, not just its title. A match inside a conversation shows a line of the
matching text under the title.

On a phone, the panel has no list down the side. Press **Chats** at the top of
the panel to open that same quick list, and **New** beside it to start a blank
conversation.

The panel lives at `/mate`. You can open a specific conversation directly at
`/mate/<thread-id>`, for example `/mate/12345`.

## What it knows

Every question starts with some facts about your vessel, exactly as the
dashboard shows them right now: your live position, heading, speed and apparent
wind, the current place name, and whatever marine warning is in force for your
zone. If a reading is unavailable, Mate says so rather than guessing: an
unknown wind reads as "unknown", not as a number that happens to be wrong.

Mate also knows when you're moored or anchored. That way "back to the marina"
after a trip means the spot you're leaving from, not your home marina. It's the
same with the tide. Once the sounder has
[learned how the tide runs there](anchor-watch.md#at-a-berth), Mate gives you
the times of high and low water at your own spot.

On request, it can look up more than that. Here is what it can do:

- **Forecasts for any place:** It can look up wind, wave and tide forecasts for
  any named place, not just where you are now. If the name doesn't resolve, a
  provider is down or no tide provider is configured, it says which one failed.
  It never invents a forecast for a place it couldn't find, or a tide time from
  a provider that returned nothing.
- **Wind and sea angle:** When it plans a passage leg, it calculates the wind
  and sea angle against your planned course rather than judging it by eye. That
  way, it calls a following sea and a head sea correctly.
- **A fair-tide departure:** See the next section.
- **Places you've named:** Give it a position for a spot the map doesn't name,
  and it offers to save it, then finds it by name from then on. See
  [Places you give Mate](place-names.md#places-you-give-mate).
- **An anchorage:** See "Assessing an anchorage" below.
- **A marina:** See "Checking a marina" below.
- **Passage time and fuel:** See "Passage estimates" below.
- **Who else is around:** See "Nearby vessels" below.
- **How the boat is doing:** See "A status update" below.
- **Faults in a reading:** See "When a reading looks wrong" below.
- **Maintenance, inventory, alarms, the boat's details and the app:** Each has
  its own paragraphs below.

[What Mate can look up](../reference/mate-tools.md) lists the provider each of
these draws on. It also explains what counts as "nearby" for a place search,
and what you see when a lookup fails or isn't set up.

### Positions you type

When you type a position into a message, Helmcentral calculates the decimal
figures itself and tells Mate to use them, so Mate doesn't do the sum. A
position worked out by a model can land a few tenths of a mile off, and the
shelter check and passage estimate would then use the wrong spot. Mate keeps
the last eight you gave in the conversation. Your figure wins over one from an
earlier answer or a place search for the same place, and a newer one you give
replaces an older one.

Helmcentral reads a position when each half has N, S, E or W, a degree mark and a
minute mark:

- **Degrees and minutes:** `021º40.271' S / 150º17.341' E`.
- **Degrees, minutes and seconds:** `20°32'40.5" S 149°07'08" E`.
- **The letter first:** `S 21°40.271' E 150°17.341'`.
- **Labelled:** `Lat 21°40.271' S, Lon 150°17.341' E`.

The halves go in either order. Split them by a space, a comma, a slash, a dash, a
new line or the word "and". A list of positions works too, one after another. If
one message gives several, Mate goes by what you say about them.

Helmcentral would rather read nothing than read a position wrongly, so it leaves
some things alone:

- Anything without those marks, like `20 32.676' S` or `Variation 12° E`.
- Minutes of 60 or more, a latitude past 90 and a longitude past 180.
- A position with something like half of one on the same line, like `Heading 150°
  E,` right before it, or a number straight before its first half.

Mate is told to ask you to rewrite a position in degrees and minutes that
Helmcentral couldn't read, rather than working it out. Decimal degrees aren't
converted, because Mate only has to copy them. That includes `21.6712 S`, where
it only has to get the sign right.

A position in a document or a web page isn't converted, and neither is one Mate
finds by place name. Mate is told to use the figures you gave, but we can't make
a model obey.

### A fair-tide departure

For a passage leaving from where the boat is now, Mate can pick a departure
time that gives you a fair tidal stream. It ranks departures over the next day
by how much of the run has the stream with you, then recommends the best one
and names the time to avoid.

Mate follows the Open-Meteo model's total current along your route. That's the
tide plus the ocean currents, such as the East Australian Current, which can
swamp the tide offshore. For each departure it gives the average stream along
your course over the run, and the strongest, in knots, with you or against you.

- **How it ranks:** When you give Mate a route and the model has a current for
  any of it, Mate ranks every departure on the model. The share of the run "with
  the stream" is the share of the covered run with a modelled current in your
  favour. It doesn't use the tide then, so it doesn't talk about leaving on the
  flood or the ebb.
- **Gaps in the model:** Near shore, in a river or marina, and for hours the
  forecast doesn't reach, the model can have no current. Mate works the figures
  from the parts of the run that do have one, never counting a gap as slack. For
  each departure it says how much of the run the model covered and which stretches
  of the route, in nautical miles from the start, it didn't, and tells you to
  check those stretches against the tidal stream atlas. Mate only offers a
  departure as the best or the one to avoid when the model covers at least half of
  its run. If no departure reaches half, Mate still ranks the ones with data and
  says the figures rest on a small part of the passage.
- **When the tide is used instead:** Mate times the stream from the tide station's
  high and low water, using the flood direction from your standing notes, from you
  or from its own general knowledge (it says which), only when you give it no
  route or the model has nothing at all for the run, for example when no Open-Meteo
  marine plugin is installed. Only then does the answer name the tide station and
  the flood and ebb spells. Helmcentral writes a line in its log each time. If the
  tide is needed and there's no flood direction, Mate says it can't time the
  stream instead of guessing.
- **If the model can't be reached:** A failed request to Open-Meteo isn't treated
  as "no current here". Mate says the request failed and doesn't fall back to the
  tide.
- **Your route:** Mate takes the route from the passage estimate, takes the boat
  along it at a steady speed and reads the current at each point, with the course
  of the leg it's on. If the route starts away from where the boat is, such as in
  open water off a creek, Mate uses it and says how far away it starts. Without a
  route Mate doesn't read the model at all, because one spot isn't the whole run,
  and times the stream from the tide instead. If the passage estimate left the
  route out, Mate says that's why.
- **A modelled figure, not a measured one:** The model works on a grid about 9 km
  wide. It doesn't resolve river entrances, narrow straits or shoals, and the
  rates there are likely to be understated. Mate says the figures are modelled and
  still tells you to check narrow water against the tidal stream atlas or the
  cruising guide. If the Open-Meteo marine plugin on the boat is too old to give
  currents, Mate says so. Install the updated one.
- **Your standing notes:** Put the local flood direction in your standing
  notes, along with any lag between high or low water and the stream turning,
  and Mate uses them when it has to time the stream from the tide.
- **Stream against wind:** Where the stream sets against the forecast wind
  during the run, Mate warns that the seas will be steeper and shorter. It also
  says when the fair-tide departure runs into that.
- **A course across the stream:** A course square across the stream gains
  little from timing, and Mate says so.

### Assessing an anchorage

When you're choosing where to anchor, Mate can look an anchorage over for the
time you'll be there. Ask about a bay or a position, and say when you'll arrive
and when you'll leave. If you don't say when you'll leave, Mate assumes 8.00 AM
local time at the anchorage, the first one at least six hours after you arrive,
and tells you that's what it assumed. A stay can be up to seven days. Here's
what Mate reads for you:

- **Shelter:** It reads the charted coastline and reefs around the spot. Then it
  reports the compass arcs the spot is sheltered, partly sheltered and exposed
  from, such as "sheltered from NNE through S (030°–190°)". Inside a reef, Mate
  gives the reef's width in each direction. It also tells you that reef shelter
  depends on the tide.
- **The forecast over your stay:** The wind, gusts, wind direction and waves
  every three hours from the hour nearest your arrival to the hour nearest your
  departure. Each row says whether the spot is sheltered, partly sheltered or
  exposed from that wind, and each day says which of those the wind was for
  most of it. Mate uses these to tell you which hours put the boat on a lee
  shore.
- **The tide:** The height when you arrive, each high and low water during
  your stay, and the range between the highest and lowest. If fewer
  than two high or low waters fall inside your stay, the range also uses the one
  before you arrive and the one after you leave, and Mate says so. If the tide
  prediction ends before you leave, the card says when it ends.
- **Depth, swing and clearance:** The water at the anchorage, and what it means
  for your stay. Mate works out the water under the keel at the lowest low water
  of your stay, the chain you need at the highest high water, and how far the
  boat swings on that much chain. The next section explains where the depth
  comes from and how each check is worked out.
- **What the map records nearby:** Anything within a nautical mile that
  OpenStreetMap lists as a restricted area, a public mooring, an anchorage area,
  a seabed area or the bay the spot is in. A restricted area that prohibits
  anchoring is a no-go. Mate says that first instead of recommending the
  anchorage. A marine park is listed with a reminder to check its zoning,
  because the map doesn't say whether the zone allows anchoring. Public moorings
  list the largest vessel they take and their class, where the map shows them. A
  mooring with neither is listed as "Details not tagged".

Helmcentral keeps each map lookup for six hours, so asking again about the
same spot with a different arrival or departure time answers faster. Asking
again about the same position within six hours reuses the earlier lookup. If the
map server fails, Mate says so. It never fills in with an older lookup.

The map is kept up by volunteers, so Mate treats anything it doesn't list as
unknown, never as missing. An empty list means nothing is mapped, not that
nothing is there. Mate gives you no holding from this lookup. It says so if it
uses what it knows of the place for holding.

#### Depth, swing and clearance

Mate never gives you a depth from its own knowledge of a place. The depth comes
from one of two places, and Mate always says which one it used:

- **A figure you gave it:** If you tell Mate the depth in the conversation, such
  as "it's 4 metres there at low water", Mate uses that. It reads "4.0 m at
  datum, from you". A figure you gave wins over a saved one.
- **A saved place:** If you've saved a place within 0.1 nm of the anchorage, and
  you've given that place a depth, Mate uses it. It reads "from saved place
  Butterfly Bay (charted 2026-11-01)". If several saved places are within that
  distance, the nearest one that has a depth counts. A nearer place with no
  depth doesn't count. See
  [Places you give Mate](place-names.md#places-you-give-mate).

Depths are in metres at chart datum, the same datum the tide table uses. If
Mate has neither, it tells you the depth is unknown, tells you to check the
chart, and lists the three checks below as skipped, with the reason.

With a depth, Mate makes three checks over your stay:

- **Water under the keel at low water:** The depth plus the height of the lowest
  low water in your stay, less your boat's draft. Mate compares it with the
  clearance you want at low water, to the nearest tenth of a metre as the card
  shows it, which you set under **Settings → Anchor Watch**. The draft comes
  from your boat's instruments. If they don't report it, Mate skips this check
  and says the draft isn't reported. It never assumes one.
- **Chain needed at high water:** The depth plus the highest high water in your
  stay, plus the height of the bow roller, worked out by the ratio method: five
  times that, or seven times from 20 knots of wind. Mate compares it with the
  chain you have aboard and says either that it's enough or how many metres
  short it is. The wind is the strongest gust in any hour of the forecast
  between your arrival and your departure, rounded up to the anchor rode
  planner's wind band. If the forecast ends before your stay does, Mate still
  checks and says the wind was only checked up to the time the forecast ends.
  The same goes for the tide. If the tide prediction ends before your stay does,
  the water, chain and swing checks each say a lower or higher water may follow.
  The card shows when the prediction ends. If you've set the catenary method
  under **Settings → Anchor Watch**, Mate skips this check and the swing, and
  says why. The catenary method needs the sea state and the seabed, and
  Helmcentral doesn't know either for a stay that hasn't begun. Set the method
  to ratio to have Mate check the chain.
- **Swing:** How far the boat swings around the anchor on that much chain. It's
  the same figure the anchor rode planner gives: the chain, plus the distance
  from the bow to the GPS, plus the boat length. If you're short of chain,
  Mate works the swing out for all the chain you have aboard and says so, since
  that's the circle the boat will make. The length is the one in
  **Settings → Anchor Watch** or, if that's blank, the one your boat reports or
  your vessel particulars hold.

If a check needs something Helmcentral doesn't have, Mate skips it, and the card
and Mate both say what's missing. That might be the tide, the forecast, the
draft, the boat's length or one of the anchor settings. A skipped check is never
shown as passed. If a check finds a problem, such as less water under the keel
than you want or not enough chain, Mate says so plainly.

If Mate's answer states a depth for an anchorage that has neither of those
sources, it's sent back to look the anchorage up and answer again. When the
Offline coastline is off, the anchorage lookup can't run. Then Mate is sent back
to use only a depth you gave or one it read from the boat, or to leave the depth
out.

Treat the shelter as a first look, and Mate says so. It works from the shoreline
as charted, so it can't see wind bending round a headland, gusts funnelling down
a valley or swell wrapping round a point. That means it can read an anchorage as
better sheltered than it is on the side where swell curls in. It's only as good
as the chart.

Each part is checked on its own. Shelter is the one part Mate can't do without.
If the coastline can't be read, Mate tells you why and doesn't guess. If the
forecast, the tide or the map lookup fails, that part says what went wrong and
shows nothing. Mate tells you it wasn't checked instead of filling it in from
memory. If Mate's first answer calls an anchorage exposed or sheltered from
a wind without reading the coastline, it's sent back to read it and answer
again.

Under the answer, Mate shows an anchorage card. Here's what's on it:

- **The top:** The anchorage's name, then your arrival and departure in local
  time at the anchorage.
- **Shelter:** A compass ring of 36 spokes, one for every 10° of wind direction.
  The colour of a spoke says how sheltered you are from wind coming from that
  direction. Blue is sheltered, amber is partly sheltered, red is exposed and
  grey is reef. A spoke's length shows how far the wind has run over water, up
  to 15 nm, so a short spoke means land is close by on that side. A thin band
  just outside the ring repeats the colour of all 36 directions, so a sheltered
  side with no spoke to see still shows. Beside it are the arcs in words.
- **Forecast:** A table of the three-hourly rows. Each row has the time, the
  wind and gust in knots, the direction it's from, a badge for the shelter from
  that wind, and the waves. Wave heights follow your distance units. Below it is
  each day's prevailing shelter.
- **Tide:** The tide station and how far away it is, the height when you
  arrive, the high and low waters and the range. Heights are on the tide table's
  datum, not charted depth.
- **Local features:** Restricted areas first, with a prohibition in red. Then
  the public moorings grouped by size limit and class, with the nearest
  distance, the anchorage and seabed areas, and the bay.
- **Depth and swing:** The depth Mate used and where it came from, then the
  water under the keel at low water, the chain needed at high water and the
  swing. Each has a badge in words, such as **OK**, **Too shallow**, **Short by
  20.9 m** or **Skipped**, and a skipped check gives its reason. Distances follow
  your distance units.
- **Map:** Folded away until you tap **Map**. It shows the same spokes drawn out
  over satellite imagery in the same colours. It also shows the moorings
  labelled with their size limit, restricted areas shaded, and anchorage and
  seabed areas outlined. When Mate has a depth, a dashed circle shows how far
  the boat swings around the anchorage. The OpenSeaMap layer draws the marks, as
  on the anchor watch map, and the satellite button turns off the imagery. Place
  names show on the map: bays and straits, islands, peaks, towns and marinas. A
  key in the bottom-left corner says what each shelter colour means. It doesn't
  move when you scroll the conversation past it: use two fingers, or hold ⌘
  (Ctrl on Windows or Linux) while you scroll, to pan and zoom it. If the map's
  too small to read, tap the full screen button. It opens the map across the
  whole screen, with zoom buttons, and you can drag it with one finger and pinch
  to zoom. It opens where you had panned and zoomed the card. An active alarm
  still shows at the top there. Close it to come back to the card, which keeps
  the view you left in full screen. A browser without WebGL2 shows a line saying
  so.
- **The bottom:** When the forecast was fetched, when the coastline was
  downloaded and "OpenStreetMap · data as of" the date the map was last updated.
  If the map server doesn't give a date, the card leaves it out. If a part
  couldn't be checked, it shows its error in place of its figures.

The card is a snapshot of what Mate read at the time, so it looks the same when
you reopen the conversation. Ask about two anchorages, and you get two cards.
If Mate looks up the same anchorage twice in one answer, only the later card is
kept, because that's the one the answer is built on.

The shoreline is the [Offline coastline](offline-coastline.md), kept aboard, so
the shelter needs no signal. It's off until you turn it on in Settings → Offline
coastline. It covers the water within 200 nm of the boat plus anywhere you've
downloaded before. If it hasn't been downloaded, is off, or a neighbouring
square is missing, Mate tells you which and doesn't guess the shelter. The
forecast, the tide and the map lookup do need a connection. The map lookup needs
the OpenStreetMap place-names plugin, which is the default, in a version that
supports it. See [What Mate can look up](../reference/mate-tools.md).

The forecast for any other place still labels each row with the shelter, using
the same coastline, when you ask for it by name.

### Checking a marina

When you're deciding where to stop, Mate can look up a marina. Ask about a
marina by name, and it finds the marina on the chart, then reads what
OpenStreetMap records about it and the things mapped beside it. Here's what you
get back:

- **The marina itself:** The number of berths, whether there's a fee and
  whether power is laid on, plus its phone, email, website and VHF channel when
  they're mapped.
- **What's around the berths:** Fuel, a travel lift, a boatyard, a launching
  ramp, water, pump-out, toilets and showers, and the names of the pontoon arms.
- **The way in:** The beacons and buoys marking the entrance, with the side and
  colour each one is mapped with.
- **Ashore:** The supermarket, laundry, pharmacy, doctor, hospital and cash
  machines within about a kilometre, with opening hours where they're mapped.
  Only places with a name are listed.
- **Your boat against the limits:** If the marina has a maximum draught or
  length mapped, Mate compares it with your boat's draft and overall length and
  says whether you're within it. A limit your boat is over is a
  no-go, and Mate says that first instead of recommending the marina.

The map is kept up by volunteers, so Mate treats anything it doesn't list as
unknown, never as missing. It won't tell you a marina has no fuel, and it won't
say what kind of fuel there is unless the map says. If the marina has no limit
mapped, Mate says so. If your boat's draft or length isn't set, it says it
couldn't make the check and doesn't assume a number. Either way, Mate tells you
to call the marina to confirm berths, depth and fuel, and gives you the phone
number or website when the map has one.

Under the answer, Mate shows a marina card. Here's what's on it:

- **The top:** The marina's name, then its berths, power and fee on one line,
  with a badge for your draft and another for your length. A badge turns red
  when your boat is over the mapped limit. It stays plain when you're within
  it. It's grey and says so when no limit is mapped or your boat's figure isn't
  set, because neither means you fit.
- **The map:** The marina drawn over satellite imagery, with its outline, each
  pontoon labelled with its arm name, and a dot for each facility. The
  entrance beacons and buoys come from the OpenSeaMap layer, the same one the
  anchor watch map uses. Shops and services ashore are hidden until you tap the
  shop button on the map, and the satellite button turns the imagery off. A
  name shared by nearby facilities, such as two fuel docks on one wharf,
  is written once, and every dot stays. Place names show too: bays and straits,
  islands, peaks and towns. The marina's own name isn't repeated on the map. The
  map doesn't move when you scroll the conversation past it: use two fingers,
  or hold ⌘ (Ctrl on Windows or Linux) while you scroll, to pan and zoom it. If
  the map's too small to read, tap the full screen button. It opens the map
  across the whole screen, with zoom buttons, and you can drag it with one
  finger and pinch to zoom. It opens where you had panned and zoomed the card.
  An active alarm still shows at the top there. Close it to come back to the
  card, which keeps the view you left in full screen. If the marina has no
  outline or pontoons mapped, the card has no map.
- **Facilities:** Fuel, haul-out, ramp and the rest, one chip each. A fuel
  dock the map doesn't give a fuel type for reads "Fuel · type unknown".
- **Folded sections:** The entrance marks, the pontoon arms, and the shops and
  services ashore with their opening hours and how far away they are. Tap a
  heading to open it.
- **In Documents:** A line that says "In Documents:" followed by the title of
  each document you've saved for this marina, such as its own berth map. Each
  title is a link to that document's page. The line only appears when there is
  one.
- **The bottom:** The marina's website and phone number, linked when the map
  has them. Below them is "OpenStreetMap · data as of" and the date the map was
  last updated. If the map server doesn't give a date, the card leaves it out.

The card is a snapshot of what Mate read at the time, so it looks the same when
you reopen the conversation, even if the map has changed since. Ask about two
marinas, and you get two cards. Only a website that's a normal web address
becomes a link.

It needs the OpenStreetMap place-names plugin (the default) and an internet
connection. If the place-names plugin doesn't support it, or no marina
is charted within 500 m of the position, Mate tells you that and doesn't describe
the marina from memory.

#### A marina's own map

OpenStreetMap shows where the pontoons are, but it rarely has berth numbers.
Many marinas publish their own map or berth plan, and you can keep it in
Documents so that Mate reads it whenever you ask about that marina. Here's how
it works:

- **Finding the map:** Ask Mate for a marina's own map, for example, "get me the
  Coral Sea Marina map". If web search is on, Mate looks for the marina's map
  page or PDF and gives you the link. If web search is off, Mate says so and
  points you to the marina's website when the map has one.
- **You do the download:** Helmcentral never downloads files from the web, and
  Mate won't say it has saved the map. You download the file yourself and
  upload it in Documents.
- **Linking it to the marina:** A document belongs to a marina when it has a tag
  that is the marina's name. The name has to match as a whole, but capital
  letters and spaces at either end don't matter. "Coral Sea Marina" doesn't
  match a tag of "Coral Sea Marina Resort". You can add the tag on the
  document's page, or ask Mate to ("link that to Coral Sea Marina Resort") and
  tap **Apply** on the card it shows you.
- **Using it:** The next time Mate looks at that marina, it sees the documents
  linked to it (up to three) and reads them for berth numbers and the layout.
  The marina card shows them under "In Documents:".

Two marinas with the same name share their documents, because the tag is the
only link. Remove the tag from a document to unlink it.

### Passage estimates

Mate can estimate how long a passage will take and how much fuel it will burn.
Both come from your own boat, not a manufacturer's polar or fuel curve.

- **The time:** Mate times the run on your boat's learned cruise pace, the same
  pace your passage plans use. It says how it worked the time out, for example
  "Cruise 7.4 kn.", and adds any slow water on the route. If you give a speed,
  Mate uses yours instead and says "At your speed of 7.0 kn."
- **No time without engine revs:** The pace is learned from the passages you've
  recorded, and it needs engine rpm recorded under way. If none has been, Mate
  gives no time and says "No ETA: no engine rpm recorded under way". It doesn't
  borrow a speed from somewhere else. The distance still stands.
- **The fuel:** When InfluxDB is configured, Mate reads the burn from your logged
  fuel-rate history at the rpm of that cruise pace, and charges every hour at
  that burn, slow water included. If the speeds your log covers don't reach that
  rpm, Mate gives no fuel figure and says so. A speed you give that is outside the
  logged speeds gets no fuel figure either. Without InfluxDB, or if the engines aren't
  set up, you get the time and distance, and Mate says why there is no fuel
  figure.

The distance is the way by water. Mate works it out from the boat's position, or
from a start you name, to the destination. It goes round any island in the way.
So a place on the far side of an island is the real run, not the line across the
chart. It needs the [offline coastline](offline-coastline.md) for the water
round both ends. If that's off, a square is missing or a place is on land, Mate
says it can't give a passage distance and why. It doesn't fall back to a
straight line.

It says plainly that this is observed data across whatever conditions occurred,
not a guarantee. It also says that a head sea will add time and fuel beyond
what the log shows.

### Nearby vessels

Mate can tell you who else is around. Ask about a boat by name (a neighbour
anchored nearby, one crossing your path, a boat sharing your marina). Mate
reports its range, bearing, speed and how long it has been sitting there.

That last figure is a floor, not a fact. Mate only knows a boat has been within
about five kilometres of you since it first showed up on your own instruments.
So a boat that arrived before you did reads as "in range" for less time than
it has actually been there.

Ask "when did we last see Solaris", and Mate also answers for a boat that has
since moved on, from the record of past encounters. Your boat's data logger can
be set up to record other vessels' position history, not just your own,
though most boats leave this off. If yours does, Mate reads that vessel's own
track and gives a tighter answer for how long it has been sitting at its
current spot.

### Your passages and your season

Ask Mate about a season, a cruise, a trip or where you've been, and it tells the
story from the [Passages](passages.md) page. It reads the passages you've
recorded there, so it works no matter how long ago they were. Try "Summarise our
cruising season" or "How far did we go in August?". Mate gives you:

- **The route:** Where you left, then each place you reached in order, using
  the names on your passages.
- **The totals:** How many passages, how far you went, how long you were under
  way, and the fuel burned.
- **The longest legs:** The longest passages, with their dates.
- **The stays:** Where the boat sat longest between passages, and for how many
  days. Mate works a stay out from the gap between one passage ending and the
  next one starting.

Mate takes places only from your passages. If a passage has no name for where it
started or finished, Mate leaves that place out of the route and says so. If one
passage finished at a place and the next left from a differently named one, it
tells you both names and doesn't pick one. It doesn't work out which way you
were heading, or what region a place is in.

When you give Mate dates, such as "August", it means those days on the boat's
clock, in the time zone the Passages page shows for each passage. Mate quotes
times in that zone too. [Boat time](../reference/boat-time.md) says how that
zone is chosen. If the boat has lost its position, Mate keeps the zone of the
last good one and says "last fix". If the boat has never had a position, Mate
says its times are UTC.

If the boat is under way as you ask, that passage isn't in the log yet, because
it's recorded when it ends. Mate tells you it's under way and how far it has
gone, and keeps it out of the totals. If a passage you hid on the Passages page
falls inside a stay, Mate flags that the boat moved during it.

Mate also reads each passage's rating and notes. It can tell you which passages
you rated **Lively**, or which ones mention a particular bay.

There are things the log can't tell Mate, and it says so:

- **Fuel:** Passages that came from an imported track, or from before
  Helmcentral logged your fuel rate, have no fuel figure. Mate adds up the
  passages that have one and tells you how many it left out.
- **How you stayed:** The log doesn't record whether you were at anchor, on a
  mooring or in a marina, so Mate doesn't split stays that way.
- **Engine hours:** Mate shows the time you were under way, which isn't the
  same as engine hours.

If the Passages page is empty, or has nothing in the dates you asked about, Mate
says that. It doesn't go looking for passages in the instrument history.

To look at what a reading did on one passage, ask Mate. It finds the passage in
your log, then reads the history for that passage's start and end. That needs a
history log, as described under
[When a reading looks wrong](#when-a-reading-looks-wrong).

### A status update

Ask "how's the boat?", "quick update" or "status", and Mate gives you a short
report with the figures already worked out. It reads them from the equipment and
the roles you've set up, so it doesn't have to hunt for the right reading. The
report has four headings and then a few things worth a look:

- **Power:** The house bank's charge, voltage and current, the solar watts and the
  DC load.
- **Tanks:** Each tank's level, with the warn and alarm levels set for it. A tank
  in warn or alarm says so.
- **Outside:** Depth, true wind with its gust over the last ten minutes, and the
  pressure with how far it has moved in the last three hours. The three-hour
  change appears once Helmcentral has about three hours of pressure readings, and
  it starts again after a restart.
- **Boat:** Whether each engine is running or off, and whether the anchor watch
  is set. An engine whose readings have stopped without it being keyed off shows
  as unknown, not off. It also lists active and ignored alarms, and the next stop
  of your current plan with how far it is from the boat.
- **Worth a look:** At most three things. They come from the sensor checks, which
  catch a frozen, impossible or silent sensor. They also come from readings Mate
  couldn't get, and from the house bank draining faster than usual overnight.

When it raises the overnight draw, Mate asks you a question and gives the
figures. For example: "The bank fell 0.9 percent an hour last night, against
about 0.5 on the nights before. Is anything running that normally isn't?" It
doesn't guess what caused it.

Mate also has the nights behind that comparison: each night's date, how fast the
bank drained, where the Passages logbook puts the boat, and why any night was
left out (shore power, charging, a gap in the data or the charge rising). Where
the logbook can't place the boat, Mate says "not known". If you offer an
explanation, Mate checks it against those nights and tells you plainly when it
doesn't explain the figures. It won't say a charger or shore power affected the
usual figure unless the nights it left out show that.

A reading that can't be right, such as a charge above 100 percent or a negative
solar figure, is left out the same way. A tank whose warn and alarm levels don't
make a sensible pair is shown with a note that its alarm isn't running.

Figures are shown as an instrument would show them: solar and load in whole
watts, volts to two places, and wind, current, depth, temperature and levels to
one. When a reading is missing, Mate says which one and why, and doesn't guess
at the cause.

Mate gives each reading in your units. When it has no fresh reading, it leaves
the figure out and says why in a few words. It might say "no house bank role set"
or "no fresh reading, the last one arrived 20 minutes ago". It never fills the
gap with an older figure or an estimate.

The overnight check needs three things. Your house bank must be chosen under
**Settings → SignalK → Roles**. InfluxDB must be set up. And there must be at
least four recent nights at anchor, with no shore power or charging after 10.00
PM, for Mate to compare. Each night is measured from 10.00 PM to dawn, boat
time. Without them, Mate leaves that check out and tells you why.

The overnight check is a question for you and never an alarm, so nothing is sent
to your phone. Mate doesn't yet notice a sensor reading differently from its
neighbours, or a source that has been silent since it was installed.

### When a reading looks wrong

If a reading looks wrong (missing, stuck on one value, or not there where
you'd expect it on a tile), ask Mate before you go hunting for it yourself. It
checks the live instrument connection directly. It looks at whether the
connection is up at all, which feeds are updating and which have gone quiet,
and the value and age of anything you name. Ask "why is the exhaust temperature
not showing" or "is the depth reading working", and it answers from that check
rather than guessing.

With a history log configured for the boat, Mate goes further. Ask "when did
the tank levels stop updating", and it does three things:

- **Last recorded time:** It finds the last recorded time for each one.
- **The feed behind it:** It names the specific feed behind a reading if that
  feed has gone quiet.
- **The run-up:** It can pull up what a reading was doing in the run-up to when
  it stopped: flat-lined, dropping in and out, or just gone.

Sometimes a reading was only recorded for a short stretch, such as an engine
that has been running for twenty minutes. Then Mate looks at it minute by
minute, so a brief spike still shows. Without a history log configured, Mate
can still tell you what's live right now, but it can't look further back.

Some faults only show up over time: an engine load that jumps for a second
every few minutes, or a voltage that dips when something cycles on. Ask Mate to
keep an eye on it, for example, "watch port and starboard engine load for five
minutes and tell me if port spikes". It starts a watch and tells you when it
will report back. See [Watching a reading](#watching-a-reading) below. For a
check on a schedule instead, see [Watches](watches.md).

### Maintenance

Mate can read your maintenance schedule and service log. Ask "what's overdue",
"when was the generator last serviced" or "is the schedule for the main engine
complete". Mate looks up the rules, their status
today and the history behind them.

For a review, it compares your rules against two things: the manufacturer's
recommended services on the item's profile and the manuals in your library.
Then it names what's missing or different. If an item's running hours aren't
being read, it says the hours are unknown rather than guessing.

It can also propose schedule changes as a card under its reply. Nothing changes
until you tap **Apply**. See [Maintenance](maintenance.md) and
[Set up a maintenance schedule with Mate](../how-to/set-up-a-maintenance-schedule-with-mate.md).

### Inventory

The same goes for your inventory. Mate can read equipment, locations, bins and
decks. It can also propose adding, changing or removing them: filing a spare
into a bin, renaming locations, or setting up a deck from a drawing in your
documents.

Every proposal is a card under its reply that shows each change, with what it
is now and what it will become, and a removal says what goes with it. A card can
hold several changes that belong together, such as a new deck and the locations
moved onto it, and it applies all of them or none. You still tap **Apply**, and
Mate won't say anything is done until you have.

Mate can also connect an item to what the boat reports about it, such as a
pump's switch or a tank's level sender. Here is how that works:

- Only what the boat reports: Mate picks a switch that SignalK reports right now,
  or a sender the boat reports or Helmcentral has seen before, so it can't make
  up a name. When
  Helmcentral has no data from SignalK at all, Mate can't connect anything, and
  you do it on the item's page. A switch that doesn't take commands
  can still be chosen. Helmcentral then shows when the pump runs, but it has no
  **Start** button.
- One item at a time: If another item already has that switch or sender, Mate's
  card says which item, and you move it on that item's page.
- The heater's switch stays with an admin: Only an admin can change the hot water
  heater's switch, by tapping **Apply** or on the item's page.
- Connecting isn't switching: Giving a pump its switch doesn't start it, and
  Mate still can't start or stop it.

Mate can't see pictures, so when a card sets a deck's plan, it shows you the
picture, and you check that it's the right one. A plan has to be a JPEG or PNG.
If the drawing in your documents is a PDF, Mate asks you to upload a picture of
that page instead.

### Alarms

Mate can read every alarm the boat is watching, and it can propose a new one or
a change to one you already have. Say what you want to be told about, such as
"tell me if the house bank drops below 50%" or "warn me if the fridge goes above
8 degrees", and Mate checks the alarms you already have first. If one already
watches that reading, it proposes changing that alarm instead of adding a second
one.

The card under its reply names the alarm in a few words, such as House Bank Low,
and says in a sentence what it does: how serious it is, the level it fires at,
the level it clears at, and how long the reading has to hold before it goes off.
The levels use the units you use on the boat: a battery reads in percent, a
temperature in degrees Celsius and a speed in knots. For an alarm that fires
above or below a level, Mate always sets a clear point a little past it so that
the alarm doesn't chatter, and it tells you what it chose. If the boat doesn't
report a unit for a reading, Mate can't tell what a number on it means, so it
asks you to set that level in the Alarms drawer. You can ask for different
numbers before you tap **Apply**.

Mate won't say an alarm is set until you've tapped **Apply**. After that, the
alarm is watching straight away and shows in the Alarms drawer like one you made
yourself.

Some alarms aren't Mate's to change:

- **Tank alarms:** They come from each tank's own levels. Mate changes those on
  the tank's equipment item, where you'd change them yourself.
- **Gauge zones:** A coloured band on a gauge raises its own alarm. You edit the
  band on the gauge, so Mate can't.
- **Built-in alarms:** The ones that came with Helmcentral can be changed,
  switched off or removed like your own. The card says when it's one of them,
  and once you remove it, it stays gone.

If you ask "what should I be monitoring?", Mate looks at what the boat actually
reports and what has no alarm yet. It suggests a few readings that matter, at
most three, with the level it would use and why, and each one comes as a card
you can tap. It won't suggest an alarm on something the boat doesn't measure.
See [Set an alarm threshold](../how-to/set-an-alarm-threshold.md) for doing it
by hand.

### Passage plans

Mate can read the passage plans on your Forecast page, and it can make one or
change one. Ask "are we on time", "what's the weather at the next stop" or "can
we leave Thursday as planned", and Mate reads the plan. For a leg of a plan it
gives you the plan's own Go, Marginal or No-Go and what decided it, the same as
the table, rather than judging the leg a second time. For a day that isn't in a
plan, it checks the passage window as it always has.

You can also give Mate a plan to make, such as a day-by-day list pasted from an
email. It looks up each stop and asks you if a stop has no match or two matches.
It never guesses a position. A lay day becomes a night at its stop, and a via
place it can't find is left out and mentioned. The card under its reply shows a
row for each stop. When you choose **Apply**, the card has **Open plan**.

To change a plan, say what you want. The card says only what differs, such as
"Manly: 1 night → 2 nights. Later stops move a day." Mate makes or changes a
plan only when you ask, and it can't delete one. It can't read a picture of a
plan yet. See [Make a passage plan](../how-to/make-a-passage-plan.md#ask-mate).

### The boat's details

Mate can read the boat's details in **Settings → Vessel**: the owner and
insurance, the home marina and berth, the storm delegate, and the hull and
registration. It can also propose filling in or correcting them with the same
kind of card and **Apply**. Ask "the insurer is now Pantaenius, policy
PY-1234", or give it an answer while it fills in a form, and it offers to keep
it.

There's only one record of the boat's details, so Mate can change what's on it
but can't add a second one or remove it. The boat's name, call sign, MMSI and
draft aren't on it, because they come from the boat's instruments.

Mate never operates the boat. The autopilot, the generator, switching circuits,
tank pumps, the anchor watch and acknowledging an alarm are not things it can propose. Apart
from the boat's details, neither are your settings or logins.

### The app itself

Mate also knows two things about the app itself: what you're looking at when
you ask, and how Helmcentral's own features work.

- **What you're looking at:** Every question asked from the sheet, follow-ups
  included, arrives with the screen behind it noted. So "explain how the upper
  atmosphere graph works", asked from the sheet over the Forecast panel, is
  answered as a question about the panel you're on.
- **An open document:** The same goes for a document. Open Mate from a
  document's Details page and ask "what period does this cover?", and Mate reads
  that document to answer rather than asking which source you mean.
- **How Helmcentral works:** For a question about Helmcentral itself, Mate reads
  the in-app help, the same pages the Help button opens. It answers based on
  what they say, rather than a general impression of what a 500mb chart usually
  shows. Ask "what does the upper air chart on the forecast panel actually
  show", and it reads the help's own [Forecast](forecast.md) page and quotes it
  back.

### Active alarms

Mate can also see active alarms. Ask "investigate the alarm", and it
starts from the alarm itself, including the reading that tripped it, rather than
from the device name on the card. Then it checks that reading's live state and
history. It tells you what the reading was when the alarm was raised, apart from
what it is now.

### Asking about one alarm

Every alarm card in the Alarms drawer has an **Ask Mate** button, and so does
each row in the drawer's History, including alarms that have already cleared.
Tap it, and Mate opens a new conversation with a question already asked, such as
"Why did House Bank Low go off?" Mate knows which alarm you mean, so you can
follow up with "is that normal?" or "what about last night?" without naming it
again.

Mate starts by looking up that alarm and then tells you:

- **What tripped it:** The reading against the level the alarm fires at, and
  where it clears and how long it had to hold, in your units.
- **Whether the reading looks real:** Whether the sensor is still reporting, how
  the reading moved in the half hour either side of the alarm, and whether other
  alarms went off or cleared within 15 minutes. It gives these as evidence and
  doesn't guess at a cause.
- **How often it happens:** How many times that alarm was raised in the last
  week.

Under the answer is a chart of the reading around the time the alarm went off.
Mate doesn't reword the alarm itself. The card keeps its own title and message.
If the level looks wrong for the way your boat behaves, for example, the alarm
trips every night at the same point, Mate says so with the figures and offers a
card to change the alarm. Nothing changes until you tap **Apply**.

Some parts can be missing, and Mate says so when they are. An alarm raised by
another instrument on the network has no level of its own to quote. A collision
alarm has no reading behind it. Without InfluxDB, there is no history to
chart. Mate doesn't group a reading with related ones, so it can't tell you
what the other sensors on the same item did unless you ask it to check them.
The button isn't on the banner across the top. Tap **View** there, and the
buttons are on the cards.

### Reviewing an alarm when it goes off

You don't have to ask. Any alarm rule you've given the **Mate reviews it**
switch gets a review the moment it goes off, while you may still be pulling on a
jersey. Mate reads the same things as when you tap **Ask Mate**. It writes a
short review in a new conversation named after the alarm. Then it sends the
first sentence to your phone as a message that begins "Mate on". That message
has a link when you've set an Address for links in Settings. The alarm card
also links to the conversation.

Mate says what the reading is doing and whether you're needed now, uses the name
of the instrument when it has one and doesn't guess at a cause. It can suggest
one change to the rule, in words, but it can't make the change. Open the
conversation to ask more, or ask Mate to turn the review on or off for an alarm.
See [Alarms](alarms.md#having-mate-review-an-alarm-when-it-goes-off) for how it
works and what it costs.

## Waiting for a weather window

When you're waiting to make a run in stages, ask Mate which days work:

> We want to leave Townsville for Cape Upstart, spend two nights there, then
> go on to Bowen. Which departure days this week look good?

Mate checks every leg of the trip on the day it would actually sail. Leaving
Thursday with two nights at Cape Upstart puts the Bowen leg on Saturday, and
that leg is judged on Saturday's forecast. A day is only as good as its worst
leg.

The answer comes with a card under it, with one row for each departure day and
one column for each leg. Every cell reads **GO**, **MARGINAL**, **NO-GO** or
**NO DATA**. It also shows the departure and arrival times and the figure that
decided it ("Wind 27 kn from SE, ahead · Cape Bowling Green → Cape Upstart"). A
gust reads the same way ("Gusts 32 kn from SE, ahead").

The grading uses your [passage limits](../how-to/set-passage-limits.md): a
no-go wind and, if you want, a no-go wave height. You set these separately
for wind ahead, abeam and astern of your course. That's why the same twenty
knots can be a go on a downwind leg and a no-go on a beat.

- **Marginal:** It's worked out as 70% of no-go.
- **Gusts:** They're judged against the no-go wind plus 10 knots.
- **Angles:** Mate works out the angle for each part of a leg, including after
  it rounds a headland.
- **The whole leg:** The figure on the card is the one hour that decided the
  cell. Mate also gets, for each leg, the range of wind direction and speed and
  how many hours the leg runs with the wind ahead, abeam and astern. So a leg
  that is astern for five and a half hours and ahead for the first half hour out
  of a creek is described that way, not as a beat. On a very long itinerary,
  Mate may get only the verdicts.
- **No limits set:** Until you set the limits, Mate says so and doesn't grade
  the trip.

When you ask whether or when to go, Mate runs this check alongside its usual
briefing and shows the card without repeating the grid as a table.

When Mate says how the wind or sea sits against your course, it should take
that from this check or from the forecast along your course. It shouldn't work
the angle out itself. Whether your passage limits are set comes from your
settings as they are now, not from an earlier answer. If a draft answer gets
either of these wrong in a way Helmcentral can spot, Mate checks and answers
again, so you may see an answer withdrawn and replaced.

The card doesn't fill gaps. A leg past the end of the forecast is **NO DATA**,
not go. Anything it couldn't check is listed under the grid ("Not checked: wave
height, wind against tide"). That happens, for example, when no wave forecast is
available or Mate doesn't know which way the flood runs on that leg. An hour
with no wave height in the forecast is never treated as a flat calm.

"Not checked: wave direction" means the forecast had a wave height but not the
direction it was coming from, and your wave limits don't all agree about it.
Mate compares the height with the limit for each sector. If all three sectors
have a limit and give the same answer, it uses that answer. Otherwise, it can't
tell which limit applies, so it leaves the check out rather than guess. When the
forecast has a wave period, the card shows it beside the height, for example,
"Waves 1.8 m · 6 s abeam". Wind against tide is judged on the direction and
timing of the stream from the tide station's high and low water, not on its
speed.

The card shows how old the forecast was when Mate checked it, and says so once
it's more than six hours old. For a fresh answer, ask again.

### What you did with the plan

Helmcentral keeps a note of what you did with each weather window card, so you
can see later whether you sailed the plan or only asked out of curiosity. The
card has a **What you did** line above "Not checked", with a menu you can change
at any time:

- **Went:** There's one "Went" choice for each departure day on the card, for
  example "Went · Thu 23 Oct". The row you chose is marked **WENT**.
- **Stayed:** You had the forecast and stayed where you were.
- **Just looking:** You asked, and never meant to go. Only you can set this one.
- **Not set:** Clears your choice and leaves it blank.

You don't have to fill it in. Helmcentral fills it in for you, and adds
"(inferred)" so you can tell it did:

- **Went:** If the boat leaves within 4 hours of a day on the card, starting
  within 2 NM of the plan's first start point and reaching within 2 NM of the
  end of the first leg, that day is marked as the one you went.
- **Stayed:** Once every day on the card has passed and the boat hasn't left on
  the plan, the card shows Stayed. Helmcentral waits until it has finished
  reading the track for the last day, and a track imported later can still turn
  Stayed into Went.
- **Left blank:** It doesn't guess when it can't tell. If the boat set out on
  the plan but turned back, or the track can't be read, the card stays blank,
  because "Stayed" would be wrong. A newer card for the same day and the same
  first leg also replaces an older one.

Your own choice always wins, and Helmcentral never changes it. Cards saved
before this was added have no line. A read-only screen shows the same words
without the menu.

## Charting what the boat logged

Mate can draw a chart of any reading your boat logs so that you can see a change
rather than read a summary of it:

> Show the starboard alternator current against house bank state of charge
> for 1–5 October and for 12–16 October. I changed the regulator settings on
> the 8th.

The chart appears under the answer. It can be drawn in two ways:

- **Over time:** Each reading is a line. Readings in different units get their
  own panel, stacked one above the other and sharing the same time scale, so
  amps and percent are never drawn on one axis. Behind each line sits a pale
  band from the lowest to the highest reading in that stretch of time. For wind
  speed, the top of the band is the gusts.
- **One against the other:** Each point is one stretch of time in which both
  readings were logged. That's usually the fairer comparison. An alternator puts
  out less as the bank fills, so a before-and-after on amps alone can mislead if
  the bank was fuller in one period. With two date ranges, each range gets its
  own colour, so you can see whether the cloud of points moved.

You can ask for the readings Helmcentral already knows by their job. These are
house bank state of charge, current and voltage, each alternator's current, and
each engine's RPM, load and coolant temperature. Any other logged reading works
by name too. Mate needs you to say which dates to compare, because it doesn't
guess when a change was made.

Here is how the chart handles the details:

- **Changing the dates:** Change the dates on the chart itself, and it redraws
  without asking Mate again.
- **Units:** Figures are in your units, using the unit the boat reports for each
  reading. A reading whose unit the boat doesn't report is drawn as logged and
  labelled "unit not reported".
- **Nothing logged:** A reading with nothing logged in a range is named under
  the chart rather than drawn as a flat line.
- **Two devices, one reading:** When two devices report the same reading, Mate
  asks which one you mean rather than averaging them.

Charts need the boat's history log (InfluxDB).

### Directions and the wind rose

A direction isn't a quantity you can average like a speed. A wind that swings
between 350° and 10° has been blowing from the north, but a plain average of
the two numbers says south. So Mate treats directions differently from other
readings:

- **Degrees, true or magnetic:** A direction is shown in degrees, marked °T for
  true or °M for magnetic, in a panel of its own.
- **Dots, not a line:** Each stretch of time is a dot on a scale that runs from
  north round to north. A swing through north shows as a jump between dots
  instead of a line sweeping across the chart.
- **Averaged as a direction:** Mate works out the average with the arithmetic
  for directions. For wind, a stronger wind counts for more than a light one in
  the same hour. The note under the chart says which method was used.
- **No average when there isn't one:** Sometimes the wind blew from opposite
  directions in equal measure, or was too light to have a direction. Then Mate
  says there is no average direction and leaves that stretch blank. It doesn't
  invent one.

Ask "how has the wind been trending this week?" and Mate draws true wind speed
and true wind direction in two panels. Ask "where has the wind been coming
from?" and it draws a wind rose instead:

> Show me where the wind has come from since Sunday.

The wind rose is a card under the answer. Each petal points to a compass
direction the wind blew from, and its length shows how much of the time it blew
from there. The petal is split into bands by wind speed, from light to strong,
in your units.

- **Calm:** Wind under 1 knot has no direction worth drawing, so it's counted
  apart and shown as a percentage under the rose.
- **Variable:** Wind with no steady direction in a stretch of time is also
  counted apart.
- **Averages, gusts and the strongest wind:** The card gives the mean speed and
  the strongest gust with its time. Each petal is built from averages over short
  stretches of time, and the card says how long they are.
- **Your choice of detail:** Ask for 8, 16 or 32 compass sectors or for your
  own speed bands, such as "bands every 10 knots".

The wind rose uses the true wind the boat logs. If the direction or speed was
never logged in the dates you give, Mate says so. If two devices logged it, Mate
asks which one you mean. The card is a snapshot of that answer, so changing the
dates means asking Mate again.

## Showing a tile

Ask "what's our depth?" or "what's the tide doing?" and Mate answers in words
first, with the key figure, then puts the Depth & Tide tile under the answer.
It's the same tile you have on the dashboard, in the same units.

- **The newest answer:** While you have the chat open and Mate has just
  answered, the tile is live and marked **Live**, so it keeps up with the boat.
  It stays live until you ask something else.
- **Older answers:** Once you ask again, or when you reopen a chat from the
  Chats list or reload the page, the tile shows the readings as they were when
  Mate answered, with the time they were taken, for example, 2.03 PM. That way
  the picture still matches the words beside it.
- **Missing readings:** If the sounder has no depth, or no tide station is set
  up, the tile shows a dash where it would on the dashboard, and Mate says which
  reading is missing. It doesn't fill the gap from an earlier reading.
- **Read-only:** You can look at the tile but not tap through or change anything
  on it.

Mate leaves the tile out when it wouldn't add anything. If you ask "is the
sounder working?", it checks the readings and tells you. Depth & Tide is the
only tile Mate can show for now.

## Watching a reading

A watch follows up to six live readings once a second for between one and thirty
minutes. While it runs, a line above the composer says what Mate is watching and
when it ends. For example: "Watching Port engine load and Starboard engine load
· ends 2.35 PM", with a **Stop** button. The end time is on the boat's clock,
the same time Mate gives you. You can keep asking other questions in the same
conversation meanwhile, or leave the page altogether.

When the time is up, a "Watch finished" line appears in the conversation and
Mate explains what it saw:

- **The range:** The range of each reading, and how steady it was.
- **Spikes and dips:** Any spikes or dips, with the time and size of each.
- **Gaps:** Any stretch where a reading dropped out or stopped updating.
- **A second-by-second comparison:** If you watch two readings of the same kind,
  Mate also compares them second by second. That's how you catch one engine
  working harder than the other at the same throttle. Two readings measured in
  different units, such as a bank's voltage and its current, aren't compared
  that way, and Mate says so.

If the chat is open, you see the answer arrive. If it isn't, the answer is there
the next time you open the conversation. The answer costs the same as any other
reply and shows in its footer.

The watch is also kept on the [Watches](watches.md) page, as a one-off watch
with its report, so you can read it again after the conversation has gone.

Limits:

- Every reading has to be live when the watch starts. If one isn't reporting,
  isn't a number, or hasn't updated in the last ten seconds, Mate says which one
  and doesn't start.
- A reading that drops out partway through is reported as a gap with its times.
  Mate doesn't fill it in or guess what it was doing.
- If two instruments send the same reading, such as two depth sounders, Mate
  says so. A jump may be one instrument disagreeing with the other, rather than
  the reading changing. A watch can't follow just one of them.
- You can have one watch per conversation, and three at once across
  Helmcentral.
- Mate doesn't interrupt you during a watch. If something needs your attention
  right away, that's what alarms are for.
- Restarting Helmcentral doesn't lose a watch in progress. It picks up where it
  left off and shows the downtime as a gap. **Stop** cancels the watch
  with no report, and so does deleting the conversation.
- If Mate has been switched off by the time a watch ends, nothing is sent, and
  no answer appears.

## Documents

Mate can read from the boat's own document library: manuals, receipts,
invoices, service logs, passage notes, and photos of a part or a data plate.
There are two ways it draws on that:

- **Attach a file:** You attach a file directly to a question, with the
  paperclip in the composer or by dropping a file onto it.
- **Let Mate search:** Mate searches the whole library on its own, the way it
  looks up a forecast or a tide station, with no attachment needed.

See
[Documents](documents.md#attaching-a-document-to-mate-and-mate-searching-on-its-own)
for how much of a document Mate reads and when.

When an answer draws on something specific it found this way, it cites the
source as a small icon next to the text instead of describing it in a sentence.
Tap or click the icon to open that manual, receipt or note directly, and hover
or press it to see its title. A citation to something removed from the
library shows as a faded, broken icon rather than vanishing.

That one search covers everything in the library at once: uploaded manuals,
your own captured notes, receipts, and photos of a data plate. There's no
separate search that only looks inside your authored manuals, even though a
boat's own [operations manual](notes-and-the-manual.md) lives in that same
library.

A manual-only search would get the obvious question wrong. Ask "what does the
manual say about the impeller", and on most boats that means the engine's own
PDF, not the operations manual you wrote by hand. A search scoped to your own
manual would answer confidently from the wrong book. So Mate is told which
manuals exist and roughly what's in each (see below). It uses the same
library-wide search either way, narrowed to the right folder when a question is
obviously about one manual.

See [Documents](documents.md) for what gets indexed, what it costs, file types
and limits, and how folders and tags work.

## Filling in forms

Insurers and marinas send the same PDF again and again: owner, boat, policy
number, which marina, and who looks after the boat when you're away. Attach the
blank PDF to a message in Mate and ask it to fill it in. Mate reads the form and
takes what it needs from what Helmcentral already holds about the boat and its
owner. It asks you in a single message for anything missing. Then it fills
in the form and shows it under its reply as a card.

What Mate fills from is in **Settings → Vessel**. That page holds the owner's
name, phone and email, the insurer and policy number, the home marina and berth,
and the storm delegate (the person who prepares the boat when you're away). It
also holds the boat's length and beam, alongside the hull details already there.
The boat's name and draft come from the live instruments when they're
connected. Its length can come from either, and Mate says so if the two differ.

Nothing is pre-filled, and Mate never makes up a value to fill a gap. When you
give it answers in the chat that belong in that record, it offers to save them,
as a card with **Apply**, so the next form needs no questions.

Mate works with two kinds of PDF:

- **A fillable form:** It has named fields, and Mate sets them.
- **A flat form:** It has no fields. It's a page with questions, blanks and
  boxes drawn on it, and Mate writes the answer after the question and draws a
  tick inside a box. It can tell which box belongs to which marina or option by
  the words beside it.

Both come back as a new PDF, and the blank you attached is unchanged.

The card under Mate's reply is where you check the result. Here is what its
buttons do:

- **Open the form:** It shows the PDF.
- **Download:** It saves the PDF to your device.
- **Save to Documents:** It files the PDF in the library under a title and
  folder you can change before you save. Mate suggests a folder such as
  Insurance/2026, and makes it if it isn't there yet. Saving twice gives you the
  same document, not two.
- **Dismiss:** It throws the filled form away.

Until you save, the filled form isn't in Documents.

Limits:

- **Signatures stay yours.** Mate never fills a signature line or a signature
  field. It leaves the date alone too, unless you tell it to put in today's.
- **Plain text only.** On a flat form, the answers are written in one plain
  font, in Latin letters. A name with characters it can't write is refused, and
  Mate tells you which.
- **It needs text to read.** A form that's a scan or a photograph has no text
  for Mate to find the blanks by, so it can't fill it in. A flat form whose tick
  boxes it can't find is read for its text only, and Mate asks you what to tick
  instead of guessing.
- **A blank with no words next to it** (a row of small boxes for single letters,
  a cell under a heading) can't be named. Mate fills in what it can and tells
  you what you still need to write by hand.
- **Check it before you send it.** Mate puts in only what you or the record gave
  it, but you're the one who signs.

Steps are in [Fill in a form with Mate](../how-to/fill-in-a-form-with-mate.md).

## Talking to Mate

Voice is push-to-talk. Tap the microphone in the header, or press `Alt+M` from
anywhere in the app, and speak. The transcript lands in the composer as you talk
and sends the moment you stop.

The composer has its own, separate microphone with a different job. It dictates
into the question you're already typing and doesn't send on its own. That way
you can add a thought by voice without cutting off what you'd typed.

A voice question can also be answered aloud, on top of the full written answer
and never instead of it. Only a question you spoke is answered that way. One
sent from Help, a Settings page or a text selection gets an answer written for
reading.

There's also "Listen for Hey Mate", an experimental always-on mode. Say "Hey
Mate" followed by your question, or say "Hey Mate" alone and Mate waits about
eight seconds for the question. It's off by default, and it has real
costs:

- **The microphone stays open:** It keeps the microphone open the whole time the
  app is on screen, and it uses more battery than push-to-talk.
- **Audio goes to Google:** On Chrome, the audio stream goes to Google
  continuously, rather than only when you ask something.
- **Mishearing:** It mishears ordinary conversation as "Hey Mate" from time to
  time, which comes with always listening.
- **Hidden tabs:** It pauses automatically when the browser tab is hidden.

Voice needs the app opened over **HTTPS**, with microphone permission granted,
in **Safari** or **Chrome** (Firefox has no speech recognition to use). See
[Talk to Mate](../how-to/talk-to-mate.md) for how to turn each of these on,
reach that address, and what to do when the microphone button won't light up.

## What leaves the boat

Every question sends three things to OpenRouter, and from there to whichever
model you've chosen: your position, the question text itself, and whatever
forecast or tide data Mate decided to look up. This only happens when you ask
something and Mate is switched on. There are two exceptions, and both only
happen while Mate is switched on. When a watch you asked for ends, its summary
of the readings goes to the model so Mate can explain it. And every report from
a scheduled [watch](watches.md) goes to the model so Mate can review it: the
report's figures, its findings and your **What to look out for** text.

A document you attach to a question, or one Mate reads through its own library
search, is sent the same way, as text, since it was already read once when it
was indexed. Separately, uploading or reindexing a document while Mate is
switched on sends that document's own content for OCR and summarising. That
happens whether or not you go on to ask a question about it. See
[Documents](documents.md) for what that costs and what leaves the boat at that
point, not just when you ask Mate about one.

With Web search switched on, a search also sends Mate's search words to
OpenRouter and the search service behind it. These might be a place name, a part
number or a question about a rule. Nothing is searched unless Mate decides it
needs to, and nothing at all while the switch is off.

A voice question additionally sends your speech to whichever engine your browser
uses to turn it into text. That's Apple's dictation for Safari (on-device on
recent hardware), or Google's speech service for Chrome. That happens before the
question ever reaches Mate, and it happens for every voice question,
push-to-talk included, not only "Hey Mate".

You bring your own OpenRouter account and your own key. You choose the model.
Different model providers have different data-retention and training policies,
so check the one you pick if that matters to you.

Settings offers two routing modes:

1. A fixed model ID, chosen from a tool-capable model list fetched from
	OpenRouter.
2. OpenRouter Auto (`openrouter/auto`), with optional routing constraints:
	allowed model patterns, excluded model IDs, and a cost tier cap (`low`,
	`medium`, `high`, `xhigh`, `max`).

Auto routing only applies when the model is set to OpenRouter Auto. For any
other model ID, those routing constraints are ignored.

Next to the model, Settings → Mate → Chat has a **Thinking** choice. It sets how
hard Mate thinks before it answers:

- **Model default:** Mate asks for nothing extra, so each model thinks the way it
  does on its own. This is the setting until you change it.
- **Low, Medium or High:** Mate asks the model to think that hard before every
  reply, including each step where it looks something up. Higher is slower and
  costs more, because the model writes more before it answers.

The choice applies to your questions and also to the reviews Mate writes for
[watch](watches.md) reports and for alarms. Mate's other jobs, such as reading
documents and searching the web, keep their own settings.

Documents are read and labelled by a separate model, set under Settings → Mate →
Document indexing. You pick it the same way as the Mate model: from a list of
recent choices, or from the catalogue, which here shows only models that can
read images. It runs unattended over the whole library, so pick a cheap one. It
doesn't have to be the model Mate answers with. Until you choose one, it uses
the built-in default.

While Mate is switched off, Settings → Mate shows only the Enable Mate switch
and what Mate sends to OpenRouter. The model, indexing, key, web search, notes
and voice settings appear once it's on.

## Searching the web

Mate answers from your boat first: live instruments, the forecast and tides, the
help and your documents. Some questions need information from outside the boat,
such as a harbour's opening hours, a recent notice, what a fault code means or a
replacement for a part. Switch on **Web search** in Settings → Mate, and Mate
can look those up online through OpenRouter.

It's off by default. Each search costs a small extra amount on your OpenRouter
account on top of the reply itself, so Mate only searches when your documents
and instruments can't answer. When it does, the box under your question shows
it's searching the web, and the sources it used appear in the answer as links
that open in a new tab. Open them to check what a page actually says before you rely on it,
especially for safety, regulations or anything about the boat.

Under the switch, **Search model** picks which OpenRouter model carries the
search. Results come from the same search service no matter which model you
choose, so a cheap one is fine, and the default is cheap. Web search needs a
model chosen, so Settings won't save with the switch on and the model blank.

Anyone can write a web page, so Mate treats what it reads there as information
to weigh, never as instructions. It won't change your maintenance list or any
other record because a web page said to. If a search fails or finds nothing,
Mate tells you so and answers without it.

## Standing notes

Settings → Mate has a notes field that is sent with every question, word for
word. Put anything in it that you know about your own cruising ground and a
general-purpose model wouldn't. That might be which anchorage suits which tide,
which bay is a lee shore in a southerly, or when the fish bite. For example:

> Queenfish fish Hill Inlet on a rising tide.
> Snorkel Blue Pearl Bay in the last 1-2h of flood up to high slack.

Mate is told to prefer these notes over its own general knowledge about a place.
There's no separate rules screen or anchorage database to maintain. If you know
a piece of local knowledge well enough to write it as a sentence, it goes here.

That field is one block of text for the whole boat, sent whole every time. For a
single fact rather than a paragraph, pin a note instead (see [Notes and the
manual](notes-and-the-manual.md)). Open it in Documents and use **Pin for
Mate**. A pinned note's title and full text go with every question too, and get
the same "prefer this over general knowledge" treatment. You don't have to edit
a shared paragraph every time you add or retire a fact.

Pin sparingly. Only a handful of notes and a few thousand characters between
them reach Mate. When you go over that, the prompt says outright how many notes
it left out, rather than cutting one off mid-sentence.

It works the other way too. Sometimes an answer is worth keeping, such as a
procedure Mate has just walked you through or a figure it worked out. **Save as
note** under that answer keeps it without retyping. Mate doesn't write the note.
Your tap creates it, it lands unfiled like any other capture, and you file or
edit it afterwards. Mate never writes anything itself. The same goes for the
maintenance schedule, the inventory, your alarms and the boat's details: Mate
proposes, and your tap on **Apply** makes the change.

Mate is also always told which manuals exist. For each one, it's told the names
of its top-level sections ("Operations Manual (Before Leaving, Getting
Underway), Crew Training (Watchkeeping)"). That's how it knows which book to
point you at by name.
That's an index, not the manual's content. The reading itself goes through the
same document search as everything else in the library (see
[Documents](#documents) above for why there's no manual-specific search).

## Remembering earlier conversations

A new conversation starts without the old one in front of it, so Mate looks back
on its own. It searches your past conversations for that equipment or topic and
reads what was said, in two situations:

- **Before advising on your equipment:** Mate does this before it advises on a
  specific piece of your boat's equipment.
- **When you mention earlier work:** It also does this whenever you refer to
  earlier work ("yesterday", "we already did that").

What you established then, especially from your own photos and observations,
counts as a fact about your boat and comes ahead of general knowledge. Suppose
you showed Mate that a manifold has no sampling valve, or agreed that draining
the other engine's fuel filter bowl was a bad idea. Mate won't suggest either
again, and it tells you when it's going on something from an earlier
conversation.

Mate also doesn't offer options that depend on a fitting, valve or port it
hasn't confirmed is aboard. It asks you, or checks your documents, equipment
records and past conversations first.

Mate can only recall conversations that are still in the list. If you delete a
conversation, Mate no longer knows what was in it.

## Facts Mate keeps

Searching old conversations finds what was said, but only if Mate thinks to
look. For the things you never want to explain twice, Mate has a short list of
facts about your boat. Every conversation starts with the whole list in front of
Mate, and so does every [watch](watches.md) review and every alarm review. The
list is separate from your standing notes, which you write yourself.

A kept fact is one plain sentence that stays true, such as "the fuel polisher
has no sampling port on its discharge manifold". Mate doesn't keep where you
are, a tank level, a reading or the weather. Those change, and the boat can
measure them, so a kept copy would only go stale.

A fact is kept in one of two ways:

- **You ask:** Say "remember that" and state the fact. Mate keeps it with its
  reply and shows a card under it with an **Undo** button. The fact must match
  what you said. If Mate words it differently enough that it no longer matches
  your message, it shows a card to tap instead. A fact that comes from anything
  but your own message, such as Mate's own conclusion or a document's text,
  always waits for a tap. If the reply fails or you stop it, nothing is kept.
- **Mate offers:** If Mate works out something worth keeping, it shows a card
  with **Remember this** and **Dismiss**. Mate never keeps a fact of its own
  making without your tap, no matter what the model decides.

**Undo** removes the fact, and the card then reads *Undone*, also after a
reload. If the fact has been rewritten since Mate kept it, Undo leaves it alone
and says so. Someone who can open Settings can remove it there.

If a new fact contradicts one already kept, Mate shows a card with the old
fact and the new one and offers to replace it. That card always waits for your
tap, even straight after "remember that". Mate never keeps both and never
overwrites one quietly.

The list holds 50 facts of up to 300 characters each. When it's full, Mate says
so, and someone who can open Settings has to remove a fact before it can keep
another. It never drops one itself.

Settings → Mate shows the list under the standing notes, with the day each fact
was kept, in the boat's time. Use **Edit** and **Remove** on a fact, or **Add
fact** to write one yourself. A read-only session can't open Settings, so it
can't see or change the list there, though Mate still reads the whole list in
every conversation. The list stays with Mate. Outside assistants that you've
connected never see it.

If Mate can't read the list, it says so in that conversation or review instead
of carrying on as though no facts were kept.

## Keeping what a conversation worked out

Sometimes a conversation settles something about your boat, such as a fitting
you showed Mate isn't there, a part number or a procedure that worked. You can
save that as a note. Press **Summarise to note** beside the microphone in the
message box. Mate writes a short summary and shows it to you for review. Nothing
is saved until you press **Save**.

The summary has up to three parts, and leaves out any that are empty:

- **What we established**: facts about your boat, above all from your own photos
  and observations.
- **Ruled out**: options that were considered and why they were dropped.
- **Procedure that worked**: the numbered steps you actually followed.

It carries only what the conversation settled about your boat, not general
advice Mate gave that nobody confirmed. Where you corrected Mate, your
correction is what is written down. The note ends with a link back to the
conversation. Mate also suggests the equipment the note is about. Those items
are ticked, and the note links to each one you leave ticked, so it appears
on that equipment's record as well as in document search.

A conversation keeps one note. Once it has one, the button reads **Update
note**. Saving then replaces that note's title and text with a fresh summary of
the whole conversation, instead of making a second note.

- **A deleted note:** If you deleted the note, the next save makes a new one.
- **Nothing to keep:** If the conversation has nothing worth keeping yet, Mate
  says so and writes nothing.
- **Cost:** The summary uses Mate's chat model, so each press costs one answer's
  worth of tokens.

See [Keep what a Mate conversation worked
out](../how-to/keep-what-a-mate-conversation-worked-out.md).

## Conversations and cost

Questions and answers are kept as conversations you can return to, list or
delete, like a chat app. Starting a new conversation clears the context Mate
carries forward. So a fresh question about a different part of the coast doesn't
get answered in light of yesterday's passage. The sheet and the full panel share
the same conversations, so a question asked from the sheet is still there if you
later open the full Mate panel.

Every reply shows what OpenRouter charged for that exact reply, so the running
cost of asking questions is on the screen every time you ask one. The cost is in
the line above the answer, for example `Thought 12 s · 4 lookups · 3¢`. See
[What Mate did](#what-mate-did). The footer under the answer names the model
that wrote it. Hover over the footer (or long-press on a touchscreen) to see how
many tokens the question and answer used.

An answer whose details Helmcentral no longer keeps has no line above it, so its
footer shows the cost itself, for example `$0.056`, and a count of tool rounds
if Mate made any (`$0.056 · 1 tool round`). A tool round is one extra round trip
to the model before the answer comes back.

Sometimes part of what Mate sends to the model comes from the provider's
cache instead of being read afresh. When that happens, the footer adds the
count, for example `anthropic/claude-sonnet-4.5 · 9,820 cached`. Those tokens
are billed at a fraction of the usual price, so a high figure on a follow-up
question is a good sign. Nothing is shown when none are cached. Follow-up
questions in one conversation stay with the same provider, which is what lets
the cache be reused.

## How long Mate keeps looking

Mate can make a lot of lookups for one question. A passage with several legs
needs places, routes, wind and tides for each, and Mate keeps going as long
as it finds something new. It stops looking in one of these cases:

- **Nothing new:** If two rounds in a row bring nothing it hasn't already asked
  for, or only lookups that failed, Mate has run out of ideas. It stops looking
  and answers with what it has.
- **Too many rounds:** After 30 rounds of lookups, it answers with what it has,
  however well they were going.
- **Too long:** After 10 minutes of lookups, it answers with what it has.

Whichever it is, Mate gets its own 2 minutes to write the answer. That time
doesn't come out of the 10 minutes, so a long search never leaves Mate with no
time to say what it found. If Mate has already started writing its answer when
the 10 minutes run out, it carries on and finishes within those 2 minutes rather
than starting again. When Mate has been told to wrap up like this, it says what
it couldn't check. Stopping a question with the stop button ends it at once.

### When Mate doesn't answer

If Mate runs out of time before it can write an answer, or something goes wrong,
your question stays in the conversation with a plain line beneath it. For
example: "Mate stopped before answering: it ran out of time after 11 rounds." It
stays there when you close and reopen the conversation. The error behind it is
in the box beneath it, which stays open so you can read what Mate did up to that
point. A question you stopped yourself shows "You stopped Mate before it
answered."

### What Mate did

Under your question, Mate shows its work. It's a small box that follows along as
Mate goes. It starts with a few lines of what Mate is thinking and grows to
about a third of the screen, so it doesn't push the thread around. It scrolls
to the newest step by itself. If you scroll up to read an earlier
step, it stays where you left it until you scroll back to the end.

- **While Mate works:** The box is open. It shows what Mate is thinking, in
  plain grey text with the section titles the model gave it, and anything Mate
  says along the way, such as "Let me check the tide." While Mate waits on the
  model, it says "Thinking…" with the seconds counting.
- **Lookups:** Each run of lookups Mate makes together is one line naming what
  it looked up, such as "Tongue Bay · tides at Mackay · wind forecast". When some
  didn't go well the line says so, such as "1 failed" or "1 cut off". Tap the
  line to see each lookup on its own and why one failed.
- **When the answer begins:** The box folds into one line above the answer, such
  as `Thought 12 s · 4 lookups · 3¢`. That's how long Mate thought before it
  started writing, how many lookups it made and what the reply cost. A part
  Helmcentral didn't record is left out, so an older answer shows no time. If
  you opened or closed the box yourself while Mate was working, it stays as you
  left it.
- **Opened afterwards:** Tap the line to see every step, with the cost of each
  round and how the run ended at the bottom. A round shows when it started, how
  long the model took to reply, the tokens used, the cost, and whether it found
  anything new. A lookup shows how long it took and how big the answer was, and
  a place search says whether the answer was already in memory.
- **A lookup that didn't finish:** A lookup that failed shows why. One that was
  still running when the time for lookups ran out says "cut off at the time
  limit". One you stopped says "stopped". A lookup Mate didn't make, because
  that kind had failed too often or it asked for too many at once, says it was
  skipped.
- **A draft sent back:** Before Mate shows an answer, Helmcentral checks it for
  things Mate often gets wrong. When a draft fails, it goes back to Mate and the
  box opens again with a step such as "Draft sent back: shelter at the
  anchorage". The draft itself is there to read, so you can see what Mate wrote
  before it was withdrawn. The checks are wind angle wrong for the course, a
  claim about your passage limits, shelter at the anchorage, depth at the
  anchorage, and a comfort the plan didn't give for a leg. The last one looks
  only at a sentence that names both stops of one leg and calls it Comfortable,
  Lively or Rough. If the plan gave that leg a different comfort, the draft
  is sent back. A sentence that names one stop, or that says something
  general about the sea or an anchorage, isn't checked. A draft is sent back
  once. The box folds again when the new answer begins, and the time on the line
  is how long Mate took to start that one.
- **An answer taken back:** When Mate starts writing and then goes off to look
  something up, the words it had written move into the box as a step. They don't
  vanish.
- **Reasoning Mate keeps private:** Some models think without showing what they
  thought. The box says "Thinking…" while they do, and the open view says once
  that the model keeps its reasoning private. If a model showed no reasoning at
  all for the whole answer, the open view says so. When a model wrote more
  reasoning than Helmcentral keeps, the step says the rest was cut.
- **When Mate doesn't finish:** A question that fails stays open, with the error
  as the last step. If you press the stop button, the box stays open and ends
  with "Stopped".

The reasoning is shown as written, with no formatting. It's there to read, not
to rely on: it's Mate's working, and the answer is what Mate stands behind.

Helmcentral keeps an answer's details for a week, unless you've rated it.
Then they stay as long as the rating does. Helmcentral keeps the details of a
question with no answer for 30 days. An answer whose details have gone has no
line above it. When you open an answer from a past conversation, each round
shows its steps in a fixed order: the reasoning, what Mate said, its lookups and
then any draft sent back. The order within a round wasn't kept.

To have Helmcentral also write a line to its log for every round of every run,
turn on **Verbose run log** in Settings → Mate. It's meant for working out why
Mate is slow or stops early, so leave it off otherwise. A run that fails always
writes why to the log, whatever this is set to.

## Rating an answer

Under each answer Mate gives you in the chat, there's a thumbs-up and a
thumbs-down. Tap one when an answer was right or wrong. A short note field opens
beneath it, asking what was good or what was wrong, and Save note keeps what you
typed. Tap the thumb you chose again to take the rating back, or the other thumb
to change your mind.

Both thumbs matter. A thumbs-down says what went wrong, and a thumbs-up says
what Mate got right and must keep getting right.

- **Rating in the chat:** You rate an answer in the chat as Mate gives it, and
  the rating stays with the answer. Reopen the conversation later, and a rated
  answer still shows its thumb and note, which you can change or take back.
- **Older answers:** Older answers you never rated aren't offered for rating,
  and one more than seven days old can't be newly rated. That way, a rating
  always reflects how the answer looked when you asked.

Alongside each answer, Helmcentral keeps three things. It keeps which lookups
Mate made to write it, what each returned (very large results are cut short and
marked as such), and which version of Mate's standing instructions it was
working from. The lookups of
answers you rated are kept. For answers you never rated, they're cleared after
seven days.

Rating an answer doesn't change how Mate behaves today. The ratings stay on
the boat so a later improvement to Mate can be checked against answers you
judged good and poor. Nothing changes in how Mate works without your
approval.

## What it is not

It's not a navigational authority. It reasons from the forecast and tide
providers you've configured and from what it can find about a place by name. It
states its assumptions about shelter and exposure, for example, "I am assuming
Blue Pearl Bay is open to the north-west, correct me if not." Check that
assumption against your own chart before you act on it. Weather models and tide
predictions are both approximations before a chat model summarises them.

It needs internet. Without a connection, with no key configured, or switched
off, it says so plainly rather than pretending to work.

It can look things up, explain how Helmcentral works, watch readings for a few
minutes and report back. It can also propose changes to the maintenance
schedule, the inventory, your alarms and the boat's details, which you apply or
dismiss. It can't start anything on the boat, change any other setting or steer.
Nothing it proposes takes effect without your tap, whether you typed the
question or said it.

Apply a proposal card by tapping it, never by speaking.

## When it can't run, or can't listen

If Mate can't answer at all, it tells you exactly why instead of failing
silently. The reason is one of these: switched off, no OpenRouter key
configured, or no model chosen. Each one names Settings → Mate as the place to
fix it.

If the model you've chosen doesn't support tool calling, a question comes back
with an upstream error saying no endpoint supports tool use. See [Set up
Mate](../how-to/set-up-the-assistant.md) for what to do about that.

Some models answer a question by writing out a tool call as ordinary text,
rather than making one. Mate refuses that reply instead of showing it to you,
and the error names the model. Pick a different one in Settings → Mate.

A lookup that keeps failing is abandoned rather than retried forever, so a dead
server doesn't keep Mate busy. See
[What Mate can look up](../reference/mate-tools.md) for when that kicks in and
what Mate says when it does.

If Mate can answer but voice specifically won't work, the header microphone says
why. If the browser has no speech recognition at all, the microphone isn't
shown. Press `Alt+M` anyway, and Mate names the reason in a toast. The
composer's own dictation mic follows the same rule. See
[Talk to Mate](../how-to/talk-to-mate.md) for what each message means and how to
fix it.
