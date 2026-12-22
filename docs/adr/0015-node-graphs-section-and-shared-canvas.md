# Node Graphs builds the graph; Workflows runs Probes on a saved one

[Issue #202](https://github.com/BasuruK/goldfin/issues/202) added a standalone **Node Graphs** section for wiring nodes and saving the result. [ADR 0014](0014-v1-is-a-workflow-playground-without-scoring.md) still describes a **Workflow** as the directed acyclic graph an operator runs over one Document. The product now splits *building* that graph from *running* it: graph editing moved out of the Workflows screen so each surface can stay focused. This ADR records how that split is stored, validated, shared in code, and named.

## Decisions

- **Section split.** **Node Graphs** (`/graphs`) owns graph building: the list of saved graphs, the editor with autosave, drag/connect/delete and input wiring on the canvas, and the node side panel for name, Connector, model, Prompt, and removal. **Workflows** keeps choosing a saved graph (URL-driven), showing a read-only canvas with per-node Probe status, document upload, Probe execution, and result inspection. Neither surface duplicates the other's job.
- **Position storage.** Optional `position?: { x, y }` lives on each node inside the existing `workflows` table JSON. No new table and no migration. Older saved graphs without positions stay valid. **Workflows** loads them through `draftFromSaved` with `draft.nodes[].position` still absent; **GraphCanvas** calls `seedMissingPositions` at render time so the read-only canvas still lays out. **Node Graphs** seeds missing positions into the editor draft on load (`seedMissingPositions(draftFromSaved(...))`), so the next successful autosave persists them.
- **Saveable empty graphs.** `workflow.Validate` accepts a graph with zero nodes so an operator can create a shell and fill it later. Execution-order validation and Probe runs still refuse an empty graph: there is nothing to run.
- **Shared graph model and canvas.** Shared modules directly under `src/lib/` import no surface package: `graph-model` (types, edges from `inputNodeIds`, cycle detection, layered layout), `graph-connection` (connection legality), and the Svelte Flow canvas in `GraphCanvas` with `GraphNodeCard` (graph nodes to flow nodes). Saved-graph-to-draft conversion (`draftFromSaved`) lives in the Workflows surface module `workflows/api.ts`; Node Graphs imports it through that allowed `api.ts` boundary ([`AGENTS.md`](../../AGENTS.md)). Both surfaces render the same graph with the shared canvas and helpers.
- **Naming tension.** The glossary prefers **Workflow** and marks **Graph** as a word to avoid for a user-built graph, while the UI section is labelled **Node Graph** because it is about building the graph structure. Domain names, API paths, the `workflows` table, and Go packages keep **Workflow** for now; a rename is deliberately deferred rather than left accidental.

## Invariants unchanged

- A node still carries only a **Connector** reference (plus Prompt and model ids where applicable). No **Credential** reaches a node or a saved graph ([ADR 0005](0005-credential-handling.md), [ADR 0013](0013-walking-skeleton-synchronous-saves.md)).
- Canvas positions are editor configuration, not execution data. What is kept about a **Probe** is set by the 2026-12-22 amendment to [ADR 0014](0014-v1-is-a-workflow-playground-without-scoring.md).

## Deferred

| Deferred | Until |
|---|---|
| Rename domain/API/DB from Workflow to a graph term that matches the Node Graphs UI | A breaking rename is worth the migration and doc churn, or glossary and product language align on one user-facing name. |

## Consequences

- **Two routes, one renderer.** Adding a graph concern (layout rule, edge rule, card chrome) belongs in `src/lib/` once; Node Graphs and Workflows pick read-only or editable behaviour at the route layer.
- **Save vs run validation differ on purpose.** The API can persist an empty graph; the Workflows Probe path and `ExecutionOrder` keep the "add a node before running" guard.
- **Future readers see the name mismatch on purpose.** Code and schema say Workflow; the nav says Node Graphs. This ADR is the anchor until a rename ADR supersedes it.