# ADR-012: The compatibility pages are made from the probe's results, kept for every client version

The probe's expected files (`probe/expected/`) are its results at the pinned client versions. When a client's expected files move to another version, by `drift move` or by `verify -accept`, the files of the version they leave are first kept in `probe/history/`, unchanged. So the results of every client version that the harness pinned stay in the repository, reviewed like the rest of it (ADR-005), and need no other storage.

The site's compatibility pages are made from those files when the site is built, by `clienttests compat` (`compat.go`): a table of the rows against the client surfaces at the pinned versions, and a page for each row with its history. Each column names its client, version and mode. Each status is a mark and a word, and links to its lines in the file it comes from. The generator states nothing that is not in the files: no judgement of a client, and no note on a row, is written by hand. Only the introduction (`docs/compatibility/README.md`) is.

The pages are worth trusting because each value was measured in a real client without a person or an account (ADR-001) and accepted in a pull request, and a reader can follow any cell to that file.

## Not chosen

- **Results kept as workflow artifacts or on another host**: artifacts expire, and what another host keeps is not reviewed with the change that made it.
- **A table written by hand**: it drifts from the files, and a judgement in it cannot be traced to a run.
- **The pages committed to the repository**: they would be a second copy of the files, which every pin move must remember to update.
