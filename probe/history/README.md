# The probe's history

This folder keeps the probe's results at the client versions that the harness pinned before. The results at the pinned versions are the expected files in [`../expected`](../expected). When a client's pin moves to another version, the expected files of that client move with it, and the files of the version they leave are kept here first, as they were. So are the pictures of each client surface in [`../images`](../images).

The layout is `<client>/<version>/<client>-<surface>.json`, such as `vscode/1.149.0/vscode-chat.json`, with the surface's pictures beside it in `<client>-<surface>/`, as `../images` keeps them. A file here is an expected file or a picture, unchanged, so a version's folder can be given to `verify -expected` like `expected/`.

No file of results here is written by hand. Two commands keep the history, because each moves an expected file to another client version:

- `drift move`, which the drift check runs when it moves a pin ([docs/agents/releases.md](../../docs/agents/releases.md#how-the-pins-move)).
- `verify -accept`, when it accepts a run of another client version than the expected file holds, as after `pins set` ([docs/agents/running.md](../../docs/agents/running.md#accepting-a-change)).

Both keep a history only in a consumer folder that has a `history/` folder beside `expected/`, as this one.

The site's compatibility pages are made from this folder and `../expected` when the site is built ([docs/compatibility/README.md](../../docs/compatibility/README.md)).
