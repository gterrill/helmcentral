# Helmcentral documentation

Press the `?` button in the header to open help for the screen you're on. The
**Help** item in the sidebar brings you back to this contents page. Help works
without an internet connection. A few links lead to engineering notes or
source code on GitHub, and those do need one.

## Features

What each feature does and where it stops. Start here to decide whether
Helmcentral suits your boat.

- [The dashboard](features/dashboard.md): the pages of instrument tiles, gauges
  and embeds you set up at the helm.
- [Forecast](features/forecast.md): weather, wind, waves and tide, plus the
  heavy-weather warning signs the wave graph watches for.
- [Wind changes](features/wind-changes.md): how the forecast marks a turn in the
  wind, and when the mark turns amber.
- [Engine Cluster](features/engine-cluster.md): one engine's dial and readouts,
  with fuel and electrical figures along the bottom.
- [Anchor watch](features/anchor-watch.md): watching the anchor, and the rode
  planner for working out how much to let out.
- [Alarms](features/alarms.md): alarm rules, how alerts reach you, and why they
  behave the way they do.
- [Rain radar](features/rain-radar.md): whether rain is coming, when it reaches the
  boat and how hard it will fall.
- [Security alarm](features/security-alarm.md): an alert on your phone when one
  of the boat's cameras sees a person, turned on and off in Helmcentral.
- [Passages](features/passages.md): the logbook of every leg the boat has run.
  Replay any of them on the chart and see cruise totals for nights, fuel, wind,
  generator, battery and water.
- [Inbox](features/inbox.md): share photos and PDFs from your phone, throw out
  the duplicates and blurred shots, then put the rest on a passage or into
  Documents.
- [Watches](features/watches.md): regular checks of the boat on a schedule, each
  with a report, findings from rules you can read, and Mate's review.
- [Anomaly detection](features/anomaly-detection.md): catches frozen or
  impossible sensor readings, charging into a full house bank, and engines
  drifting apart from each other.
- [Mate](features/assistant.md): a chat assistant that answers passage-planning
  questions from the boat's own live data. Ask it from any page, by typing or
  by voice.
- [Place names and nearby places](features/place-names.md): naming the bay,
  marina or island you're in, the Nearby map, and Mate's place lookups. It also
  explains why an Overpass server aboard makes them faster and keeps them
  working offline.
- [Offline coastline](features/offline-coastline.md): charted coastline and
  reefs for the waters around the boat, stored aboard. Mate uses it to judge
  anchorage shelter without an internet connection.
- [Hot water](features/hot-water.md): the hot water heater runs on shore power
  and spare charge, with a morning run, a floor that protects the house bank,
  and 1 h, 2 h, Off and Auto buttons on its tile.
- [Tank pumps](features/tank-pumps.md): start and stop a tank's pump from its
  row on the Tanks tile, with a time limit and an alarm if it doesn't stop.
- [Documents](features/documents.md): a searchable library for manuals,
  receipts and logs. Once Mate reads a scan or a photo, it adds the text, a
  summary and tags. There's no Documents tile for the dashboard yet.
- [Notes and the manual](features/notes-and-the-manual.md): write down what you
  know about the boat in one step, then gather it into an operations manual the
  crew and the next owner can follow.
- [Jobs](features/jobs.md): what needs doing on the boat, the problems you
  haven't fixed yet together with the services that are overdue or due soon.
- [Inventory](features/inventory-tracking.md): the equipment register, with one
  record per system aboard, its documents, where it's stowed, and the profile
  it follows.
- [Maintenance](features/maintenance.md): jobs that fall due on running hours,
  on the calendar, or both, the service log you sign them off in, and the
  Service schedule that lists them all.
- [Outside assistants](features/outside-assistants.md): let Claude or ChatGPT
  read the boat's status, alarms and logs. It can only read, and only on your
  network or through one Tailscale Funnel address.
- [Import](features/import.md): bring equipment, spares, the service log, notes
  and documents across from YachtWave.

## How-to guides

Step-by-step instructions for specific jobs.

