# Tank pumps

You can start and stop a tank's pump from its row on the Tanks tile, so emptying a waste tank no longer means a trip to the switch panel. Helmcentral stops the pump for you when its time is up, even if you've closed the screen.

- **The power button:** A tank with a pump has a round power button at the end of its row. A tank with two pumps has a line under it for each one, with the pump's name and its own button.
- **Starting:** Hold the button for about a second to start the pump. A short tap does nothing but remind you to hold, so that a stray touch can't start a pump. Helmcentral doesn't ask you to confirm after that, so check first that the seacock is open and that you're allowed to pump out where you are. Helmcentral can't tell either of those.
- **Stopping:** Tap the button once. It's filled in while the pump starts, runs or stops.
- **What it's drawing:** While the pump runs, the row shows its amps and the time left, such as "8.2 A 1:12". They take the place of OK, HIGH or CRIT. If the switch doesn't report current, it says ON and the time left.
- **Other words on the row:** It can say STARTING or STOPPING. STILL ON in red means the pump hasn't stopped as it should.
- **A greyed button:** The pump can't be switched from this screen. Tap it to see why. Either SignalK doesn't accept commands for its switch, or your sign-in can only view.
- **The time limit:** Every pump you start from Helmcentral stops after its own limit. That's 2 minutes unless you change it, and you can set anything from 10 seconds to 10 minutes on the pump's equipment page. Holding the button again doesn't add time.
- **No current:** If the switch is on but the pump draws no current for 8 seconds, Helmcentral switches it off. If the pump never drew any, a line under the row says "Didn't start". The tank may be too low to pump, or something else may be holding the pump off. If it had been pumping and the current stopped, that's a normal finish, so the message is on the pump's page rather than under the row.
- **The pump's own page:** The pump's page in Inventory shows what the pump is doing, **Start** or **Stop**, and its recent runs. **Start** there is a single press. Use the page when the tank isn't on the tile, which happens when its sender stops reporting a level.
- **Started at its own switch:** If somebody starts the pump at its own switch, the row still shows what it's drawing. You can still tap the button to stop it. Helmcentral won't stop that run for you, because it didn't start it, and a line under the row says so.

## When it doesn't stop

Helmcentral counts a pump as stopped only when its switch has read off for 3 seconds. If it still reads on, Helmcentral sends the stop again a few seconds later. If it isn't off 10 seconds after the first stop, two things happen:

- **An alarm is raised:** It's titled "Pump Still On", or "Pump May Still Be On" when Helmcentral can't read the switch. It goes to the notification services you've set up, and the tank's row says STILL ON. Go to the pump's own switch and stop it there.
- **Helmcentral keeps trying:** While the switch reads on, it sends another stop every 30 seconds. The alarm clears once the switch has read off for 3 seconds.

The app itself makes no sound for this alarm. [Set up alarm notifications](../how-to/set-up-alarm-notifications.md) before you rely on it away from the helm.

## If something fails mid-run

- **Helmcentral restarts:** It remembers the run and when it should end. If that time has passed, it stops the pump straight away.
- **A start can't be confirmed:** If SignalK never confirms the start, a line under the row tells you. Helmcentral still sends a stop when the time is up, so a pump that comes on late is switched off then. If you stop it first, the run is over. A pump that comes on after that counts as started at its own switch, so Helmcentral won't stop it for you.
- **Only part of the switch comes on:** This can happen with a pump that runs on two circuits. Helmcentral switches it off again straight away and tells you.
- **The connection to the switch is lost:** A line under the row says "Can't read this pump's switch." Helmcentral still sends the stop when the time is up, and raises the alarm if it can't see the pump go off.
- **Your screen loses its link to Helmcentral:** If the pump wasn't off when the link went, a line under the row says it may still be on. A tap on the button still sends the stop. You can't start a pump until the link is back.
- **You change the pump's switch while it runs:** A run you started in Helmcentral still ends at its old switch. If Helmcentral can't read the old switch any more, it gives up a minute after the stop and tells you to check the pump.
- **Helmcentral, SignalK or the network stays down:** Nothing in Helmcentral can stop the pump. If whatever connects your switches to SignalK has a maximum on-time of its own, set it a little longer than the limit here.

## Recent runs

Helmcentral keeps every run, and the pump's page in Inventory shows the latest 20. Each one has the time, how long it ran, the tank's level before and after, whether it was started in Helmcentral or at its own switch, and why it ended. The level after is read 20 seconds after the pump stops, because tank senders lag. It stays blank if a pump on that tank starts again before then. A run started at its own switch is listed only if Helmcentral saw it come on and, where the switch reports its current, the pump drew some.

## Where it stops

- **Switches that don't report current:** The row shows ON instead of amps, and Helmcentral can't tell whether the pump is moving anything. The time limit still applies.
- **Wall displays:** A wall display shows the amps and the time left, but you can't press the power mark.
- **View-only sign-ins:** You see the state and the runs, but the power button is greyed and there's no **Start** or **Stop**.
- **Floorplan tile:** There you tap the tank's reading to open the pump's controls, with **Start** and **Stop**. See [The dashboard](dashboard.md#floorplan).
- **Mate:** Mate never operates the boat, so it can't start or stop a pump or change its limit.

To set one up, see [Set up a tank pump](../how-to/set-up-a-tank-pump.md).
