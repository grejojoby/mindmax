# Keyword search — storyboard (web, inherited by macOS)

26 November 2026 · **Status: built, awaiting review.** Text only; a lexical first step toward the
[search mockup](mockups/03-search.png), which also shows AI answers with sources (not built). Behavior: [contract](../search-contract.md).

1. **Field:** "Search ⌘K" at the top of the sidebar, right under the Mindmax name and above New note, because it
   searches everything, not only the notes list below it. It lines up with the New note button (same width and
   edges). ⌘K / Ctrl+K focuses it from anywhere.
2. **Typing** shows the Search area: "N results" (or "… in notes saved on this device" offline), then each result as
   the note title (with "· shared by Name" for shared notes) over a one- or two-fragment snippet with the matched words
   highlighted. Results update as you type.
3. **Open:** click a result, or Enter for the first. Own notes open in the editor; shared notes open read-only in Shared with me.
4. **By meaning (P3.4):** under the result count, **Also search by meaning** ("Finds related notes in other words or languages. Sends your query to the embedding provider."). Results then include notes related by meaning, marked "Related by meaning" with a quoted source passage; if it cannot run, one line says why and the keyword results stay.
5. **Ask AI (P3.5):** **Ask AI about these notes** under the results opens a panel: tick up to 8 notes (top 5 ticked), edit the question, **Ask** (with **Cancel** while waiting). The answer shows clickable S1… markers, the quoted sources and "Check the sources; AI answers can be wrong." If the notes are not enough: **Not enough evidence.**
6. **Leave:** Escape (or clearing the field) returns to the note.
Empty states: "Type to search your notes and notes shared with you." and "0 results".
7. **Inside files (L5 stage 1, 27 November 2026, awaiting review):** a note whose attached file contains the words is
   listed with "· in the file minutes.pdf" after its title and a snippet from the file. Opening it opens the note; the
   file is in its Files list. Nothing new to turn on: files are read on the server, not by an AI provider.
