# ADR-005: A run is judged against expected results, one file per client surface

A client surface is one place in a client where a conversation runs, such as VS Code's chat view or its Agents Window, or Claude Desktop's Chat or its Code tab. `verify` compares the record of each client surface with the consumer's expected file for that surface. It fails on any difference: a status, a value, a client version, the mode the client ran in where the file names one, or a check that is missing or new. The mode is part of the result, because a signed-in mode of the same client can measure otherwise. A difference is a change of behaviour. Fix it, or accept it with `verify -accept` and say in the change why the measurement changed. Expected files are reviewed in the pull request like code.

A check's value is a fact that holds from run to run, such as which tools a view called. What varies by nature, such as how often a view called them, goes in the check's note, which is not compared. The expected file keeps the note beside its row, because it is where the record says why a row fails, and a reviewer reads the file and not the run. So the file holds the reason that the record gives now: accepting a run writes a note that the file lacks and rewrites one whose words changed, and `verify` names each such note without failing. A note that differs only in its numbers stays, because those vary from run to run and would bury the rows that changed. A check whose value still varies, as `stability` finds over repeated runs, is compared by its status alone and is never accepted anew for each run.

## Not chosen

- **Assertions in each scenario only**: they catch what someone thought to assert, not what a client changed.
- **Screenshots compared**: pixels move with fonts and timing, while a view's text and calls are what a server controls.
- **A pass rate**: an average hides a check that fails some of the time. A check whose status varies between runs is fixed instead.
