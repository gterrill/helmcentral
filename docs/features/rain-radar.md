# Rain radar

The **Rain Radar** tile tells you whether rain is coming, when it will reach
the boat and how hard it will fall. It shows you the radar picture behind that
answer too.

- **The answer comes first:** The line at the top says it in words, such as
  "Rain from 2.25 PM", with "Light, from the SW at 18 kt" under it. The
  Current Conditions tile shows the same words, because both tiles read one
  answer.
- **The boat is in the middle:** Rings show the distance in nautical miles, so
  that you can see how far off a shower is and which side it's on. North is up.
- **Only the rain is in colour:** There are four strengths, from light to very
  heavy. Land, coast and town names stay grey behind it.
- **It keeps up as you move:** When you're under way, the arrival time takes in
  the boat's own speed and course as well as the rain's.

## Reading the scope

- **The line out from the boat:** It points at the rain that's on its way, with
  a mark every ten minutes. Rain sitting on the 20-minute mark should reach you
  in about 20 minutes.
- **Zoom:** Tap **+** and **−** to go between 10, 20, 40 and 60 nm. Each screen
  remembers its own zoom, so the wall display and your phone can be different.
  Far from the equator the radar picture covers less distance, so the 60 nm
  step isn't offered there. Zoomed in to 10 nm the rain looks soft, because the
  radar has no more detail than that.
- **Play:** Tap **Play** to run through the last two hours and on to what's
  expected next. The expected part is drawn fainter. You can also drag along
  the bar to any picture. If you leave it on an old one, it goes back to now
  after 30 seconds.
- **The bar:** Each step shows how hard it was raining at the spot where the
  boat is now.
- **No radar:** Shaded water is out of reach of any weather radar, which is
  normal well offshore. The tile never shows it as dry.

## Where the answer comes from

The tile uses the best source for each question, and never averages them:

- **Is it raining now:** The radar decides. If it shows rain over the boat, the
  tile says so even when the forecast is dry.
- **When it starts or stops in the next hour:** Some weather providers have a
  true minute-by-minute rain forecast. Apple WeatherKit has one for Australia.
  If yours covers where you are, the tile uses it.
- **The same, without one:** Helmcentral works out how the rain is moving from
  the last few pictures. It looks no more than 30 minutes past the newest
  picture, which is usually 5 to 15 minutes old.
- **Anything later:** The hourly forecast, given as a chance: "60% chance from
  3 PM". It's mentioned from 40 percent up.

A dry radar doesn't cancel a forecast of rain. Showers can form right overhead,
and radar can miss drizzle. If the forecast gives 40 percent or more for right
now, the tile says so and doesn't call it clear.

## When it won't give you a time

Before it gives a time, Helmcentral checks that the same method would have got
the last half hour right. If it wouldn't have, you'll see one of these:

- **"Not moving steadily":** Scattered showers that grow and fade where they
  are can't be timed. The tile still shows how far off the nearest one is.
- **"No boat speed or course, so no arrival time":** It can't tell how you're
  moving relative to the rain.
- **"Radar covers only part of this area":** You're near the edge of what radar
  can see, so rain could come from a side it can't.

If the forecast gives a chance of rain later on, it comes after those words, as
in "Not moving steadily, 60% chance from 3 PM". The shower you can see may
still reach you before then.

Treat a time as a guide to when to close the hatches. It won't warn you of a
squall that hasn't formed yet.

## When the picture is missing or old

- **An old picture:** Once the newest one is more than 25 minutes old, the
  answer changes over to the forecast. The picture stays up with its age.
- **No internet:** The tile says that radar pictures can't be reached and the
  answer comes from the forecast. Pictures aren't kept when Helmcentral
  restarts.
- **An old forecast:** If Helmcentral can't update the forecast and the one it
  has is more than 6 hours old, it stops using it. With no radar to go on, the
  tile says "Rain forecast unavailable" and how old the forecast is.
- **No forecast but a good radar picture:** The radar can still say it's clear
  for a short while. The tile then says "no forecast after that", as in "Clear
  until 2.40 PM, no forecast after that", so don't take it to mean it stays dry.
- **No coastline:** The coast comes from the
  [offline coastline](offline-coastline.md). If it's off, or the area isn't
  downloaded, the tile says so and shows the rain without it.

The pictures come from [RainViewer](https://www.rainviewer.com/), which is free
for personal use and needs no account. Helmcentral asks for them only while a
screen is showing Rain Radar or Current Conditions. To get the right pictures
it sends RainViewer the boat's position to about a kilometre.
