# Log a service

Record a completed job, a repair or an improvement against a piece of gear,
whether it came from a scheduled rule or not.

## Complete a scheduled rule

1. From **Jobs**, where the services that are due are listed, or from
   **Inventory → Service schedule**, find the rule and tap **Complete**.
   (A rule that's already acknowledged, or overdue, still completes the same
   way.)
2. The date defaults to today. When the item has a live gauge reading, the
   hours field fills in from it, and Helmcentral shows how long ago that figure
   came in. The field always wants the number on the physical gauge, never a
   running total you worked out yourself. For a rule that runs on hours the
   field is required, so if there's no live reading, read the hours off the
   gauge and type them in.
3. A certificate or expiry has a fixed date and no recurring monthly interval
   (a one-off renewal). For one of those, enter the new due date, because
   there's no interval to work it out from. A rule that renews every so many
   months shows the date it has calculated, with nothing for you to type in.
4. Add what was done, who did it, the cost and currency if you're tracking
   spend, and any parts used. Search inventory for a spare you fitted and set
   the quantity.
5. Tap **Complete**. The rule counts down again from the date you entered, and
   the hours if you gave them, and any acknowledgement on it clears. A date
   older than the last completion only adds to the history.
6. If you like, add photos or a PDF to the entry, such as a data plate, the old
   part, the finished job or the invoice, then close.
7. If the rule has a linked procedure, a link to it is offered in case the
   steps need updating. It only opens if you tap it.

## Log a repair or improvement with no rule

Not every job is scheduled. A repair after a breakdown, or an upgrade, still
belongs in the item's history.

1. Open the item's own page from **Inventory → Equipment**.
2. In the **Maintenance** block, tap **Add log entry**.
3. Choose **Repair** or **Improvement**, then fill in the date, the hours off
   the gauge, the description, who did it, the cost and the parts, as they
   apply.
4. For a repair, you can set **Started showing** to the date the fault first
   showed. This works on an engine, the house bank or anything that charges
   it. Its readings from that day until the repair are left out of what
   Helmcentral learns as normal.
   The date can't be later than the repair's own.
5. Save, then add photos or a PDF invoice if you like.

## Log a service from an invoice in the Inbox

If the invoice is already in the [Inbox](../features/inbox.md), you can start the
entry from there.

1. Open **Inbox** and mark the invoice. It can be a PDF or photos of the paper. A
   several-page paper invoice can be several photos, all marked.
2. Tap **Log a service**, search for the item the work was done on, pick it and
   tap **Choose**.
3. The **Add log entry** form opens with **Kind** set to **Maintenance**. Change
   it to **Repair** or **Improvement** if that's what it was. Fill in the date,
   hours, description, who did it, the cost and the parts. Under the form it
   shows the invoice that will go on the entry.
4. Tap **Save**. The entry is saved and the marked files go onto it and leave the
   Inbox. If the files can't be added, the entry is still saved. Helmcentral says
   why, and tapping **Save** again adds the files that are left without making a
   second entry. If you tap **Cancel** instead, the entry stays saved: pick the
   same item with **Log a service** again and the form reopens on that entry,
   ready to add the files that are left.

If Mate is set up and the invoice is a PDF with text, Mate reads it when you tap
**Log a service**. It puts the name printed on the invoice into the search box, and
you still pick the item. If the invoice carries the serial number you've recorded
on one item, that item is searched for and already picked, and you tap
**Choose** to confirm it. Where a header labelled "Date in Service" and "Repair
Date" runs those dates into other numbers, Helmcentral can read the repair date on
the boat. It only does so when it's sure, and then it says so beside **Date**,
with the invoice date too. In the form it fills in the date, who, the cost, the
currency and the description, but only the fields you haven't typed in. Each says
"From the invoice", and you can change any of them. Look them over before you
**Save**, because Mate can misread a total or take the invoice date for the day
the work was done. Mate doesn't read photos, scanned PDFs or a PDF whose text
Helmcentral can't read reliably, and the form says so.
Only the text of the PDF is sent, with every long number that isn't a date or an
amount with its cents removed first, along with IBANs and SWIFT codes. A
whole-dollar total of six digits or more, or a row of whole-dollar amounts, is
removed too, so type the cost yourself when Mate leaves it blank. A number
written oddly, such as split over two lines, can still get through, so look at
an invoice with unusual payment details before you use it. A very long invoice
is cut, and the form says when Mate only read the first part.

