# ADR 0316: An Inbox invoice starts a service log entry

## Status

Accepted (2026-12-12). Builds on
[ADR 0281](0281-inbox-photos-go-on-equipment-and-open-jobs.md), which filed Inbox
photos onto equipment and jobs, and on
[ADR 0138](0138-maintenance-rules-list-and-service-log.md), which gave the service
log entry its photo strip. The second step, where Mate reads the invoice and
prefills the form, is [ADR 0318](0318-mate-reads-an-inbox-invoice.md).

Amended 2026-12-31: Mate can also propose the entry and file the invoice itself, see [ADR 0326](0326-mate-logs-services-from-inbox-invoices.md).

## Context

A yard or a mechanic hands over an invoice, and the operator photographs it or
receives a PDF. The Inbox already held the file, but the only way to turn it into
a service record was to open the item, tap Add log entry, save, and upload the file
again. The Inbox could put photos on equipment and jobs, not on a log entry.

Two things stood in the way.

- A log entry's strip took photos only, and an invoice is as often a PDF.
- Filing is built on a target that exists. A log entry does not exist until the
  operator has filled in the form and saved it.

## Decision

**The Inbox opens the existing Add log entry form, and files after the save.** The
Inbox toolbar gains **Log a service**. It is on when at least one marked item is a
JPEG, PNG or PDF. The operator picks the equipment item in the same search dialog
the equipment filing uses, and the form opens on it with Kind set to Maintenance.
Repair and Improvement stay selectable, and every other place that opens the form
still starts as a Repair. Completing a scheduled rule from the Inbox is out of
scope.

Nothing leaves the Inbox before **Save**. The form says what will go on the entry,
and Cancel sends nothing. After the entry is saved, the Inbox sends the marked
files to a new endpoint, `POST /api/inbox/file-to-log-entry`, with the entry's id.
One entry takes several files, filed one at a time like every other Inbox filing,
so a paper invoice of three pages is three photos on one entry.

**The new endpoint is the equipment and job filing with a different destination.**
`fileInboxPhotosHandler` already runs the claim, the content lock, the copy into
Documents with no folder, the link and the clear. A destination now carries its own
refusal for a file it cannot take, where before one shared photos-only function
spoke for both. The log entry destination takes JPEG, PNG and PDF and refuses GIF
and WebP by name. Equipment and jobs keep their words and still refuse a PDF. The
target is checked once up front, so a deleted entry refuses every item and copies
nothing. A PDF already linked to the entry by an earlier filing that failed to
clear still clears on a repeat, through the same by-bytes lookup the other
destinations use, and the entry gets no second link.

**A PDF rides the existing photo table.** A log entry's files stay in
`maintenance_log_photos`, so there is no schema change. The entry's JSON separates
them by type. `photo_ids` holds only JPEG and PNG, as before, and a new `pdfs`
list holds the id and filename of each PDF in strip order. The entry's own upload
route accepts a PDF too, keeping the HEIC message and refusing anything else.

**Removing never destroys a PDF.** The orphan check that lets Remove and delete
drop a photo's document now requires a photo type, so a PDF removed from an entry
is only unlinked and stays in Documents. Deleting an entry has always only
unlinked its files, and a test now pins it for PDFs. The help page had said the
opposite, and it is corrected.

**Reusing a filed invoice means picking it again.** On a later entry the operator
adds the same file from the entry's own strip. The upload dedupes by hash, and the
Documents copy is linked. A picker over Documents is not part of this step.

## When it fails

- The entry saves and the filing then fails: the entry stays. The form shows the
  reason, and Save stays live. Files that did not go stay in the Inbox, marked,
  with the reason beside each. A second Save updates the entry it already made
  rather than creating another, then files only what is still waiting. Retrying
  is safe because an item already on the entry clears without a second link.
  The retry lives in the Inbox's save wrapper, not in the shared entry form,
  which knows nothing about the Inbox.
- The operator cancels after a failed filing: the Inbox keeps the saved entry and
  its equipment item beyond the form. Picking the same item again opens the form
  on that entry in edit mode, and its Save updates the entry and files what is
  still marked. Picking another item, or a filing that completes, forgets it.
  Without this, Cancel and a second try made a second entry and left the first
  with no files.
- The Inbox item is being binned or filed elsewhere: the item is refused as busy,
  as with the other destinations, and stays.
- The entry is deleted before the files are sent: every item is refused, and
  nothing is copied.

## Consequences

- Mate and the outside assistant see `photo_count` for photos only, plus a new
  `pdf_count` that is left out when zero.
- The service log CSV is unchanged. It never listed photos.
- Filing refreshes the service log, the Inbox and the Documents counts.
- This step does not read the invoice, and the operator types the date, who and
  the cost. [ADR 0318](0318-mate-reads-an-inbox-invoice.md) adds a read-only call
  that starts when Log a service is tapped and prefills those fields, every one
  editable and nothing saved without the operator. Without Mate, this step's
  behaviour is unchanged.
