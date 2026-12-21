# Scope Datatracker collaboration to its owning minutes

TE ID: TE-duful
## Status

decided

## Decision under test

What should authorize each Datatracker import, open, list, freeze, and export request for a minutes record, and what should happen when more than one session presents those minutes?

This analyzes a Datatracker follow-up to TODO gofup and the browser handoff in TODO sokor. DI-gofup assigns authorization to Datatracker. DI-sokor binds the resulting browser handoff to the selected editor document and participant. This thought experiment covers the Datatracker access check before those operations. It uses the existing document and handoff contracts.

## Assumptions and trust model

- Datatracker owns the authenticated user, role assignments, minutes document group, and session links. The caller supplies the minutes identity through the route. A route parameter alone grants no authority.
- Datatracker stores one live editor mapping per minutes document. Several sessions may present that same document. The normal minutes upload sets the document group from the session and can share a revision among sessions of that group in the same meeting.
- Alice chairs the owning working group. Bob has the same configured role in another working group. Carol holds a centrally assigned role such as Secretariat. Dave has no role allowed for the action.
- The scope includes browser handoff issuance, local snapshot listing, and server-to-server lifecycle calls. An authorized browser session can continue using already issued editor capabilities until expiry. Immediate revocation would need a separate contract.
- In the isolated test, the editor was mocked and the real Django routes and database were used. Alice passed all five actions, Dave was denied all five, and Bob passed all five. This establishes the current Datatracker authorization behavior under the tested WG Chair configuration.

## Alternatives

- **A. Use the minutes document's owning group.** Require an existing owning group and at least one eligible linked session, with linked sessions agreeing on the owning group and meeting. Use the same validated scope for source selection and all five authorization checks. For a group-scoped role, check the role assignment in that group. Explicitly configured organization-wide roles can be evaluated for the action across groups if that policy is approved.
- **B. Persist an authoritative session for collaboration.** Bind each collaboration workflow to one explicitly selected session. Check that session's group and action authority on every request. Define how authorized operators choose a session for legacy mappings, and rebind a workflow if its session goes away. Validate that the selected session owns or presents the minutes.
- **C. Derive access from any linked session.** Admit a caller if any attached session qualifies them for the action. This handles shared sessions without an owner-selection step. Linking a session changes who may access the same shared draft and prior reviewed exports.
- **D. Keep only the configured role-name check.** This preserves the existing deployment configuration and performs no object-specific authorization. The isolated regression shows that it admits a chair from an unrelated group.

## Scenario analysis

| Scenario | A. Owning group and consistent links | B. Authoritative session | C. Any linked session | D. Role name only |
| --- | --- | --- | --- | --- |
| Alice and Bob each chair a different group. Carol has a central role. | Alice can perform configured actions. Bob is denied. Carol's permissions come from an explicit central role rule. | Same result when the bound session belongs to Alice's group. | Same result while only Alice's group's sessions are linked. | Both chairs qualify wherever WG Chair is enabled. |
| One record is shown in two sessions of the same group and meeting. | Both links resolve to the same owner and the same meeting source. No new mapping is needed. | One link must be selected and maintained even though both share the same owner. | Either link admits the same eligible people. | Sharing links has no effect on admission. |
| A partial update leaves no link, or an inconsistent link points to Bob's group or another meeting. | Deny collaborator access while the inconsistent attachment is investigated. This avoids treating whichever link sorts first as authoritative. | Deny if the bound link disappeared or no longer meets the ownership rule. The owner of the binding must reconcile it. Other inconsistent links need an explicit policy. | A Bob-group link can grant Bob access to the existing shared document and snapshots. | Even an inconsistent attachment creates no object-level permission barrier. |
| Alice requests an operation while an organizer changes links or revokes her role. | Check current records before contacting the editor. Define the result of a change during an in-flight request. Future requests use the later state. | Also coordinate any rebind with concurrent import attempts and preserve the retry key and mapping. | A link change can move authority between groups during retries. All parties still refer to one editor document. | Revoking one group role can still leave the action enabled through the same role in another group. |
| Existing mappings, deployment upgrades, and a future cross-group meeting. | Existing mappings with coherent ownership need no migration. Cases with ambiguous legacy links need reconciliation. Use the corrected rule on all Datatracker instances serving collaboration. A future cross-group sharing feature needs an explicit decision. | Introduces session binding and a backfill or lazy selection step. Future per-session policy becomes explicit, with additional obligations for old and new instances serving requests together. | Easy to introduce without a schema migration, but attachment maintenance acquires authorization consequences and old mappings may broaden automatically. | Easy to operate as configured, with the demonstrated unrelated-group access. |
| Workload grows across many meetings and sessions. | Resolve one minutes record and its session ownership facts, then query the relevant role. Most records share only a few links. | One bound-session lookup on each request, along with the storage, backfill, and operator work for bindings. | Needs to evaluate or query the union of permissions across linked sessions. Operations staff must track the authorization effect of attachment changes. | Cheapest lookup with no document-level access control. |

### Role and cutoff decisions exposed by A or B

Using the action's current role check and separately checking generic materials management is easy to wire up. Those checks can be satisfied by different assignments. For example, Bob might be chair in one group and hold only a materials-delegate role in Alice's group. If the action requires a chair in the target group, combining his two assignments would admit him anyway. Evaluating each configured local role inside the owning group binds both conditions to the same assignment. The existing group-scoped role machinery can support local role checks, and the role representation must be chosen because existing action settings use standard Datatracker display labels.

Datatracker's ordinary minutes upload separately checks materials cutoffs and inactive sessions. The collaborative actions span live edits and review after the meeting. A permissions decision must explicitly determine whether any such restrictions carry over to collaboration and distinguish them from the existing public publication workflow.

### Conclusions

Reject D because the regression demonstrates unrestricted cross-group use of configured group roles. Reject C for this scope because an attachment can silently grant access to an existing shared draft and its prior snapshots. A and B survive. Recommend A for the existing group-owned, session-linked minutes workflow. B is appropriate if a session needs an authorization policy distinct from other sessions in the same group or if explicit cross-group sharing becomes a requirement.

## Implications and future work

- TODO gofup supplies the generic editor lifecycle. The follow-up belongs in Datatracker's collaboration views, configuration, and regression tests. The editor's generic APIs, node replication, and DI-sokor handoff mechanics continue to apply.
- Specify the authority source, treatment of missing or conflicting links, role vocabulary and configured central exceptions, and cutoff behavior before code changes.
- Regression coverage should exercise all five actions for an owning-group collaborator, same-role outsider, account without a qualifying role, and any approved centrally authorized actor. Include same-group sharing, an absent owner/link, and inconsistent attachments. Assert denials before storage reads, editor calls, handoff issuance, or success audit entries as applicable.
- A helper should resolve one minutes authorization scope consistently across all routes. File paths, helper and variable names, fixture inputs, and runtime paths require Decision Framing before implementation. No migration is required for A when existing ownership data is coherent.

## Decision status

Locked by [DI-vogun](../../TODO/TODO-gofup-scriptable-collaborative-document-lifecycle.md#di-vogun). Datatracker uses alternative A and preserves its current collaboration cutoff and inactive-session behavior.
