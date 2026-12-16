# Tank pumps

You can start and stop a tank's pump from its row on the Tanks tile, so emptying a waste tank no longer means a trip to the switch panel. Helmcentral stops the pump for you when its time is up, even if you've closed the screen.

- **The tank row:** While the pump is on and drawing current, the tank's row says PUMPING in place of OK, HIGH or CRIT. Tap the row to open the pump's panel. It shows the tank's level, what the pump is doing, **Start** or **Stop**, and the recent runs. A tank with two pumps shows both in the same panel.
- **Starting:** The pump starts as soon as you press **Start**. Helmcentral doesn't ask you to confirm, so check first that the seacock is open and that you're allowed to pump out where you are. Helmcentral can't tell either of those.
- **The time limit:** Every pump you start from Helmcentral stops after its own limit. That's 2 minutes unless you change it, and you can set anything from 10 seconds to 10 minutes on the pump's equipment page. The panel counts down to it. Pressing **Start** again doesn't add time.
- **No current:** If the switch is on but the pump draws no current for 8 seconds, Helmcentral switches it off. If the pump never drew any, the panel says "Didn't start". The tank may be too low to pump, or something else may be holding the pump off. If it had been pumping and the current stopped, the panel says so.
- **The pump's own page:** The same panel is on the pump's page in Inventory. Use it when the tank isn't on the tile, which happens when its sender stops reporting a level.
- **Started at its own switch:** If somebody starts the pump at its own switch, the tile still says PUMPING and you can still press **Stop**. Helmcentral won't stop that run for you, because it didn't start it.

## When it doesn't stop

Helmcentral counts a pump as stopped only when its switch has read off for 3 seconds. If it still reads on, Helmcentral sends the stop again a few seconds later. If it isn't off 10 seconds after the first stop, two things happen:

- **An alarm is raised:** It's titled "Pump Still On", or "Pump May Still Be On" when Helmcentral can't read the switch. It goes to the notification services you've set up, and the tank's row says STILL ON. Go to the pump's own switch and stop it there.
- **Helmcentral keeps trying:** While the switch reads on, it sends another stop every 30 seconds. The alarm clears once the switch has read off for 3 seconds.

The app itself makes no sound for this alarm. [Set up alarm notifications](../how-to/set-up-alarm-notifications.md) before you rely on it away from the helm.

## If something fails mid-run

- **Helmcentral restarts:** It remembers the run and when it should end. If that time has passed, it stops the pump straight away.
- **A start can't be confirmed:** If SignalK never confirms the start, the panel tells you. Helmcentral still sends a stop when the time is up, so a pump that comes on late is switched off then. If you press **Stop** first, the run is over. A pump that comes on after that counts as started at its own switch, so Helmcentral won't stop it for you.
- **Only part of the switch comes on:** This can happen with a pump that runs on two circuits. Helmcentral switches it off again straight away and the panel tells you.
- **The connection to the switch is lost:** The panel says "Can't read this pump's switch." Helmcentral still sends the stop when the time is up, and raises the alarm if it can't see the pump go off.
- **You change the pump's switch while it runs:** A run you started in Helmcentral still ends at its old switch. If Helmcentral can't read the old switch any more, it gives up a minute after the stop and tells you to check the pump.
- **Helmcentral, SignalK or the network stays down:** Nothing in Helmcentral can stop the pump. If whatever connects your switches to SignalK has a maximum on-time of its own, set it a little longer than the limit here.

## Recent runs

Helmcentral keeps every run, and the panel shows the latest 20. Each one has the time, how long it ran, the tank's level before and after, whether it was started in Helmcentral or at its own switch, and why it ended. The level after is read 20 seconds after the pump stops, because tank senders lag. It stays blank if a pump on that tank starts again before then. A run started at its own switch is listed only if Helmcentral saw it come on and, where the switch reports its current, the pump drew some.

## Where it stops

- **Switches that don't report current:** The tile can't say PUMPING for them, and Helmcentral can't tell whether the pump is moving anything. The panel says the switch is on and the time limit still applies.
- **Wall displays:** A wall display shows PUMPING but has no buttons.
- **View-only sign-ins:** You see the state and the runs, without **Start** or **Stop**.
- **Mate:** Mate never operates the boat, so it can't start or stop a pump or change its limit.

To set one up, see [Set up a tank pump](../how-to/set-up-a-tank-pump.md).
