# Project Center overview read V1

Status: IMPLEMENTATION_READY (readonly independent review, 2026-10-11).
Design Basis: Independent Architecture, readonly contract supplement to
`ai-workbench-project-center.md` (IMPLEMENTATION_READY). Execution #619,
original owner #624 / merged #626, follow-up to the now merged delivery PR #631.

## Outcome and authority

The current member can open Project Center, see real private-project overview
figures, filter by business scope / authorized associated store / project type,
and open the original project. User decision on 2026-10-11: supplement the real
summary/filter read design and completely integrate, as for preferred applications.
Target UI/UX and IA follow the [current online prototype authority](../../../product/final-ui-ia-authority.md). [Original Figma design evidence](https://github.com/henryxu1008/shuomi-ai-commerce/blob/5d8d6ff700a668664a22a7e6bcdbc6aec4be766f/docs/architecture/domains/workbench/project-center-overview-read.md#L14-L19) is historical. Reuse recent/archived/templates commands; sample numbers and suggested actions are not product facts. This read-only supplement owns the original overview facts and filters, not the later [managed project execution states and progress](project-execution-flow.md).

Four figures describe **all active private projects in the current organization**,
independent of pagination/search/filter. Active count; number of distinct linked
BusinessTasks in WAITING_CONFIRMATION; projects whose own updated_at is today;
store-associated / general project counts. Waiting is explicitly labelled linked
tasks. Today uses the browser IANA timezone and server time; visit and task activity
do not update project metadata. Existing linked-task ratio remains labelled completed linked tasks / total linked tasks. For managed rounds, display the distinct confirmed-step progress defined by [project execution flow](project-execution-flow.md). Do not guess progress or substitute one denominator for the other.

Out of scope: project sharing, new task states or owners, AI execution, providers,
payments, templates redesign, schema/role changes, CRUD changes, automatic resource
association, task cancellation, production deployment or business-data writes.

## Contract, owners and flow

New bodyless GET `/api/v1/workbench/projects/overview?mode=active&timeZone=Asia%2FSingapore`
accepts only one each of mode (active/recent/archived) and timeZone (valid IANA,
max 128 bytes). Browser BFF `/api/workbench/projects/overview` validates the same
strict bounded contract. Missing timezone uses UTC and is identified in response.

Response: activeProjects, todayUpdatedProjects, storeProjects, generalProjects,
timeZone, today (YYYY-MM-DD), waitingTasks (number or null), stores (authorized
id/name pairs, max 100), storesAvailable (boolean). Null waiting never means zero.
Store options cover the selected list mode, without search/type/scope narrowing;
recent options only include previously visited active projects. List already
supports storeId: reuse it. Fixed sorting remains updated_at DESC / stable ID;
recent remains last_visited_at DESC / stable ID. UI states these existing orders.

Project Center Repository reads only its own projects/references/visits. A readonly
repeatable-read transaction obtains counts, distinct active linked task IDs (limit
201) and distinct store IDs for selected mode (limit 101), then ends before any
resource I/O. All joins/predicates require organization + actor. Snapshot carries
its Scope; Service rejects mismatched or malformed results. No cross-owner SQL.

Service -> existing ReferenceReader -> original source permission/member check ->
original taskView / Store reader. Canonical task projection remains authoritative;
raw persisted task state is not used as a substitute. Only distinct task IDs are
resolved, so one task linked to multiple projects is counted once. Up to 200 task
reads in a separate two-second context: incomplete, denied, missing, timed out or
over-budget projections produce waitingTasks=null. Store projections have their
own two-second context and max 100 reads. Unavailable stores disclose no ID/name;
storesAvailable=false signals incomplete options rather than an empty complete
catalog. No transcripts, knowledge contents, results or task IDs in this response.

Recheck the original Project authorization before returning the response. Local
aggregate counts remain usable when reference sources are unavailable. A
project authorization failure or local snapshot failure fails the entire request.
HTTP timeout remains 10s, response limit 256 KiB, Cache-Control private,no-store.

Injection remains the existing Project Center Service and source reader. New route
uses CurrentIdentity, LiveWrite organization binding and workbench.project.read.
It grants no resource permissions and creates no new auth/session/cache authority.

## Invariants and UI

Private creator + current organization scope, original source permission checks,
reference redaction and current identity capability binding are unchanged. Read
transaction does not alter revisions, receipts, audit or visits. GET has no writes.
Existing CRUD optimistic revision/idempotency/UNKNOWN recovery remains unchanged.
There are no new facts, states, compensation, retries or external side effects.
Legacy decision: RETIRE; no legacy owner, adapter, fallback or migration is added.

Reuse Console shell/tokens, native buttons/inputs and CSS module. Active overview
uses the approved original overview facts and current prototype layout, with responsive behavior and light/dark tokens. Search and reset update the existing
list query; store selection is enabled only for associated-store scope. Store ID
clears when leaving that scope. Filters reset pagination. Keep other menu entries
working and preserve detail/create/template commands. No duplicate root title/tabbar.

Overview loads separately from list; failure clears prior figures and offers reload.
Aborted scope or session-epoch changes cannot install old figures/store options.
Zero is shown only for successful complete facts, unavailable is explicit. No
fixture/sample data in the normal runtime. A read-only trial must not invoke the existing explicit visit command on project detail; opening and cancelling the new-project dialog remains a read-only check. The historical trial is not a new authorization.

## Verification and delivery

TDD: complete/denied/budgeted task projections, invalid timezone/DST day bounds,
scope mismatch; repository exact counts beyond page one, private tenant isolation,
deduplication, inactive-reference/archive/recent exclusion and runtime-role reads.
HTTP/BFF strict query/body/no-cache admission. UI real metrics, store query/reset,
error clearing, late aborted response isolation, existing CRUD recovery regression.
Run only impacted Go tests, database integration, frontend tests/types/build.

Original review, retained-runtime composition and trial delivery instructions are in the [fixed history](https://github.com/henryxu1008/shuomi-ai-commerce/blob/5d8d6ff700a668664a22a7e6bcdbc6aec4be766f/docs/architecture/domains/workbench/project-center-overview-read.md#L105-L117) and #619/#631. Do not replay old image preparation or deployment as current obligations. Exact readonly scope and acceptance remain separately verifiable.

Review: `/root/native_auth_review`, baseline `913565ef5df7ab33b07e3528a7f03b22a803d707`,
proposal SHA256 `445D82020B563DFFC0006DAB785169595D7F14F96D655D27BD1B4101FBC161B9`.
No BLOCKER; IMPLEMENTATION_READY. R1 IMPLEMENTATION_TEST: exact private joins,
dedup/archive/recent and IANA/DST dates. R2 IMPLEMENTATION_TEST: honest budget/source
unavailability, response-entry authorization recheck and late-scope response isolation.
These checks remain required for this increment; review is not product acceptance.