- [Installing Helmcentral](how-to/install.md): with Docker or by hand.
- [Upgrading across a breaking release](how-to/upgrading.md)
- [Make a passage plan](how-to/make-a-passage-plan.md): lay out a run stop by
  stop and see the weather for every day.
- [Set an anchor watch](how-to/set-an-anchor-watch.md): drop the watch, move
  the anchor or radius, and raise it.
- [Set an alarm threshold](how-to/set-an-alarm-threshold.md): create an alarm
  rule directly or from a gauge.
- [Set up a tank pump](how-to/set-up-a-tank-pump.md): give a tank's pump its
  switch and its time limit, so you can run it from the Tanks tile.
- [Change a tank's alarm levels](how-to/change-tank-alarm-levels.md): when a
  tank turns amber or red and raises an alarm, for a kind of tank or for one
  tank.
- [Set up alarm notifications](how-to/set-up-alarm-notifications.md): turn on
  a way for alarms to reach you, and check it works.
- [Run your own ntfy server](how-to/run-your-own-ntfy-server.md): a private
  server for alarm alerts on the computer Helmcentral runs on, so strangers
  can't read them and security pictures come through.
- [Set up the security alarm](how-to/set-up-the-security-alarm.md): connect the
  camera recorder, set the PIN and try it.
- [Create a dashboard page](how-to/create-a-dashboard-page.md)
- [Reorder dashboard pages](how-to/reorder-dashboard-pages.md)
- [Pin an indicator ribbon](how-to/pin-an-indicator-ribbon.md)
- [Set up a wall display](how-to/set-up-a-wall-display.md)
- [Add a Nearby map](how-to/add-a-nearby-map.md)
- [Build a floorplan package](how-to/build-a-floorplan-package.md): the
  pictures and the text file the Floorplan tile takes.
- [Put readings on a floorplan](how-to/put-readings-on-a-floorplan.md): upload
  the picture and pin your readings on it.
- [Reach embed tiles away from the boat](how-to/reach-embed-tiles-away-from-the-boat.md):
  give a camera or Grafana page an address that works aboard and over Tailscale.
- [Connect an outside assistant](how-to/connect-an-outside-assistant.md): make a
  token and add the boat to Claude Code or Claude Desktop.
- [Give outside assistants a public address](how-to/give-outside-assistants-a-public-address.md):
  use Tailscale Funnel to pass on the outside assistant and its sign-in notes,
  and nothing else.
- [Connect Claude on your phone or the web](how-to/connect-claude-on-the-phone-or-web.md):
  make a token and add the boat as a connector in Claude.
- [Connect ChatGPT](how-to/connect-chatgpt.md): make a token, add the boat as
  an app in ChatGPT, and sign in by pasting the token.
- [Set up Mate](how-to/set-up-the-assistant.md)
- [Talk to Mate](how-to/talk-to-mate.md)
- [Keep what a Mate conversation worked out](how-to/keep-what-a-mate-conversation-worked-out.md)
- [Fill in a form with Mate](how-to/fill-in-a-form-with-mate.md): insurer and
  marina paperwork, filled in from details the boat already holds.
- [Start a ship's manual](how-to/start-a-ships-manual.md): what belongs in one,
  and what the builder's handbook already covers.
- [Write the boat's manual](how-to/write-the-boats-manual.md): capturing,
  filing, ordering and illustrating each section.
- [Stop showing a network alarm](how-to/stop-showing-a-network-alarm.md): hiding
  one you don't need, and bringing it back.
- [Set battery state-of-charge bands](how-to/set-battery-state-of-charge-bands.md)
- [Set passage limits](how-to/set-passage-limits.md)
- [Turn on the offline coastline](how-to/turn-on-the-offline-coastline.md):
  filling it, keeping it current and clearing it.
- [Run your own Overpass server](how-to/run-your-own-overpass-server.md): a
  place-names server aboard that answers quickly and works offline.
- [Keep a longer history in InfluxDB](how-to/keep-longer-history-in-influxdb.md):
  full readings for 90 days, and one-minute averages for two years.
- [Manage the places you've given Mate](how-to/manage-saved-places.md): saving,
  moving, renaming and deleting a named position.
- [Choose which GPS SignalK uses when you have several](how-to/choose-a-gps-when-you-have-several.md):
  ranking the receivers so the position doesn't hop between them.
- [Set up your vessel](how-to/set-up-your-vessel.md): choose which engines and
  house bank anomaly detection watches, and enter owner and insurance details.
- [Show equipment on a tile](how-to/show-equipment-on-a-tile.md)
- [Duplicate a gauge group onto another instance](how-to/duplicate-a-gauge-group.md)
- [Tag bins and equipment](how-to/tag-bins-and-equipment.md): writing an NFC
  tag, using it, and the iPhone Copy route.
- [Photograph your gear](how-to/photograph-your-gear.md): from an item's
  editor, or on the spot while adding it from a bin.
- [Share photos from an Android phone](how-to/share-photos-from-an-android-phone.md):
  install Helmcentral as an app, then use the phone's share sheet.
- [Draw your deck plans](how-to/draw-deck-plans.md): add a picture of each
  deck, outline locations on it and pin bins.
- [Run a stocktake](how-to/run-a-stocktake.md): scan a bin and its contents to
  confirm what's aboard.
- [Set up a maintenance schedule](how-to/set-up-a-maintenance-schedule.md):
  follow a profile's service intervals, change them for one item, or add rules
  by hand.
- [Set up a maintenance schedule with Mate](how-to/set-up-a-maintenance-schedule-with-mate.md):
  ask Mate for a schedule and apply what it suggests.
- [Log a service](how-to/log-a-service.md): complete a scheduled job, or record
  a repair or improvement.
- [Keep track of an open job](how-to/keep-track-of-an-open-job.md): write down
  a problem you haven't fixed yet on the Jobs page, then mark it done or drop
  it.
- [Import GPX tracks](how-to/import-gpx-tracks.md): add trips Helmcentral
  didn't record.
- [Edit a passage](how-to/edit-passages.md): split, trim, merge and hide
  passages, and file them into cruises.
- [Film a passage replay](how-to/film-a-passage-replay.md): direct the replay
  camera with shots, and pin notes and photos along the way with signs.
- [Share a passage on your blog](how-to/share-a-passage-on-your-blog.md): copy
  an animated map into a Ghost post and save still images.
- [Import from YachtWave](how-to/import-from-yachtwave.md): each page of the
  import wizard in turn.
- [Development](developers/development.md): for working on Helmcentral itself,
  running it locally, testing and building releases.

## Reference

Details to look up: settings, file formats and where things are stored.

- [Configuration](reference/configuration.md): every environment variable,
  where data is kept, and what happens at startup.
- [Boat time](reference/boat-time.md): how the boat's clock is chosen from its
  position, what happens without a fix, and where the zone data comes from.
- [Tiles](reference/tiles.md): the built-in tiles, their fields, and how every
  tile shows stale data and alert colours.
- [Alarm rules](reference/alarm-rules.md): the built-in alarm rules and the
  extra values a rule or gauge can watch.
- [What Mate can look up](reference/mate-tools.md): each lookup Mate can make
  and the provider it draws on.
- [Webhook payloads](reference/webhook-payloads.md): the JSON an alarm or a
  watch report posts to a webhook, and how to tell them apart.
- [Equipment profiles](reference/equipment-profiles.md): the profile file
  format for engines, alternators and generators.
- [Provider plugins](reference/plugins.md): how plugins are kept apart from
  the rest of Helmcentral, and what each kind has to provide.
- [YachtWave import fields](reference/yachtwave-import.md): where each part of
  a YachtWave export ends up.
- [POI categories](reference/poi-categories.md): the eleven points-of-interest
  categories and what each provider covers.
- [Hierarchy of sensor needs](reference/sensor-needs.md): which tiles and
  features each sensor on the boat opens up, from none at all to engines,
  tanks and a long history.
- [Frequently asked questions](reference/faq.md): what Helmcentral needs,
  what it costs, where it works, where its forecasts come from, using it
  ashore, and keeping it secure.

## Engineering notes

The [design decisions](adr/) behind Helmcentral are kept separately for anyone
working on the code. You won't need them to use the app.
