# Continuing provider development

Start with [provider setup](providers.md) for the current user-facing scope and
`mailpipe account capabilities` for the configured adapter. This guide explains
where to continue implementation; it does not authorize access to any mailbox.
Use a separate private configuration, database and output directory for each
development account. Never copy another user's credentials, policies or mail.

## Read before designing

- [Provider contracts](adr/0001-provider-neutral-mailbox-contracts.md): account
  identity, message identity, membership and optional mutation capabilities.
- [Account-bound storage](adr/0002-account-bound-storage.md) and
  [Graph integration](adr/0003-graph-provider-integration.md): preserving local
  message numbers, reviewed preconditions and action audit history.
- [Read-only IMAP](adr/0004-read-only-imap.md),
  [complete content](adr/0005-bounded-imap-content.md) and
  [Yahoo setup](adr/0006-yahoo-read-only-setup.md): configured-principal identity,
  UIDVALIDITY, whole-pass publication, credential lifecycle and processing consent.
- [Attention](attention.md), [policy](policy.md) and [operations](operations.md):
  classifier evidence is separate from owner approval and unresolved obligations
  protect messages at planning and execution time.

These ADRs record accepted boundaries, not an approved design for writable Yahoo
or Gmail. Record a new ADR for a changed boundary; do not silently rewrite earlier
decisions to imply that a new design was already approved.

## Ownership in the implementation

Protocol and authentication belong in adapters such as `pkg/imapmail`,
`pkg/imapauth`, `pkg/graphmail` and `pkg/msauth`. Shared identity and optional
capability contracts live in `pkg/mailbox`; persistence and reviewed authority
live in `pkg/store`. Keep classification in `pkg/stage`, decisions in
`pkg/policy`, and execution/auditing in `pkg/apply` and `pkg/rules`.

The CLI composes these layers through `Deps`, `lazyProvider` and `commandStore`.
Read [CLI development](cli-development.md), then `provider.go`, `yahoo_sync.go`
and `auth_setup.go` in `internal/mailpipe/cli`. Find the current execution guards
with `rg 'pilotGuard|TrashCapability|NativeRuleCapability' internal pkg` before
changing dispatch. Removing a guard alone does not implement a capability.

## Next Yahoo increment

Design and test one reviewed end-to-end capability at a time. Recoverable trash
is a useful first slice: define the required server evidence, exact source and
destination, supported protocol capabilities, post-move identity proof and
reconciliation after an uncertain outcome. Inspect the actual server's advertised
capabilities rather than assuming an IMAP extension exists. Never substitute
sequence numbers, matching headers or content for identity evidence, and never
use broad expunge to implement a single-message action.

PDF filing is a separate local capability: reuse complete MIME retrieval,
sanitization, the existing renderer and safe file publication. Decide which
current provider guard must change without weakening mailbox mutation guards.
Only verified saves may record `filing:saved`; raw extraction is not filing.

Separate scan-time policy from server-installed filters. Document how a provider
represents each capability, unsupported conditions and verification of installed
rules before claiming parity. Do not promise server-side rules through ordinary
IMAP without an independently verified supported mechanism.

## Gmail design work

Review current Google OAuth, consent, restricted-scope and API requirements
before choosing an integration. Specify account continuity, token isolation,
message identity and many-to-many label membership, incremental history recovery,
recoverable trash and filter semantics. Reuse shared contracts and storage rather
than mapping every label change to a new message or creating another action
history. Propose contract changes only when a concrete provider requirement needs
them. Yahoo's configured-principal proof must not silently become Gmail's OAuth
identity proof.

## Verification and handoff

Start with `internal/mailpipe/cli/yahoo_test.go` and `yahoo_server_test.go`, the
tests in `pkg/imapmail` and `pkg/imapauth`, and the shared mailbox/store/apply
contract tests. `attachment_filing_acceptance_test.go` shows the complete local
extraction/filing path and its unsupported-provider controls. Add failing tests
for the next capability before implementation, including stale identities,
UIDVALIDITY changes, partial or uncertain moves, wrong accounts, missing
capabilities, attention protection and explicit execution checks as relevant.
Keep the Microsoft 365 regressions running when changing shared dispatch.

Use invented fixtures and scripted local servers. Live acceptance requires the
account owner's separate approval and private artifacts outside the repo; tests
must not read an existing `~/mail` directory. Follow [development](development.md)
for the full release gate and [releases](releases.md) when publication is wanted.
Leave a branch/commit, exact commands and results, unresolved design questions
and private-artifact locations in the handoff; do not commit those artifacts.