Saving the entry also files the invoice in Documents. With Mate on, Documents sends
its contents to OpenRouter to be read, with the account and card numbers still in
them. That includes photos and scans. Switching **Enable Mate** off before
you save only holds that back. When Mate is on again, the invoice's text is sent
so that search can find it. To keep an invoice on the boat for good, log the
service by hand and don't attach the invoice. See
[Mate in the Inbox](../features/inbox.md#mate-in-the-inbox).

Tapping **Cancel** before **Save** sends nothing, and the invoice stays in the
Inbox. To use the same invoice on a second entry later, pick the same file again
with **Add from library** on that entry.

## Ask Mate to log the invoices in the Inbox

If several invoices are waiting in the Inbox, Mate can log them all on one card.
You need Mate set up, and write access to apply the card.

1. Open Mate and say what you want. For example: "There are three invoices in the
   Inbox, for the port engine, the starboard engine and the generator. Log the
   services and attach each one."
2. Mate reads each invoice and answers with one card. Mate picks which invoices
   and which jobs go on it. Helmcentral writes the date, supplier, cost and hours
   from what was read off each invoice. Each entry has its own
   line, such as "Log a service on Port engine: 5 Oct 2026, by Harbour Diesel,
   AUD 1234.50, with port.pdf attached".
3. Read the short notes under each line. They say whether the serial number
   matched the item, and what to check, such as a date that's only the invoice
   date.
4. If the card also updates a scheduled job's last done date, check the date it
   replaces, shown after "was". The card doesn't show the old hours. If the job
   counts hours and the card only gives a date, a note says that the hours stay
   as they were. A job with a fixed due date is completed with a log entry
   instead, so that its due date moves on. Updating an acknowledged job clears
   the acknowledgement.
5. Read the lines under the changes. They name what the card leaves out:

    - Invoices: "Not on this card: port.pdf." is a file that was read and isn't
      being logged. It stays in the Inbox.
    - Jobs: "Not ticked: Port engine · Fuel filters, already done 3 Nov 2026."
      A job is left alone when it was already done later than the invoice's
      date. It's left alone on that same date too, unless it has no hours yet and
      the invoice gives them. It's also left alone when its recorded hours are
      higher than the invoice's, whatever the dates. A job is left alone too
      when it's marked not applicable, or when it has a fixed due date that the
      invoice can't move on.

6. Tap **Apply**. The entries are saved first, then each file moves from the
   Inbox onto its entry. The card says for each file whether it's attached.
7. If a file isn't attached, the card says why and that the log entry is saved.
   Tap **Attach file** to try that file again. It doesn't make a second entry.
   If a file is attached but couldn't be cleared from the Inbox, the card says
   so, and you delete it in the Inbox.

There's no **Attach file** button when trying again can't work, such as when the
file is no longer in the Inbox. The card is marked **Out of date** and nothing is
saved if, before you tap **Apply**, a file is binned or filed somewhere else. The
same happens if a serial number on your equipment has changed since Mate read an
invoice. Ask Mate to redo it, and it reads the invoice again.

When an invoice prints two different hours figures, Mate leaves the hours blank
and the note shows both. A scheduled job gets the date without the hours. You can
tell Mate which figure is right and ask for a new card. You can also add it to the
entry afterwards.

Here's where it stops:

- PDFs with text only: Mate can't read a photo or a scan. It can still put one on
  an entry if you tell it what was done, and the card says nothing was checked.
- One file for each entry: A paper invoice in several photos needs **Log a
  service** in the Inbox instead.
- The right item: With no serial number to go on, Mate asks you which item unless
  only one clearly fits.
- A long Inbox: Mate sees the newest 30 files.

Here's what leaves the boat:

- Mate's chat model: It gets the file names, the date, the supplier, the cost, the
  hours figures and the description of the work. It also gets the item's name. It
  never gets the invoice's text or an account number.
- Serial numbers: Helmcentral matches them on the boat, so reading an invoice
  doesn't give one to the chat model. Mate can still read the ones you've recorded
  on your equipment, as it can the rest of your records.
- Your document model: It gets the invoice's text, with payment details and long
  numbers taken out first, the same as [Log a service in the
  Inbox](../features/inbox.md#logging-a-service-from-an-invoice). A short serial
  number can still be in that text.
- After **Apply**: The file is in Documents. With Mate on, Documents sends it to
  OpenRouter to be read, with no numbers removed.

## Edit or delete a log entry

Open the entry from the item's own Maintenance block to change any of its
details, add or remove photos and PDFs, or delete it. Photos show as pictures.
A PDF shows as a file tile with its name, and tapping it opens it in Documents.
Removing a photo or a PDF from an entry only takes it off the entry. It stays in
Documents. Deleting an entry doesn't delete its photos or PDFs either, so they
stay in Documents until you delete them there.

## Export the service log

1. Open **Inventory → Service schedule**.
2. Tap **Export CSV** for the whole log. To export just one item's history,
   open the item's own page and export from there.
3. The file opens in any spreadsheet program. It has one row per entry, with
   the item, the rule it was against, what was done, who did it, the cost and
   any parts used. The hours column is the true running total (the gauge
   reading plus any meter replacement's offset), not the raw gauge figure
   typed in on the day. A last column, **started showing**, gives a repair's
   "Started showing" date, and is blank for the rest.
