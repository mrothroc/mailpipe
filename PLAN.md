# Roadmap

## Attention, archive and provider handoff publication

### Objective
Publish the approved attention and archive features and leave a clear provider-development handoff.

### Current State Assessment
Attention is pushed in draft PR #25; its clean-runner CI lacks an isolated policy fixture. Archive preview is tested but uncommitted. Yahoo is a released read-only pilot; Gmail remains future work.

### Success Criteria
The CLI regression passes without private settings, the complete release gate and GitHub CI pass on the published source, archive changes are reviewed and committed, and the handoff guide identifies contracts and unimplemented work. The tag, source archive and Homebrew formula agree.

### Technical Design
Finish this existing walking skeleton without expanding provider scope. Isolate test-owned configuration rather than relying on the developer's home directory. Keep archive reads outside the actionable mirror. Document implementation entry points and decisions still needed for writable providers.

### Implementation Steps
1. Add a failing isolation regression, supply invented test policy and isolate default private paths; run focused CLI regressions.
2. Review the archive source and public fixtures, add a modular provider handoff guide, and run the full release gate.
3. Run one automated review for the newly published archive/isolation changes, disposition findings, commit and push only intended files.
4. Verify CI, merge the approved PR, tag the merged source, verify its archive, update the existing tap and verify its checks.

### Monitoring and Alerting
Use focused regression output, make check, PR checks and formula tests as evidence. Record incomplete checks explicitly.

### Security Considerations
No private configuration, mail, reports or credentials enter source/review artifacts. Tests use invented data and isolated paths. Archive authentication remains explicit and account-pinned. No live mailbox operations or private policy changes are part of publication.

mailpipe separates mailbox synchronisation, classification, user policy and reviewed actions. Personal operational notes and deployment history belong outside this repository.

## Implemented capabilities

- Microsoft 365 device-code authentication with credentials in the macOS Keychain.
- Incremental Microsoft Graph synchronisation into account/provider-bound SQLite.
- Provider-neutral identity, membership, sync lifecycle and capability contracts.
- Read-only Yahoo IMAP setup, complete sync/content and per-account processing consent.
- Built-in stages and explicitly configured external classifiers.
- Optional recipient-address filtering for users who configure it.
- Private classifier hooks with scoped MIME access and bounded run costs.
- User-configured retention, sender rules and numbered action plans.
- Server-side managed blocking and junk rules.
- Template matching, review queues and PDF filing with complete inline images.
- MIME attachment listing and selected local extraction; one-off filing without templates.
- Structured CLI output and resumable operations.
- Owner-reviewed Graph history reconciliation for unavailable references with
  complete read evidence and verified live anchors; preserved local identities
  and audit history. See [reconciliation](docs/graph-reconciliation.md).

See [architecture](docs/architecture.md), [stages](docs/stages.md), [attention](docs/attention.md), [hooks](docs/hooks.md), [policy](docs/policy.md), [filing](docs/filing.md) and [operations](docs/operations.md).

## Future work

- Additional reviewed evidence policies for all-unavailable or ambiguous Graph
  histories; current reconciliation deliberately refuses those cases.
- Writable Yahoo actions and server-policy parity, with explicit capabilities.
- Gmail integration; no Gmail adapter is currently implemented.
- Optional scheduling with explicit execution and review policies.
- Alternative deployment targets and credential stores.
- Further adversarial evaluation of model-dependent classifiers.

## Public repository boundary

Examples and tests use invented data. Private senders, recipient addresses, vendors, folder structures, retention choices, classifier implementations and live-run reports are not part of the public project. Git history must receive a separate publication review; cleaning the current tree does not clean previous commits.
