# Use the signed-in profile name in the embedded editor

TE ID: TE-vokof
## Status

decided

## Decision under test

How should a Datatracker account's profile name reach the person's own editor
badge and the other authorized editors' presence badges? This continues the
hosted-editor browser acceptance work in TODO gofup. [TE-niduk](TE-niduk-site-hosted-grid-editor.md)
and DI-bonub establish the editor-origin iframe. DI-vogun puts minutes access
in Datatracker, DI-sokor defines the browser handoff, and DI-mukuf scopes the
embedded session to its draft and presence.

## Assumptions and trust model

- Alice and Bob have separate Datatracker accounts and access to the same
  minutes. Carol has a chair role in another group. Datatracker displays the
  preferred profile name from its person record.
- The relay trusts a configured host to assert a label when issuing a handoff.
  The participant ID and draft capabilities continue to determine access.
  Names can collide and are descriptive text. They confer no privileges.
- Collaborators on the same draft can see the label through existing presence.
  Standalone Ex3.5 sessions may choose a local name. Older hosts and accounts
  without a usable profile name need to keep working.
- The local browser baseline used separate signed-in chair accounts. Each
  showed a self badge and a live peer badge, both labeled `Browser User`.

## Alternatives

1. Add optional `display_name` metadata to the authenticated server-to-server
   handoff. Associate it with the pending handoff in relay memory until
   redemption or expiry and return it in the redemption response. Use it for
   the current embedded session and its existing presence payload.
2. Send the name from the Datatracker browser page to the iframe using a
   message. The embedded editor would have to authenticate the parent origin,
   associate the message with the current session, and wait for it or update
   presence after startup.
3. Continue using browser-local preferences and ask each participant to pick a
   name. This keeps the current handoff but leaves the account name disconnected
   from presence.

## Scenario analysis

| Scenario | 1. Server handoff | 2. Host page message | 3. Local preference |
| --- | --- | --- | --- |
| Alice and Bob open the same minutes | Both frames get the name of the account that supplied their individual handoff before sending presence. | Both frames can get their names after the pages and embeds complete a message exchange. | Each profile starts with the browser default until someone changes it. Shared browsers can retain the previous person's label. |
| The name is missing or the relay restarts between issue and redemption | The existing document handoff can still succeed. The embed uses its generic label until it gets profile metadata from a fresh authorized handoff. | A healthy parent page can resend the label after a relay restart. A blocked or missing message requires a fallback. | The local label is available while preferences survive, with no profile refresh. |
| Bob changes his name, then reloads | A new authorized handoff reads the current profile. Other tabs update on their own renewal. | The page must refresh the user data it sends and coordinate with each frame's startup. | Bob has to update each browser separately. |
| Carol opens the workspace or an unrelated site attempts to supply a name | The existing authorization check precedes handoff creation. The relay accepts the label only along with the existing server authorization. | The existing authorization still precedes access. The frame also has to validate the parent window and origin before accepting a label. | A browser preference remains independent of the host account and permissions. |
| Datatracker and the relay update at different times | The relay must accept the optional field before Datatracker sends it because old relays reject unknown request fields. An updated relay accepts old requests. | A new host and old editor can continue to exchange handoffs; the old editor ignores the name message. Both sides need rules for missed or late updates. | Interoperability stays the same and the requested account-based label is still missing. |
| Many users share names or edit concurrently | Keep participant IDs as the presence keys. Keep a bounded amount of label metadata per pending handoff, then use the existing awareness message. | Keep participant IDs as keys and coordinate a name message for each frame. | Keep participant IDs as keys; duplicate default labels make collaborators hard to distinguish. |

## Conclusion

Recommend alternative 1. It supplies the name before the first presence update
and reuses the authenticated handoff used to open the draft. Alternative 2
remains viable if hosts need to update a label independently of handoff renewal.
Reject alternative 3 for embedded Datatracker sessions because it cannot supply
the signed-in profile name automatically.

Use the Datatracker profile's preferred name as the input. Accept it as plain
text with a bounded length, and keep it out of the launch URL, persistent
browser preferences, and durable handoff records. Apply the session label to
the editor badge, peer badge, and cursor. Use a generic label for an embedded
session without a usable name. Deploy the accepting relay first.

## Implications for TODO gofup

The implementation needs an intent entry covering the optional request and
redemption field, relay-first compatibility, and the embedded browser label.
Update the handoff and testing guides. Verify two authorized Datatracker users
in separate browser profiles on one fictional draft. Assert that each sees its
own name and the other's live badge, then reload one frame and verify both names
again. Exercise an older request without the optional field and retain the
existing unrelated-group denial check. No new PromiseGrid action or change to
the awareness payload is required.

## Decision status

locked by [DI-lifir](../../TODO/TODO-gofup-scriptable-collaborative-document-lifecycle.md#di-lifir).
