# ADR-012: The compatibility pages are made from the probe's results, kept for every client version

The probe's expected files (`probe/expected/`) are its results at the pinned client versions, and `probe/images/` holds a picture of its card as each client surface drew it, at one pixel to a CSS pixel, from a run that measured what the expected file holds. When a client's expected files move to another version, by `drift move` or by `verify -accept`, the files and pictures of the version they leave are first kept in `probe/history/`, unchanged, and the new version's pictures come from its run. A picture changes at the same version only when `clienttests images` writes it from a run that is as expected. So the results of every client version that the harness pinned stay in the repository, reviewed like the rest of it (ADR-005), and need no other storage.

The site's compatibility pages are made from those files when the site is built, by `clienttests compat` (`compat.go`): a table of the rows against the client surfaces at the pinned versions, a page for each row with its history, and a proof page for each row in each client surface. Each column names its client, version and mode. Each status is a mark and a word, and links to its proof: the check as its file holds it, linked to its lines, and the card where the card shows the row, with where on the card to look, read from the probe's page. The generator states nothing that is not in the files: no judgement of a client, and no note on a row, is written by hand. Only the introduction (`docs/compatibility/README.md`) is.

The pages are worth trusting because each value was measured in a real client without a person or an account (ADR-001) and accepted in a pull request, and a reader can follow any status to the file and the picture it comes from.

## Not chosen

- **Results or pictures kept as workflow artifacts or on another host**: artifacts expire, and what another host keeps is not reviewed with the change that made it.
- **A table written by hand**: it drifts from the files, and a judgement in it cannot be traced to a run.
- **The pages committed to the repository**: they would be a second copy of the files, which every pin move must remember to update.
- **A new picture with every accepted run**: pixels differ from run to run, so the repository would grow with each change that touches the probe, not with each client version.
