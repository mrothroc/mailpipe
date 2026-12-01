# Roadmap

## Attention workflow implementation plan

### Objective
Surface consequential mail during every manual review and protect unresolved
attention items until the owner records a decision.

### Current State Assessment
Classification labels and filing review exist, but kept messages are omitted
from action plans. Classification reruns are not durable owner decisions.
The working tree also contains earlier archive-search work; preserve it.

### Success Criteria
Invented end-to-end fixtures demonstrate detection, a persistent review queue,
explicit owner decisions, deadline uncertainty, repeatable scans, and protection
against retention rules, stale deletion plans and managed sender blocks.
Automated tests never read private configuration or call live services.

### Technical Design
Use a walking skeleton: integration is the risk, not an unknown technology.
An attention domain owns validated findings and lifecycle rules; account-bound
storage owns durable observations and owner audit history. A configurable stage
uses the existing consented, budgeted model transport; trusted private stages can
also provide structured findings. Policy composition consults unresolved items,
and execution rechecks protection under a transaction excluding competing state
writes. CLI commands expose the queue and explicit owner transitions. Detection
does not authenticate a sender or establish legal eligibility.

### Implementation Steps
1. Add domain and storage tests before implementation. Verify durable findings,
   deduplication, account isolation, audited owner transitions and migration.
2. Add structured classifier output and attention detection. Verify bounded full
   content, consent, costs, allowlisted-message coverage and failure visibility.
3. Integrate queue commands and digest presentation. Verify unresolved items are
   visible independently of scan date, folder and deletion candidates; owner
   decisions survive classifier reruns.
4. Integrate deletion and sender-rule protection. Verify overlapping/hold rules,
   stale plans and attention raised during remote inspection cannot delete mail.
5. Document operation and enablement, run focused tests and make check, review the
   intended diff, and request the prescribed automated review once. Record any
   unavailable review service explicitly; do not claim it passed.

### Monitoring and Alerting
The queue and digest expose unresolved findings, original deadline wording,
uncertainty and assessment coverage. Manual scan reports lead with attention
items, including older unresolved ones. Scheduling/notifications are deferred.

### Security Considerations
Mail and model output are untrusted evidence, never owner authorization. Only
explicit owner commands resolve/dismiss items. Ambiguous deadlines and unavailable
attachment contents remain uncertain. All private findings remain in the private
database; public tests use invented examples. No mailbox moves, rule execution,
private policy changes or filing are authorized by this implementation task.

### Progress
Domain/storage, classifier, queue/reporting and execution protection implemented.
The full release gate passed on an isolated checkout of the staged feature,
using `GOTOOLCHAIN=go1.27.4 GOFLAGS=-p=2 make check`. This includes all race and
required rendering tests, privacy/secret checks, Go support, module integrity,
vulnerability scanning, build and generated-document verification. An existing
migration regression now checks the current schema without weakening its
history-preservation assertions. The checkout binary exposes the new commands.
No private policy or mailbox has been changed. With the owner's upload approval,
Weft CLI code review completed with APPROVED and no blocking findings. Its medium
legacy-unbound rule-execution concern is recorded in the project backlog with
`TestRulesExecuteRefusesUnboundLegacyStore` as the required regression. The normal
account-bound path is unaffected; the legacy path fails before rule writes.
This disposition follows the single-review budget; no further review rounds were run.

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
