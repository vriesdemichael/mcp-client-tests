# View compatibility

What each client lets an MCP Apps view do, in each of its client surfaces, as the harness's probe measured it at the client versions that the harness pins. A page for each row shows that row at the versions the harness pinned before as well, and each status links to its proof.

<!-- github-only -->
The table, the row pages and the proof pages are on the [docs site](https://vriesdemichael.github.io/mcp-client-tests/compatibility/), which makes them from the probe's expected files and images when it is built.
<!-- /github-only -->

<!-- compatibility-table -->

## What the table measures

The probe ([`probe/`](../../probe/README.md)) is a small MCP server whose one view measures what its host lets a view do. The host is the client that draws the view. The view tries what a view may ask of its host: whether its own tool calls reach the server, how much room it gets, whether it can go full screen or send a message to the chat, and what the frame's content security policy lets through. It hands what it found to the server in a call of its own, and the harness turns that report into host rows ([Host rows](../agents/records.md#host-rows)).

The harness's own CI runs the probe in every client, as it runs any server: in containers, with a scripted model in place of a real one, with no person at the keyboard and no account ([ADR-001](../adr/001-real-clients-a-scripted-model-no-account.md)). A driver types each message and presses the view's buttons. The results that a pull request accepted are the probe's expected files, and the table is made from those files when the site is built. Nothing in the table is written by hand.

A client surface is one place in a client where a conversation runs, such as VS Code's chat view or its Agents Window. Each column runs its client in a mode that needs no account, and the list of the client surfaces names that mode, because a signed-in mode of the same client can measure otherwise.

## The proof of each status

Each status in the table and on a row's page links to its proof: a page for that row in that client surface. It shows the status with its value, and the client's version and mode. The table and the pages write out a value that the expected file holds as JSON, such as what a host declares: `{"image":{},"text":{}}` reads `image, text`. Hold the pointer over such a value to see it as the file holds it. Then it shows the picture that proves the row most plainly, taken in a run that measured what the expected file holds, with a caption that says what the picture is. For a row about full screen, that is the client's window after the view asked for full screen; for a row about a message from the view, the window after the view sent it; for a row about what a view can draw, the probe's showcase as the client drew it. Below the picture is the check as the expected file holds it, with a link to its lines on GitHub, and below that the probe's card, smaller, under the heading "The probe's report of itself", with where the row is on the card.

A row that no picture proves more plainly than the card, such as whether a view can list the tools, has the card as its proof, above the check. A row that the card does not show either, such as a connection check, has the check alone as its proof. Below, the page shows the same for each earlier version that the history holds, with the pictures that were kept for that version.

The card is the view's own account of its host. The record decides some rows from more than the view's report, such as where a message from the view ended up, which it reads in the model's log. For those rows the status and the value on the page are the record's, and the card can say less.

## What the table cannot tell

- It shows each client in a mode without an account. A signed-in mode can differ: Claude Desktop's gateway mode declares no MCP Apps extension, where its signed-in Code tab does. To see what a client of your own does, [install the probe in it](../installing-the-probe.md).
- It shows what the probe's view met. A view that is built another way, such as one that waits for a message that a host never sends, can meet the same host differently.
- It shows the results that were accepted, not the latest run. A run that measures something else fails the harness's CI, and the table changes only when a pull request accepts the new results.
- Rows that only a person can decide, such as what a person sees, or whether a plain link opens a page, are not measured, because the runs have no person.
- A row is `untested` where the run could not tell. The run's record says why, in the row's note, which the expected file does not keep.
- The link rows say what the host answered the view. VS Code and Claude Desktop ask the person before they open a view's link, and the harness's driver chose to open it, so a person who cancels gets another answer.
- Some values are bounded by what the probe tries. The largest `_meta` it sends is 4 MiB, so `4096 KiB` means at least that much.
- The probe is served over HTTP without sessions, because Goose is given none of the tools of a server with sessions. Claude Code, Claude Desktop, Goose and VS Code speak the protocol of 2026-07-28 with such a server, and an older one with a server that has sessions.
- Every client runs on Linux. Its Windows and macOS builds can differ.

[What the harness assumes](../assumptions.md) lists every assumption behind these results.

## How the results are kept

The probe's expected files ([`probe/expected`](../../probe/expected)) hold its results at the pinned versions. When a client's pin moves to another release ([How the pins move](../agents/releases.md#how-the-pins-move)), the expected files of the version it leaves are kept in [`probe/history`](../../probe/history/README.md), under the client and the version, before the new version is written into them. The pictures of each client surface are kept in a folder of their own in [`probe/images`](../../probe/images): the probe's card, the client's window after some of the probe's presses, the window at the end of the probe, and the probe's showcase, at one pixel to a CSS pixel. They move to the history beside their expected file in the same way. So each row's page shows the row at every version that the harness has pinned since the probe first ran, and the results need no storage outside the repository.
