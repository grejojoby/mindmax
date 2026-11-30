# Soak run

2026-11-27T09:16:16Z to 2026-11-27T15:24:23Z (252 minutes of 8h0m0s planned), 6 workers, 2000 seeded notes.

| Operation | Requests | Failed | First-minute p95 (ms) | Last-minute p95 (ms) | Worst-minute p95 (ms) |
| --- | --- | --- | --- | --- | --- |
| navigation | 50128 | 12 | 21.1 | 19.7 | 8006.4 |
| read | 100486 | 24 | 16.5 | 13.6 | 8006.0 |
| save | 100364 | 21 | 39.5 | 36.7 | 8007.4 |
| search | 50179 | 12 | 38.7 | 34.0 | 8049.1 |
| view | 33584 | 8 | 44.2 | 28.5 | 8006.4 |

Server memory (RSS): first 19 MB, last 17 MB, peak 20 MB. Database container memory: first 59 MB, last 156 MB, peak 156 MB.
