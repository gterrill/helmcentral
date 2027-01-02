# ADR 0326: Mate logs services from Inbox invoices

## Status

Accepted (2026-12-31). Builds on
[ADR 0316](0316-an-inbox-invoice-starts-a-service-log-entry.md), which files an
Inbox file onto a log entry, [ADR 0318](0318-mate-reads-an-inbox-invoice.md),
which reads an invoice, and [ADR 0158](0158-mate-changes-records-through-changesets.md),
which lets Mate propose changes.

## Context

"There are three invoices in the Inbox, for the port engine, the starboard engine
and the generator. Create the service records and attach each document." Mate
could do none of it. It could not see the Inbox, a proposed log entry had to
complete a scheduled job, and no proposal could carry a file. The operator read
each invoice with the Inbox's button and saved three forms.

## Decision

**Mate reads each invoice and says which to log and which jobs each one covers.
The server writes one card from what it read, and one Apply saves the entries and
files the PDFs.**

### What Mate reads

`read_inbox` lists the waiting files, newest first, 30 at most. With an id it reads
that one file through the reader the Inbox's button uses, so the same text is
blanked and the same checks run. No outside assistant can call it: the read spends
the operator's OpenRouter key, and the files are whatever a phone shared.

Mate names a file by the first 8 characters of its id, or more where two waiting
files start alike, because a model that copies a whole id sometimes adds or drops
a letter. An id whose first 8 characters match one waiting file names that file,
and the stored proposal keeps the full id. An id that matches none is answered
with the waiting ids and filenames.

Mate gets checked values: date and its basis, who, cost, currency, description,
the item whose serial the invoice prints, and every engine hours figure. It never
gets the invoice's text, a serial or an account number. A recorded serial or long
number inside a description is removed on the boat before Mate sees it.

The document model now lists every hours figure it finds. `hours` is set only when
they agree. The Inbox's own button still fills no hours into the form. Where a
header prints the labels HRS and Currency together and the figures far from them,
the boat also takes the figure printed just before the currency code, and takes
none when there is more than one candidate. A total such as "620 AUD" looks the
same, so the boat drops a figure that equals the invoice's cost. When Mate read no
cost, a header figure it didn't list as hours leaves the hours blank. The boat
can't spot a whole-dollar subtotal that differs from the cost. From the same invoice it
takes the figures its notes print as "@ 965 hrs" or "Hrs: 965", because the model can miss
one and leave the other looking undisputed. A figure found only in the notes is
never the reading by itself, and a line about labour or travel is skipped.

The boat keeps the model's answer on the Inbox row and pays for it once. It asks
again when another document model has been chosen. An answer with no date,
supplier, cost, description or hours is asked for again on the next read, but the
row still keeps the boat's own serial match, so the card is still checked against
it. The header's hours leave the card's blank then, because no cost was read. That empty answer also replaces
an older model's read. The boat works out the serial match, and the header's date
and hours, again on each read, because the operator may have recorded a serial
since. The read is deleted with the row.

Beside the facts, never in them, the row keeps a hash of the serial numbers the
match was worked out from, so the chat never sees it. If those serials differ when
a proposal is made or applied, the match can't be trusted and the server refuses.
Reading again costs nothing, because the model's answer is kept.

### What Mate says and what the server writes

Mate first wrote the card itself, seven `propose_changes` operations for three
invoices, copying each figure from what it had read. In half the live chats it
slipped: fields that don't exist, one file on two entries, a job reading where
the hours conflicted, an invoice left off. So Mate now calls `log_invoices` and
gives only the judgement:

- each invoice's file, and `equipment_id` when no serial number matched;
- the rule ids of the jobs the invoice says were done;
- `hours_operator_confirmed`, only for a figure the operator gave;
- `kind`, when the work was a repair or an improvement;
- `left_out`, the files the operator didn't ask to log.

The server works the facts out again from the stored read, so a serial recorded
since is used, and builds the changeset. The serial match beats `equipment_id`.
Date, supplier, cost, currency, description, hours and file all come from the
read. No outside assistant can call the tool.

A job with a fixed due date is completed, on the invoice's own entry when it can
be and on an entry of its own, with no file or cost, when it can't. Every other
job is ticked. A job two invoices cover is ticked once, by the later
invoice, or by the earlier one when the later can't tick it. The card
leaves a job alone, and says so, when:

- it was last done later than the invoice's date;
- it was done on that date, unless it has no hours recorded and the invoice
  gives a reading;
- its recorded hours are higher than the invoice's reading, whatever the dates,
  comparing true engine hours so that a replaced meter doesn't count as lower;
- it is marked not applicable;
- it has a fixed due date and the invoice can't complete it, for want of an
  hours reading or a new due date.

The call is refused, with every problem at once, when a file is unknown, unread
or undated, when no item can be named, when a job isn't the item's, or when a
read invoice still waiting is in neither `invoices` nor `left_out`. That last
check is what stops an invoice going missing unnoticed.

