# ADR-005: A run is judged against expected results, one file per client surface

`verify` compares each client surface's record with the consumer's expected file for it, and fails on any difference: a status, a value, a client version, a check missing or new. A difference is a change of behaviour: fix it, or accept it with `verify -accept` and say in the change why the client now measures something else. Expected files are reviewed in the pull request like code.

A check's value is a fact that holds from run to run, such as which tools a view called; what varies by nature, such as how often, goes in the note, which is not compared. A check whose value still varies, as `stability` finds over repeated runs, is compared by its status alone, never accepted anew each run.

## Not chosen

- **Assertions in each scenario only**: they catch what someone thought to assert, not what a client changed.
- **Screenshots compared**: pixels move with fonts and timing, while a view's text and calls are what a server controls.
- **A pass rate**: a check that flakes is fixed or compared by status, not averaged.
