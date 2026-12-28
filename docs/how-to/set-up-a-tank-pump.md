# Set up a tank pump

Once a pump is set up, you can start and stop it from its tank's row on the Tanks tile. [Tank pumps](../features/tank-pumps.md) explains how the time limit and the alarm work.

You need two things first:

- **The tank is an equipment item.** If it's on the Tanks tile, it is.
- **SignalK accepts commands for the pump's switch.** If it doesn't, you can still set the pump up and see when it's running, but its power button is greyed.

Then make the pump:

1. Open **Inventory → Equipment** and add an item. Give it the name you use aboard, such as "Port macerator".
2. Set **Kind** to **Pump**.
3. Under **SignalK sources**, open **Add a source**, choose **Switch**, and pick the pump's switch.
4. In the Organisation section, set **Part of** to the tank it empties.
5. Set **Stop after** to the longest the pump should ever run, in seconds, from 10 to 600. Leave it empty for 120.
6. Press **Save**.

You can also ask Mate, for example "set up the port macerator as a pump for the
port black water tank". Its card makes the pump, connects its switch and sets
**Part of**. Check the switch on the card before you tap **Apply**. Mate can't
set **Stop after**, so the pump stops after 120 seconds until you change that on
its page.

The tank's row on the Tanks tile now has a power button. Stand where you can hear the pump and reach its own switch for the first run. Hold the button until the pump starts, then tap it once, and check that the pump really starts and stops.

If one pump is wired to two switches, join them into one switch where your switches connect to SignalK, then pick that one here. Two separate pumps on the same tank are two items, each with its own switch.

The switch that starts your generator can't be used for a pump, and neither can the hot water heater's.
