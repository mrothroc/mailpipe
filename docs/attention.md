# Consequential mail and owner attention

Retention answers whether mail should remain. Attention answers whether the owner
still needs to do something. These are separate decisions: retaining a notice
must not make it disappear from review, and reading it does not complete its task.

Start with `mailpipe attention --help`. Inspect the queue before reviewing filing
or deletion, and lead the scan report with its findings. The digest also brings
visible unresolved items forward across its ordinary date and folder filters.
A scan with no deletion candidates can still require an owner response.

## Detection and evidence

Detection is explicitly configured in the private stage configuration. The
[standalone example](../examples/attention.stages.example.json) is an opt-in
starting point; merge its stage into existing private settings rather than
replacing personal policy. Consult
[the stage definition](../internal/mailpipe/config/stages.go) and
[the attention classifier](../pkg/stage/attention.go) for its supported settings,
questions and implementation. The built-in attention stage uses the existing
model transport, account-specific processing consent and per-run cost allowance.
It assesses messages individually, including mail already kept by the allowlist.
Attention cannot be reused through sender caching.

A trusted private hook or executable can supply structured findings through the
verdict's `attention` field. The schema and validation live in
[the domain contract](../pkg/attention/attention.go) and
[the stage contract](../pkg/stage/stage.go). Mark such a stage as an attention
assessment in its private definition when its completion should gate deletion.
Private classifiers can provide more specific requested actions and deadline
extraction without modifying the public project.

The built-in detector proposes review, rather than claiming to know the exact
response the owner must submit. Its evidence is an excerpt of the original
readable message. It preserves deadline-bearing text and only normalizes an
unambiguous explicit ISO date; other wording requires review. It does not inspect
attachment contents or authenticate a sender, establish eligibility, verify links,
or turn quoted urgency into execution permission. Original mail remains the
reference for interpreting dates, timezones and legal instructions. A false
negative remains possible even when assessment completed.

## Owner decisions

Use the attention command's help for explicit owner transitions and their required
arguments. Acknowledgement means the item was seen. Snoozing defers its display,
not its protection. An elapsed deadline remains outstanding. Completion and
inapplicability are owner decisions with recorded reasons; neither a model nor a
classifier rerun may make them. The owner can explicitly reopen a prior decision.
Reading or moving mail does not settle its obligation.

Findings are associated with account-local message identity, source stage and a
stable finding key. Reruns update evidence without replacing owner state. A new
message has its own item even when its headers or sender resemble an older one.
A substantially different obligation in the same message needs a distinct key or
an explicit reopen; a classifier wording change does not silently reopen a
resolved finding. History retains both observations and owner decisions.

## Protection and completeness

Unresolved attention participates in policy composition as protective keep
verdicts and is checked again by account-bound planning and execution. Execution
rechecks after remote inspection and excludes concurrent attention-state writes
while issuing the remote operation. This is local serialization, not an atomic
transaction with the mail server. Storage errors remain visible; an uncertain
remote outcome requires reconciliation before retry.

Managed sender-rule assessment also excludes protected senders and domains.
Applying a reviewed diff rechecks protection before writing. Existing unmanaged
rules and messages filtered before sync are outside this mechanism; attention
cannot review mail it never receives.

Assessment coverage is distinct from queue size. Reports identify unassessed
Inbox messages and explicitly say when automatic detection is unconfigured.
With detection enabled, destructive plans and application refuse unassessed
messages in their scope. Queue access and owner decisions remain local and do not
require mailbox authentication or start paid calls. Existing mirrors migrate
through the normal verified-backup lifecycle; do not run an older binary against
the upgraded database.

Private findings and audit history stay in the private database. Enabling or
changing personal policy needs the owner's approval. No configuration is enabled
implicitly, and no scheduling or external notifications are introduced here.
