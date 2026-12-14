# Built-in operations and Display results

This amends [ADR 0014](0014-v1-is-a-workflow-playground-without-scoring.md) and [ADR 0015](0015-node-graphs-section-and-shared-canvas.md). A Workflow can include local operations alongside Connector nodes.

- A Connector node keeps its original shape. An LLM may declare an expected output format for sample checks and wiring. The declaration never changes the Prompt or request. [ADR 0003](0003-goldfin-does-not-rescue-the-model.md) still applies.
- A TOON → JSON node takes one declared TOON input. Conversion runs locally in the API. A malformed response stops the Probe. A cut-off response retains its original text and stop reason.
- A Display is a terminal node with one input, a positive number unique in the Workflow, and an active switch. The editor assigns the next number above the current maximum. Removing a Display leaves surviving numbers unchanged. Workflows shows active outputs in ascending numeric order. Switching a Display off hides its result and leaves upstream execution unchanged.
- Without Displays, Workflows retains the per-node viewer. With Displays, the API returns only active Display text by default and retains node timing and status for diagnosis.
- Workflows requests intermediate outputs with `Goldfin-Node-Outputs: true` on each Probe. In the Workflow graph, **View status** opens a side drawer with the node’s status and raw output or error. The operator can inspect replies preceding a failed conversion without repeating the Probe. Inactive Displays return no text. Outputs stay in memory for the current Probe.
- Each target can store port sides keyed by the upstream node ID. Missing sides default to bottom → top. Operations and port settings use the existing Workflow JSON.
- Sample checks use simulated Connector responses. TOON samples use the same API converter as a Probe. Neither samples nor check results are persisted. A passing check cannot establish provider availability or predict what a Prompt will return.
