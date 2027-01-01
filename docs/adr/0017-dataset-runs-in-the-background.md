# A Dataset Run executes in the background inside the `api`, and Document bytes live in RustFS

This starts v2. It amends [ADR 0010](0010-go-api-postgres-three-containers.md), [ADR 0014](0014-v1-is-a-workflow-playground-without-scoring.md) and [ADR 0016](0016-workflow-operations.md).

An operator can test a Workflow on one uploaded Document at a time. They need to keep a set of Documents, run all of them
through a Workflow, and read each result. The first slice does only that: no Ground truth, Fields, scoring or Comparison.

## Decisions

- **Document bytes live in RustFS**, as [issue #2](https://github.com/BasuruK/goldfin/issues/2) decided. It is the third
  service in the deployment, beside `api` and Postgres. Goldfin does not encrypt the bytes; the host's storage does. Names, sizes and
  results stay in Postgres. Postgres `bytea` was rejected: a full Dataset can reach 6 GB, which would dominate every backup.
- **A Dataset holds up to 200 Documents of up to 30 MB**: PDF, JPEG, PNG, DOCX, XLSX or plain text. XLSX is accepted only
  once both OCR providers have been shown to read it.
- **A Dataset node is the Document source of a graph**, in place of a File node, never beside one. It names one Dataset. Each
  Document goes through the graph independently and produces its own result.
- **A Run executes in the background, in the `api` process.** One request cannot stay open for 200 Documents. The `worker`
  container's trigger in [ADR 0013](0013-walking-skeleton-synchronous-saves.md) is a Run that must survive an `api` deploy, and this one need not:
  a restart keeps finished results and marks the Run interrupted. A Document caught midway becomes `failed` with
  that reason, and one not yet reached stays `pending`. The Run is not resumed.
- **At most 4 Documents execute at once across all Runs**, and a Workflow has at most one Run in progress. A Document's nodes
  still execute in order.
- **One Document failing never stops the others.** There is no "retry failed" action
  ([ADR 0008](0008-a-re-attempt-is-a-new-run.md)).
- **Retrying a rate limit is a choice on the Dataset node, on by default.** When on, a refused call waits as the provider asks
  and is sent again unchanged, within that node's time budget. When off, that Document fails. This is not the rescue
  [ADR 0003](0003-goldfin-does-not-rescue-the-model.md) forbids: the provider returned no answer, so there is nothing to
  rescue. A malformed or cut-off answer is still never retried. Probes do not retry.
- **Every Run is kept until the operator deletes it or its Workflow.** A Run copies its Document list, graph, Prompt text and
  Connector definitions at the start, with `{{credential}}` still a placeholder. Connectors are resolved once, at the start, so
  an edit cannot change a Run in progress.
- **The copy leaves out what the code fixes.** [ADR 0008](0008-a-re-attempt-is-a-new-run.md) also asks for each Connector's body
  template, response path and Credential generation. The first two are fixed in code per provider and API mode, so they are not
  recorded; a change to the request a provider client sends must raise the copy's `formatVersion`. Credential generations do not
  exist, so the Credential's label and the time it was set stand in for one.
- **Deleting a Document erases its bytes.** Past Runs, and a Workflow's latest Probe, keep its name and extracted text. A
  Dataset named by a graph, and anything an active Run uses, cannot be deleted.

## Reversed from issue #2

Each earlier rule protects a score, and nothing is scored yet.

| Earlier rule | Now | Comes back when |
|---|---|---|
| A Document is a PDF or image, so OCR always runs | Plain text is accepted, as in the File node. A Document that does not suit the graph fails with a reason. | Coverage or Attribution is computed over a Dataset. |
| A filename identifies a Document in its Dataset | Each Document has its own ID, and names may repeat. | A Manifest is ingested. It joins on filename, so it must refuse or resolve repeated names. |
| A Run points at an immutable Dataset version | A Dataset is edited in place, and a Run copies its Document list. | Ground truth is stored, or Runs are compared. |

## Consequences

- **Two Runs of one Dataset may cover different Documents.** Each Run shows its own count and list.
- **A Run cannot be reproduced after a Document is deleted.** Its results remain, but its input does not.
- **Deleting a sensitive Document does not erase the text extracted from it.** The operator must also delete every Run that
  used it, and clear any saved Probe of it by probing another Document on that Workflow or deleting the Workflow.
- **The `api` holds decrypted Credentials in memory for the length of a Run**, not of one request. They are never written with
  the Run.
- **One more service to back up.** Postgres and RustFS are backed up separately and can disagree after a restore.
