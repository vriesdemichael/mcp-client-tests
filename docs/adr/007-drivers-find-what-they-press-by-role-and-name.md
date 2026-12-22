# ADR-007: Drivers find what they press by role and name

A driver finds a button, a field or a view by its accessible role and name. It reads them through the accessibility tree for Claude Desktop, which refuses a debugging port, and through the page for the clients it reaches over a debugging port. A client that names its controls only for a screen reader runs with its screen reader support turned on. A terminal has no roles, so its driver reads the text that the client writes for a screen reader, finds its targets there by their words, and keeps that text where another driver keeps a screenshot and the tree. A client's layout file names the driver's targets for one client version. When a release moves a target, the run fails and names the step, with a screenshot and the tree. Calibrate mode keeps both for every step, so the layout file can be repaired from them.

A view's text is read the same way, so a run checks what a view drew, not only that the view was sent.

## Not chosen

- **Screen positions**: they move with every release, and a click at a position cannot read the view it lands on.
- **CSS selectors and DOM paths**: class names and markup change between releases even when the control a person sees stays the same.
- **OCR**: it reads too little of a view to rely on.
- **A vision model**: a model in the loop again, paid per run.
