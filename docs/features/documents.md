# Documents

The document library keeps the files that matter to the boat where you can find
them from the boat, not from an inbox ashore. That means manuals, receipts,
invoices, service logs, passage notes and a photo of a part number or a data
plate. Upload one and Helmcentral reads whatever text it can find and indexes
it for search. With Mate switched on, a scan or photo is also OCR'd properly,
and the document gets a short summary and a few suggested tags.

The sidebar's **Documents** panel is where you do the day-to-day work. You
browse folders, upload by button or drag-and-drop, search, and open, download,
rename, move, reindex or edit the details of anything in the library. The page
is headed with the name of the folder you're in, or **Documents** at the top
level. **Upload** is the button at the top right. **New folder** and **New
note** are under the menu beside it (**More actions**). The list holds
documents only, and each row has its own menu. Folders live in the pane on the
left, described below. You can also attach a file straight from Mate's
composer (see [Documents](assistant.md#documents) on the Mate page). A chip on
an earlier message opens the same viewer this panel uses.

The viewer opens as a panel down the right-hand side, which is fine for a note
but small for a network diagram or an engine drawing. Tap **Full screen**
beside **Download** and the viewer fills the whole window. Tapping a picture
does the same. On a phone the button only appears for a picture, because a PDF
or a note already fills the width there.

In full screen a picture is scaled up or down to fit the window without
cropping, so a low-resolution diagram is as big as it can be. A PDF fills the
window too, and a note you're editing stays as it was. A live alarm still shows
across the top, and its **View** button closes the viewer and takes you to
Alarms. Tap **Exit full screen** to go back to the panel. Closing the viewer
also puts it back, so the next document opens in the panel. If you follow a
link inside a note to another document, the viewer stays full screen.

Notes you capture yourself, and folders marked as a manual for reading front to
back, have their own page: [Notes and the manual](notes-and-the-manual.md).

## What gets indexed, and what it costs

Text files, and PDFs with a real text layer (the kind you can select and copy
text from), are read on the boat the moment they're uploaded. That needs no
internet connection and no OpenRouter account, and it happens whether or not
Mate is switched on. That covers PDFs saved from a web browser, from Word and
from accounting tools, so search finds the words inside an invoice or a quote
as well as a manual.

With Mate on, anything uploaded (or reindexed, see below) also gets:

- OCR for a scanned PDF or a photo: the actual words on the page, not a guess
  from a thin or missing text layer. A PDF whose text Helmcentral can't read on
  the boat counts as a scan too, so it goes to OCR as well.
- A short summary, two or three sentences.
- A handful of suggested tags.

This runs as soon as the document is uploaded. There's no button to press and
no per-document prompt. It costs real money, though the amounts are small. A
one-page scanned invoice cost $0.0023. Split across two pages, the same
document cost $0.0046. A photographed receipt cost $0.0012. All three were
measured against a live OpenRouter account.

Each document tracks what has been spent reading it, added up across every
reindex, not just the last pass. That figure is on the document's Details page,
under Indexing.

**What leaves the boat:** with Mate off, nothing does. With Mate on, an
uploaded document's content goes to a separate reading model set up for the
document library. For a scan that content is the scan itself, and for a
text-layer PDF it's up to 24,000 characters of its text. This model is separate
from the one that answers your questions, and it defaults to a fast, inexpensive
one. See [Configuration](../reference/configuration.md) for where it's set.

A document uploaded while Mate was off keeps whatever was read on the boat at
upload time. Turning Mate on later doesn't go back and OCR or summarise it, so
reindex it if you want that now. Its existing text does join search by meaning
automatically once Mate is ready (see Searching, below).

## The folder pane

The pane on the left shows every folder in the library as a tree. You can see
where things are filed and jump to any of them without stepping through the
levels.

- **Documents:** It's at the top and shows the documents filed at the root of
  the library.
- **Folders:** They sit below it, each with a count on the right of how many
  documents are filed directly in it.
- **Chevrons:** A chevron opens or closes a folder that has subfolders, and
  Helmcentral remembers which ones you left open on that device.
- **Links:** If you open a document's folder from a link, its parents open
  up and the folder is highlighted.

A folder marked as a manual shows a book icon. Its sections are read inside
the manual, so they are not listed as folders in the pane, and its count is
every document anywhere inside it.

Below a divider, **Unfiled notes** shows how many captured notes are not
filed anywhere yet, and switches the list to just those.

Every folder has a menu. It's the three dots at the right of its line, always
showing on a touch screen and appearing on hover or focus elsewhere. The menu
has **Rename**, **Move…**, **Treat as a manual** or **Stop treating as
manual** (top-level folders only) and **Delete**. A folder has to be empty
before you can delete it. **New folder** in the page menu creates the folder
inside the one you're viewing.

To file documents quickly, drag a row from the list onto a folder in the pane.
The folder lights up as you pass over it. If several rows are ticked, dragging
any one of them moves all of them. Drop onto **Documents** to take them out of
their folder. **Move…** and **Move to…** do the same job without dragging,
which is the way to do it on a touch screen.

The pane has the same look as the Rode Planner on the Anchor Watch page, with
its name and a small arrow at the top. Tap the arrow (**Hide folders**) and the
pane shrinks to a thin strip down the left edge, which gives the list the
whole width. Tap the arrow at the top of the strip (**Show folders**) to bring
the pane back. Helmcentral remembers on that device whether you left it hidden.
On a phone the pane isn't on the page. Tap **Folders** to open it, and it
closes as soon as you pick a folder. In the pane the up and down arrows move
between folders, right opens a folder, left closes it and Enter opens the
folder you're on.

## Folders, tags, notes and title

Folders group documents (`Receipts/2026`, `Manuals/Engine`) the way folders do
in any file manager. A document sits in exactly one folder, or none (unfiled,
at the root). Moving a document only changes where it's filed. The file itself
is untouched, so refiling never means re-uploading.

**Move…** opens a folder picker you can browse one level at a time. The
destination doesn't have to exist yet. Type a name and click **Create folder**.
The picker makes the folder inside the one it's showing and drops you straight
into it, so **Move here** means the folder you just made. Filing the first
receipt of a new year is one trip, not three.

Every document carries:

- A **title**, typed at upload or left blank and filled in the first time Mate
  reads it. A title you've typed yourself is never overwritten by a suggested
  one.
- **Tags**, typed by hand or suggested by Mate. A suggested tag stays marked as
  a suggestion until you keep it, and it never replaces or hides a tag you
  added.
- **Notes**, a free-text field for anything about the document that isn't in
  the file itself. Use it for where the paper original lives, who to call
  about it or why it's worth keeping.

A tag can also link a document to a marina. Tag a marina's own map or berth
plan with the marina's name, such as "Coral Sea Marina Resort". Mate then reads
it whenever it looks at that marina. Only tags you've kept or typed yourself
link a document. A tag Mate merely suggested does not. The marina card shows it
too, with a link back here. See "A marina's own map" in
[Mate](assistant.md#a-marinas-own-map).

Title, filename, folder, tags, summary and notes are all searched along with
the document's own text. A document titled "Impeller kit" turns up on the word
"impeller" even before its contents have been read.

### The Details page

**Details…** on a document's row menu, or the **Details** button in the viewer,
opens that document's own page. This is where you edit the title, tags and
notes after the fact. Fix a title the scan got wrong, write down where the
paper original is filed, add the tag you'd actually search for. Tags you add
show as your own. The ones Mate suggested sit beneath them under **Suggested by
Mate**, each with a **Keep** that adopts it as yours. **Rename** on the row
menu is still there for when the title is all you want to change.

The two arrows at the right of the document's title take you to the next
document in the list you opened it from and the one before it. They follow the
list as you saw it: the folder you were browsing, narrowed to the tag you had
chosen, in the order you had it sorted. If you opened the document from
**Unfiled notes**, they walk the unfiled notes. If you opened it from a section
of a manual, they walk the manual in the order it reads.

A search is a window over the list rather than a list of its own. So if you
reached a document from a search result, the arrows walk the folder the document
is in. The same goes for any document that isn't in the list you came from, such
as one from another folder or one without the tag you had chosen. The arrows
grey out at the first and last document. The **[** and **]** keys do the same,
as long as you aren't typing in a field.

Nothing is written until you press **Save**. As soon as you change anything, a
save bar appears at the top of the screen with **Save** and **Discard**.
**Discard** puts the page back the way you found it. If you have unsaved edits,
the page asks before it lets you leave.

Across the top, a trail shows where the document is filed: **Documents**, then
each folder it sits in, then the document's name. Every folder in the trail
opens that folder in the Documents list. **Documents** takes you back to the
folder you were browsing, or to the new folder after a move.

**Move** at the top right files the document in another folder, using the same
picker as the list, including **Create folder**. The trail and the **Folder**
line under **About the file** update as soon as the move lands, and going back
to the list takes you to the new folder.

The column beside the form (below it on a phone) describes the document and is
read-only. It shows:

- the status and, if it failed, why
- the folder it's filed in
- the file's name, type, size and page count
- what read it, and which model if Mate did
- when it was uploaded and last indexed
- the summary
- the **Indexing cost**: what reading this document has cost so far, added up
  across every reindex

A document read on the boat with Mate off shows $0.0000, because nothing about
it left the boat.

## File types and limits

An upload is capped at 100 MB. Supported types are PDF (text or scanned), plain
text, Markdown, CSV, JSON, NMEA and GPX logs, and JPEG, PNG, GIF and WebP
images. HEIC and HEIF photos, which is what an iPhone saves by default, are
accepted and stored but not read. If you want Mate to see what's in one,
convert it to JPEG first. Any other file type is still accepted, stored and
downloadable later. It just isn't indexed, since there's no text in it to
search and nothing for Mate to read.

## Searching: words, and meaning

The **Search** field above the list opens a full-page search box over whatever
you're looking at. Click it, start typing in it, or press **⌘K** (**Ctrl+K** on
Windows or Linux) from anywhere on the page. With nothing typed yet it offers
your last five searches and your twelve most-used tags. Click a tag to filter
the library by it, or click a recent search to run it again. Type to search,
use the arrow keys to move between the results below the box, and press Enter
to open the highlighted one, or just click it. **Esc** or the close button
dismisses the overlay and clears the search.

The search box always searches for words. Type a part number, a boat name or an
invoice number and it finds the documents containing it, instantly, with no
connection and no account. Titles, filenames, folder paths, tags, summaries and
notes are searched along with the document's own text, so a receipt filed under
`Receipts/2026` and tagged `engine` turns up on any of those.

A search only looks in the folder you're browsing unless you turn on the **All
folders** switch inside the search box, which widens it to the whole library.

With Mate on, search also works by meaning. Ask "how often should I service the
engine's cooling system impeller". It finds the manual page that says "raw
water pump: inspect the rubber vanes... replace every 500 hours", even though
the two share no useful word. Both searches run and the results are merged.
So a document both agree on ranks above one that only one side found.

For this, each document's text first has to be turned into vectors. Turning
Mate on with an embedding model chosen sweeps the whole library in the
background, at startup and again each time you save a settings change that
leaves Mate ready. There's nothing to click. Anything uploaded or captured
afterwards is embedded as it's read in. If the sweep is interrupted (a restart,
a dropped connection) it picks up where it left off, so nothing is paid for
twice.

The cost is small. Embeddings bill around $0.02 per million tokens, which is
a fraction of a cent for a whole library. A search query costs about two
hundredths of a cent, and less if you've searched the same thing recently,
since queries are cached.

If the meaning half of a search can't run (no connection, OpenRouter down), the
search still answers with its word results. It says **Showing keyword results
only** above them, with the reason.

- **No embedding model:** If none is configured at all, semantic search is
  simply off and the panel says nothing about it.
- **A snag in the background sweep:** The toolbar names it and links to
  Settings → Assistant so you can fix it there.

The embedding model is set alongside the document-reading model above. Leave it
blank and semantic search is off, with word search as the only way to find
things. See [Configuration](../reference/configuration.md).

## The listing

Each row shows the document's name, its tags, when it was **Added** and its
size. Added is the day the file came into Helmcentral, shown as "12 Oct" for
this year and "3 Jan 2025" for earlier ones. Click **Name**, **Added** or
**Size** to sort by it, and click again to reverse. The list opens newest
first, and Helmcentral remembers your choice on that device. A row shows its
first three tags with a "+2" style count for the rest. Hover over the tags to
see them all. The tag you've filtered by and the **Unfiled notes** view are
kept in the web address. Going back from a document returns you to the same
list.

## Status and Reindex

In the listing, the document's icon carries its state. The normal grey icon
means indexed. Amber means it's still being read (hover for "Reading…"). Red
means it failed (hover for "Failed"), with the reason on a line under its name.

A document is one of three things:

- **Pending**: just uploaded, not read yet.
- **Indexed**: read and searchable, and summarised and tagged if Mate was on at
  the time. A PDF that read cleanly except for one or two broken pages still
  shows as Indexed, with a note saying "N of M pages unreadable" so the gap is
  visible.
- **Failed**: something went wrong, with the reason shown alongside.

**Reindex** re-reads a document from the beginning. Reading on the boat runs
again. If Mate is on right now, OCR and enrichment run again too, whether or
not they ran, or succeeded, the first time. If Mate is off, only the boat's own
reading runs. That's free, and it suits a PDF with a real text layer. Don't do it
to a scan or a photo, because it takes away text Mate read from it earlier.

Reindex is also how a scan longer than 200 pages gets past the automatic cost
cap. A document that size is turned away the first time, with its page count
and an estimated cost. It only goes ahead once you ask for it through Reindex.

Select more than one document using the checkbox on each row, or **Select
all** in the header for everything listed. A bar then appears above the list
showing how many are selected, with **Move to…**, **Reindex…**, **Delete** and
**Clear selection**. Reindex covers everything you picked in one confirmation.
That's useful after re-scanning a folder of receipts, or once Mate is switched
on for a batch uploaded while it was off. The confirmation shows the combined
page count. If any of it is a scan or a photo, it also shows the estimated OCR
cost for just those.

## Attaching a document to Mate, and Mate searching on its own

When you ask Mate a question with a document attached, Mate gets a short
preamble ahead of your question. It gives the filename, the kind of file, the
page count, whether indexing has finished and up to around 4,000 characters of
what's in it. If the answer needs more, Mate reads further into the same
document itself. The attachment stays on the message as a small chip, and the
chip reopens this panel's viewer for that file.

Mate can also search the whole library on its own, the same way it looks up a
forecast or a tide station. Ask "what's the part number for the raw water pump
impeller". If a receipt or a manual in the library mentions it, Mate finds and
reads it without being handed the file.

## Backups

The library is two things, and you need both:

- **`data/documents/`:** Every file's bytes, in one flat folder, named by
  content.
- **`data/helmcentral.sqlite`:** Everything that describes them: titles,
  folders, tags and the search index. It sits alongside the rest of your boat's
  records, such as inventory, equipment, maintenance, Mate's conversations and
  the nearby-vessel history.

The database alone describes files it can no longer produce. The folder alone
is just a collection of anonymous names. Back both up as one unit.

Copying `helmcentral.sqlite` while Helmcentral is running can miss changes
still waiting to be written. Stop Helmcentral first, or use the `sqlite3`
backup command instead of a plain file copy:

```sh
sqlite3 data/helmcentral.sqlite ".backup /path/to/backup/helmcentral.sqlite"
```

See [Configuration](../reference/configuration.md) for the exact paths and how
to override them.
