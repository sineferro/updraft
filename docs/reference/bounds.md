# The limits of `updraft serve`

| What | Limit |
|---|---|
| The plant file on the command line | 4 MiB |
| A body of `plant/load` | 8 MiB |
| A body of `plant/step`, `plant/told` and `plant/what-if` | 4 MiB |
| A body of `restore` and `restore/check` | 16 MiB |
| A body of `pod/load` | 24 MiB |
| A body of `pod/round` | 4 MiB |
| Any other body | 64 KiB |
| A question in GraphQL: fields within one another | 16, and then `too-deep` |
| Things that it visits, fields that it names, operations and fragments | 30000, 1000 and 16, and then `too-much` |
| Its answer | about 8 MiB, and then `too-much` |
| Mistakes that are told of a question | 10 |
| Acts of one step or one `what-if` | 10000 |
| Seconds of one step | 0.000001 to 86400 |
| Acts that wait | 1000, and then `too-many` |
| Changes that are kept | 10000 |
| Changes of one answer | 1000, or `max`, 10000 at most |
| A wait for a change | 1 minute. Where as many wait as the server has places for, the next is answered 503 `busy` |
| The `detail` of a refusal | 300 bytes |
| An answer that the Go client reads | 16 MiB |
| How long the Go client waits | 1 minute, and 10 s for the status and the clock, if the context has no deadline |

A free plant that is more than sixty steps behind its time leaves the rest out, and says `late` from three on.
