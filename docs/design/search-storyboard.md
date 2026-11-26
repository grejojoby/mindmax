# Keyword search — storyboard (web, inherited by macOS)

26 November 2026 · **Status: built, awaiting review.** Text only; a lexical first step toward the
[search mockup](mockups/03-search.png), which also shows AI answers with sources (not built). Behavior: [contract](../search-contract.md).

1. **Field:** "Search ⌘K" at the top of the sidebar, under New note. ⌘K / Ctrl+K focuses it from anywhere.
2. **Typing** shows the Search area: "N results" (or "… in notes saved on this device" offline), then each result as
   the note title (with "· shared by Name" for shared notes) over a one- or two-fragment snippet with the matched words
   highlighted. Results update as you type.
3. **Open:** click a result, or Enter for the first. Own notes open in the editor; shared notes open read-only in Shared with me.
4. **By meaning (P3.4):** under the result count, **Also search by meaning** ("Finds related notes in other words or languages. Sends your query to the embedding provider."). Results then include notes related by meaning, marked "Related by meaning" with a quoted source passage; if it cannot run, one line says why and the keyword results stay.
5. **Leave:** Escape (or clearing the field) returns to the note.
Empty states: "Type to search your notes and notes shared with you." and "0 results".
