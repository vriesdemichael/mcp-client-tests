# ADR-007: Drivers find what they press by role and name

A driver finds a button, a field or a view by its accessible role and name: through the accessibility tree for Claude Desktop, which refuses a debugging port, and through the page for the clients it reaches over one. A client's layout file names its targets per client version. When a release moves one, the run fails naming the step, with a screenshot and the tree, and calibrate mode keeps both for every step so the file can be repaired from them.

A view's text is read the same way, so a run checks what a view drew, not only that it was sent.

## Not chosen

- **Screen positions**: they move with every release, and a click at a position cannot read the view it lands on.
- **OCR**: it reads too little of a view to rely on.
- **A vision model**: a model in the loop again, paid per run.
