# Set battery state-of-charge bands

The Battery & Power tile takes its state-of-charge colour and its "To 20%" line
from your own alarm rules, not from a built-in threshold. Until you create a
rule, the tile's state-of-charge number stays plain amber at any level. The line
beside it only ever reads "To full" or "To empty".

The bands follow the house bank you chose in **Settings → SignalK → Roles**.
Choose the bank there first. With no house bank chosen, the tile has no bands
and no dawn figure, and a rule isn't matched to anything.

This sets up a warn band at 20% and an alarm band at 10% on the house bank.
Adjust the numbers to suit your own bank.

1. Open the Alarms drawer.
2. Choose **Add Rule**.
3. Set **Watches** to **House bank** and **Reading** to
   `capacity.stateOfCharge`. The rule then watches the bank you chose in
   **Settings → SignalK → Roles**, and it moves with it if you change the bank.
   (You can instead pick the battery itself under **Watches**. A rule on any
   other battery doesn't colour the tile.)
4. Set **Condition** to `below`.
5. Set **Threshold** to `0.2`.
6. Set **Severity** to `warn`.
7. Leave **Enabled** checked, then choose **Create Rule**.
8. Repeat for a second rule on the same path: **Condition** `below`,
   **Threshold** `0.1`, **Severity** `alarm`.

SignalK publishes state of charge as a ratio, not a percentage, so `0.2` is 20%.
Typing `20` works too, because anything you enter over 1 is read as a
percentage. When the server publishes a unit for the path, the drawer shows the
converted value under the threshold field as you type. You can then check that
it reads 20% before saving. If no unit is published, the field shows only what
you typed.

Once both rules are saved, the Battery & Power tile updates immediately, without
a reload:

- **The bar:** It gains two shaded bands, one at 10% and one at 20%.
- **The colours:** The big number, and the bar's fill, turn amber below 20% and
  red below 10%. These are the same colours used for every other alarm on the
  board.
- **The "To" line:** The line beside the number reads "To 20%" while
  discharging above that level, "To 10%" between the bands, and "To empty" once
  you're below both.
- **The Dawn figure:** The Dawn figure in the footer takes the same colours when
  its projected percentage falls into one of these bands. That's your cue to run
  the generator or plug in before dark.

If you change the house bank, rules that watch **House bank** move to the new
bank and the bands stay. A rule that watches one battery stays with that battery,
so the bands disappear if it's no longer the house bank, until you edit it or add
a new one. With no house bank chosen, a rule that watches **House bank** watches
nothing, and the rules list says so.

If you upgraded from a release where this rule used the tick box, the old band
needs choosing again: open it, set **Watches** to **House bank** and **Reading** to
`capacity.stateOfCharge`, and save.

To change a threshold later, edit either rule from the Alarms drawer's rules
list. To go back to the plain, uncoloured behaviour, delete both rules. The tile
keeps working, but it stops colouring the number.
