# Set an alarm threshold

[Alarms](../features/alarms.md) covers what a rule is, how severities work, and
what dwell and deadband do. These are the steps for creating one, either
directly or from a gauge.

## From the Alarms drawer

1. Open the Alarms drawer.
2. Choose **Add Rule**.
3. Set **Label** to what you want the alarm to say, for example
   `House bank low`.
4. Under **Watches**, choose what the alarm is about. Pick a piece of
   equipment, such as `Fuel starboard`, and the alarm stays with that tank even
   if you later swap which SignalK source it uses. Pick a role, such as
   `House bank`, and the alarm follows whichever battery you chose for that role.
   Pick **Vessel** for readings no piece of equipment owns, like depth or wind.
   Then set **Reading** to what you want to watch on it. For equipment and
   roles that's the end of the SignalK path, for example `currentLevel` for a
   tank. For the vessel it's the whole path, for example
   `environment.depth.belowTransducer`. If Helmcentral can't work out a path,
   because the equipment has no SignalK source or the role isn't chosen yet, the
   form says the alarm watches nothing, and so does the rules list.
5. Set **Condition** and **Threshold**. When the reading publishes a unit, the
   drawer shows the converted value under the threshold field as you type. You
   can check that it reads what you expect before saving. Helmcentral
   remembers the last unit each reading declared, so this works even when the
   instrument is switched off. A reading that has never declared a unit is shown
   as it arrives.
6. Set **Severity**. Every severity except Healthy also raises an alarm through
   your configured transports once the rule fires.
7. If the defaults don't suit this reading, open **Advanced**. There you can set
   **Deadband**, which is how far back past the threshold the reading has to fall
   before the alarm clears. You can also set **Must hold for** (the dwell, in
   seconds) and **Escalate after** (0 to never escalate).
8. Leave **Enabled** checked, then choose **Create Rule**.

Alarms you made before alarms followed equipment are marked **Choose its item**
in the rules list. They keep working on the path they had. Open one and pick the
equipment it's about when you want it to follow that equipment. If a piece of
equipment now owns the path, Helmcentral won't let you save the alarm on
**Vessel** until you choose that equipment.

When you add a piece of equipment, it takes over the vessel's alarms on its
SignalK source. When you remove it, or change it to a different kind of source,
those alarms go back to the vessel. If you remove equipment that has no source
left, for example the tank that gave its source away, its alarms are deleted, and
the list of what depends on it names them first.

To change a rule later, choose it from the rules list to reopen the same form.
To remove one, choose **Delete**. It asks you to confirm, naming the rule and
saying whether it's currently firing.

## By asking Mate

You can also describe the alarm in a sentence and let Mate fill in the form.

1. Open Mate and say what you want to hear about, for example "alarm when the
   house bank drops below 50%".
2. Read the card under its reply. It names the alarm, says how serious it is,
   the level it fires at, the level it clears at and how long the reading has
   to hold, all in your units.
3. Ask for different numbers if they're not right, then tap **Apply**.

Nothing is set until you tap **Apply**. Afterwards the alarm is in the rules
list like any other, and you can change it there. Mate can't change an alarm
that comes from a tank's levels or a gauge zone. It points you to the place that
does, which is the next section for a gauge and the tank's equipment item for a
tank.

## From a gauge

Any gauge with a scale can raise its own alarm, so you don't have to write a
rule by hand. Colouring part of the dial is the same action.

1. Turn on **Layout** mode.
2. On the gauge's tile, choose the **Configure** control, the sliders icon in the
   tile header.
3. Under **Zones**, choose **Add zone**.
4. Set the zone's direction (**Below** or **Above**), its threshold, and its
   severity. **Healthy (no alarm)** colours the band without raising anything.
   Every other severity also raises an alarm at that threshold.
5. Save the tile.

A rule made this way appears in the Alarms drawer's rules list, marked as coming
from a gauge. You edit it on the gauge, not in the list. Removing the zone
removes the rule.

If you picked the gauge's path yourself and an equipment item holds that
reading's source, the alarm card names the item. A gauge on a fuel tank's level
names the tank, for example. If you later give that source to another item, the
alarm follows it. A path no item holds gives an alarm with no item named.

On a tile that shows a piece of equipment, such as an engine cluster, the zones
belong to the equipment's profile. The form shows the profile's zones and says
what else the change applies to. Saving the tile saves the profile, and every
other tile and alarm using that profile follows.