The card's notes ("Not on this card: port.pdf.", "Not ticked: ...") are stored
with the proposal, so they survive Apply and a reload.

`propose_changes` can still put a file on an entry, for one `log_invoices` can't
log, such as a photo.

### What the changeset is held to

Both tools go through the same dry run and the same checks.

A `maintenance_log` create takes exactly one of `rule_id` or `equipment_id`,
except that a job's own item may be named beside its `rule_id` and is ignored. An
entry with `equipment_id` goes through the same transaction command as
`POST /api/inventory/maintenance/log`, so validation and the meter-to-engine-hours
conversion cannot drift apart. It can name one Inbox file.

The server refuses a proposal, at propose time, when:

- the invoice's serial belongs to another item;
- two entries name the same file;
- the invoice prints conflicting hours and Mate gives a reading, unless the
  reading is one of the printed figures and `hours_confirmed` records that the
  operator chose it;
- the file is not a JPEG, PNG or PDF, or is not in the Inbox;
- a serial number has been recorded or changed since the file was read;
- on an item whose entry takes a file, a job tick or a second log entry gives a
  meter reading that no such entry carries, so a disputed figure can't arrive by
  another door;
- on such an item, a second log entry repeats the invoice's cost, which would then
  count twice;
- on such an item, a job tick gives a reading without the entry's own date, since
  the meter fitted that day decides what the reading means;
- on such an item, a job tick touches a job with a fixed due date, or leaves a
  job acknowledged.

A job with no equipment stands apart from the two rules above that are per item:
such jobs have nothing in common, so an invoice for one blocks no other.

A scheduled job an invoice covers is ticked with a `maintenance_rule` update in
the same proposal. No second log entry is written, so the cost counts
once. The card says which date the tick replaces: "(was 26 Jan 2026)". It never
shows the old hours. They are stored as cumulative hours, and after a date-only
tick the date they belong to isn't known, so a meter reading worked back from
them can be wrong, or negative after a meter replacement.

A tick only moves the baseline, unlike completing the job. So a job with a fixed
due date is completed with `rule_id` on a log entry, which moves the date on, and
a tick on an acknowledged job must also clear `acknowledged_reason`.

### What the card says

The server writes each entry's line and notes from the stored read, never from
Mate's words:

> Log a service on Port engine: 5 Oct 2026, by Harbour Diesel, AUD 1234.50, with
> port.pdf attached

Notes say whether the serial matched, that conflicting hours were left blank, that
the date is the invoice date, and that the invoice says something other than what
Mate proposed. A file Mate attaches without reading gets one note: nothing was
checked against it. A listed hours figure that isn't a number counts as a
conflict, and a reading Mate gives when the invoice printed none is flagged. They
also say when only part of the invoice was read, when one printed hours figure
was left out, and when `who` differs from the invoice. Any update that moves a
last done date without hours, on a job that counts them, says the hours stay,
without giving a figure.

### Why filing comes after the commit

Filing cannot run inside the transaction that writes the entries. That transaction
holds the record store's mutex, filing takes the content lock and then the same
mutex, and the Inbox store is a second connection to the database. So Apply writes
each file into the proposal's result as `waiting`, commits, releases the lock, and
files. Each file ends as `attached` or `not_attached` with a reason. Apply answers
200 either way, because the entries are saved. One request files at a time, and
`attached` is never changed back.

## When it goes wrong

| What happens | What the operator gets |
|---|---|
| A file is binned or filed before Apply | The proposal is stale, naming the file. Nothing is written. |
| Another request is filing the file | 423, "port.pdf is being filed right now. Try again in a moment." The proposal stays pending. |
| Filing fails after the save | The entry stays. The file says why. Apply again retries only unfiled files. |
| The file is attached but the Inbox row won't clear | `attached`, with a sentence saying to delete it in the Inbox. |
| A serial number changes before Apply | The proposal is stale, naming the file. Nothing is written. |
| The helm restarts between save and filing | The file stays `waiting`. Apply again files it. |
| The file has left the Inbox | Not attached, and not retried, unless its bytes are already on the entry. |
| The log entry has been deleted | Not attached, and not retried. |
| A photo, a scan, or Mate is off | `read_inbox` says why. No values are read. |

423 rather than 409 because the card treats a 409 as a stale proposal and takes
Apply away.

## Rejected

- **A record type for Inbox files.** The changeset only depends on a file. A type
  would show the Inbox to `list_records` and need its own card refresh.
- **Filing inside the transaction.** It deadlocks on the store's mutex.
- **Creating maintenance rules from an invoice.** An item with no rules gets no
  job ticks.

## Consequences

- The Inbox and the records must share one database file. A proposal that attaches
  a file fails with an error if they do not.
- An entry takes one file from a proposal.
- Mate's prompt carries only the judgement the server cannot check: that
  "inspected" is not "replaced", and which item an invoice with no serial means.
  The operator checks both on the card.
- A change to what an entry or a tick holds is a change to server code, not to
  the prompt.
