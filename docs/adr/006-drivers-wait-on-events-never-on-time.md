# ADR-006: Drivers wait on events, never on a fixed time

A driver waits for something to happen: the model's answer, a call the view makes, the server answering a method, the server's traffic pausing after a step so a view's own calls fall inside the scenario. Every wait has a deadline, and a deadline passed fails the step, naming what never happened. When a client is known to lose an input, the driver may send that input again a few times before the step fails. Each such input is listed among the assumptions.

A fixed wait stays only where a client's interface offers nothing to wait on, before a step and never between a view and what is recorded of it, and it is listed among the assumptions (ADR-010).

## Not chosen

- **Fixed sleeps**: one too short on a slow runner cuts a view off, one too long slows every run, and either makes the record depend on timing.
