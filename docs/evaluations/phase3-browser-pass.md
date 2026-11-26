# Phase 3 browser pass: AI settings, meaning search and Ask AI

26 November 2026. A throwaway server (`dist/mindmax` built from `main`, its own empty PostgreSQL container and data
directory) was driven in the desktop app's browser pane with a **fake OpenAI-compatible model on 127.0.0.1**. The fake
embeds text as hashed bags of words and answers Ask AI by quoting the passage that shares most words with the question,
or reports insufficient evidence. It proves the screens and the request flow, **not** answer or retrieval quality.
No real provider, key or private note was used. Five synthetic notes were used: English, Devanagari Hindi and Romanised
Hinglish.

## Checked

| Step | Result |
| --- | --- |
| AI settings: provider address (http allowed for localhost), key, summary and embedding models, the four separate permissions, three budgets, usage lines | Saved; usage showed "0 requests of 3 requests" and "0 characters of 100,000 characters" |
| Turning on embeddings for notes queued earlier | Saving the settings re-armed the queue; all five notes were indexed within seconds |
| Keyword search with highlighting | Pass |
| **Also search by meaning** | Keyword hit first, then meaning-only notes labelled "Related by meaning" with their quoted passage, Hindi and Hinglish included |
| Ask AI with its permission off (transcript-text permission also off) | "Ask AI is off…"; the fake model received no request |
| Ask AI on, transcript text still off | Answered: the two permissions are independent |
| Answer with citation | Answer with an **S1** chip, the quoted reference, "Answered by fake/chat from 5 passages. Check the sources; AI answers can be wrong." Clicking the reference opened the note |
| Unanswerable question | **Not enough evidence.** with the model's short reason |
| Cancel while waiting | Request stopped; panel returned to Ask/Close |
| Text budget of 3 used up (two answers and one cancelled question counted) | Fourth question refused with the budget message; nothing sent |
| Light and dark themes | Panel readable in both |

## Fixed during the pass

- **Ask AI source list:** the tick boxes inherited the global full-width input style. They rendered as 44 px blocks on their
  own lines, with a horizontal scrollbar. Now they are 18 px boxes inline with the note title (`search.css`).
- **Enter opened a stale result:** pressing Enter right after changing the query opened the top result of the
  *previous* query. Enter now acts only when the shown results belong to the current query (`Notes.tsx`).
- **Cancel said nothing:** it now says the question was cancelled, and that a question already sent still counts
  toward the text budget. Close clears it.
- **Ask AI over budget** used the meetings wording ("transcript text… the audio and notes are kept"). It now has its
  own message (covered by `answers_test.go`).
- The hint next to **Also search by meaning** wrapped under the button; it now sits beside it.

## Findings left open

- **No similarity floor in meaning search.** Every chunk of the person's notes is a candidate. So "Also search by
  meaning" always fills the list up to its limit, including unrelated notes (here, a gardening note for "contract
  price"). A minimum cosine must be chosen from a real-model evaluation (P3.4); it is not guessed here.
- Not covered: a real provider and model, a phone-width layout, and the Mac app's web view.
