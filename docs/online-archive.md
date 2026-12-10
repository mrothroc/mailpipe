# Searching an Exchange Online Archive

The `archive` command uses the Microsoft Graph **beta preview** API for a work or
school account's Online Archive, including autoexpanded archive content. This is
separate from the primary mailbox's ordinary `Archive` folder. Microsoft does
not support beta APIs for production applications; availability and behavior can
change. This opt-in reader does not change the API version of normal operations.

## Access

Use the same private configuration as your account-bound mirror. Archive reads
require a configured immutable Graph account and verify the authenticated subject
against it before discovery. Every token acquisition stays pinned to that subject.
There is no arbitrary user or mailbox selector.

The app registration needs delegated `Mail.Read` for message content and
`User.Read.All` for Exchange settings discovery. The latter is directory-wide
profile-read permission, **not** permission to read other users' email, and
requires administrator consent. Normal mailpipe sign-in does not request it.
Review and grant these permissions in your own Entra tenant before opting in:

```sh
mailpipe auth login --archive
mailpipe archive info --json
```

This explicit login requests the preview scopes through the existing device-code
flow and Keychain cache. It does not edit app-registration permissions, grant
administrator consent, or modify private policy. A denied/missing permission gives
the archive login hint; it does not prove the archive is empty. A successful
settings response without an archive ID reports that no archive was returned;
mailpipe never guesses an ID or falls back to searching the primary mailbox.
Yahoo and personal Microsoft accounts are not supported by this command.

## Search and read

Pass one or more literal terms; a match on **any** term includes the message.
Matching ignores case and checks the sender name/address, To recipients, subject
and full text body. For example:

```sh
mailpipe archive search 'project ledger' 'legacy exchange' --json
mailpipe archive show '<archive_id>' '<folder_id>' '<message_id>' --json
```

Search walks all discovered top-level and nested folders, including hidden ones,
and every returned message page. It downloads text bodies to match locally; terms
are never interpreted as OData or KQL. It does not search attachment contents,
BCC/CC fields, recoverable/purged items outside the returned folder hierarchy, or
local PST files. Search results contain metadata; `show` separately reads a full
message body. IDs come from the search result and are opaque: quote them as data,
never construct shell commands from email content.

For a faster indexed search, add `--indexed`:

```sh
mailpipe archive search ledger legacy --indexed --json
```

This asks Microsoft's keyword index for candidates in the archive mailbox message collection and verifies
those candidates against the full text. The index searches From, Subject and
Body, with Microsoft's keyword semantics; it can miss literal substrings and
To-only matches. It is not an exhaustive inventory. Each term query fails
as incomplete if it reaches Microsoft's 1,000-result cap; narrow the terms or
use the default exhaustive mode. Unsupported preview search requests surface as
errors instead of falling back to the primary mailbox. The summary counts candidates and their parent folders in indexed mode, rather
than an inventory of all archived mail. Coverage depends on Microsoft's index and
the preview mailbox collection; use exhaustive mode when establishing absence.

This can take substantial time and bandwidth for a large archive. There is no
model call or model charge. Cancellation, failed reads, incomplete text, repeated
pages, or a safety bound fail the command without publishing partial matches.
`--max-pages` and `--max-matches` bound enumeration, while the shared `--limit`
controls only output overflow. Check current help for defaults and accepted ranges.
The completion summary reports folders, messages, pages and matches; enumeration
is not a transactionally consistent snapshot while the mailbox changes.

Results use archive/folder/message IDs, **not** Inbox-local `n` numbers. They are
not imported into SQLite, classified, filed, moved, or included in deletion plans.
Reading does not mark messages read. Output is private mail: keep reports and
overflow files outside the repository. The existing Graph transport validates
same-origin paging/redirect URLs before forwarding credentials, handles the
preview's HTTP 308 redirects and enforces finite response limits. Oversized pages
fail rather than silently truncating message text.

## References

- [Archive mail API preview and discovery permissions](https://learn.microsoft.com/en-us/graph/archive-mailbox-mail-api)
- [Exchange settings](https://learn.microsoft.com/en-us/graph/api/usersettings-list-exchange?view=graph-rest-beta)
- [Message listing and pagination](https://learn.microsoft.com/en-us/graph/api/user-list-messages?view=graph-rest-beta)
- [Hidden and nested folders](https://learn.microsoft.com/en-us/graph/api/mailfolder-list-childfolders?view=graph-rest-beta)

- [Microsoft message-search semantics and result cap](https://learn.microsoft.com/en-us/graph/search-query-parameter)
