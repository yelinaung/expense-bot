# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [v0.16.1] - 2026-12-28 - Gemini proxy support

### Added
- Set `GEMINI_PROXY_URL` to route receipt scanning, voice parsing, and category
  suggestions through an HTTP or HTTPS proxy without changing other traffic.

### Fixed
- Updated the Docker builder to Go 1.27.5 to meet the module's minimum version.

## [v0.16.0] - 2026-10-25 - Gemini 3.8 Flash

### Changed
- **Gemini model**: Switched receipt OCR, voice parsing, and category suggestions
  to the stable `gemini-3.8-flash` model. Removed custom sampling temperatures
  for compatibility with newer Gemini models.
- **Dependencies**: Updated the Gemini SDK to v1.73.0, Telegram SDK to v1.27.0,
  PostgreSQL driver to v5.11.0, and OpenTelemetry SDK to v1.47.0.

### Fixed
- **Docker builds**: Updated the pinned Go builder image to 1.27.3 to match the
  module's minimum Go version and restore Dokku deployments.
- **Expense parsing**: Accepted comma-grouped amounts in expense messages.

### Security
- **Go toolchain**: Updated to Go 1.27.3 and refreshed dependencies to address
  standard-library and dependency vulnerabilities.

## [v0.15.1] - 2026-09-23 - Expense Parsing & Reliability Fixes

### Fixed
- **Description-first expenses**: Accepted attached ISO currency codes such as
  `Lunch mixed rice SGD7.65`, while continuing to reject non-currency trailing
  words that could scramble expense descriptions.
- **Expense editing**: Preserved merchant and description fields independently
  during edits, rendered each expense's actual currency in draft and confirmed
  edit screens, and answered expense callback queries exactly once.
- **Approval commands**: Rejected zero and username-sentinel inputs in
  `/approve` and `/revoke` instead of applying unintended bulk operations.
- **Reports**: Populated the worth-it column in exported expense CSV reports.
- **CI database connectivity**: Connected integration tests to PostgreSQL via
  the service alias on the CI bridge network.

### Security
- **Telemetry cardinality**: Bounded span names derived from user-supplied
  Telegram commands to prevent unbounded metric cardinality.
- **Dependency updates**: Updated the Go toolchain to 1.27.1 and refreshed
  security-sensitive dependencies including gRPC.

## [v0.15.0] - 2026-08-20 - Security Hardening & Go 1.27

### Security
- **HTML message injection**: Escaped user-controlled merchant, category,
  currency, and tag-error text before interpolating it into Telegram HTML
  messages, closing four spoofing / malformed-output sinks.
- **Voice parsing hardening**: Constrained the voice parser's suggested
  category to the real category list via a response-schema enum, and
  rejected negative, zero, or oversized amounts.
- **Category management**: Restricted `/addcategory`, `/renamecategory`,
  `/deletecategory`, and inline category creation to superadmins, and
  removed model-driven auto-creation of categories. Previously any approved
  user could de-categorize other users' expenses or plant a malicious
  category name that reached other users' Gemini prompts.
- **Callback handler panics**: Guarded eight callback handlers against a nil
  `CallbackQuery.Message.Message`, which Telegram can send for inaccessible
  messages and previously crashed the single-process bot.
- **Username-only approvals**: Stopped permanently binding a username-only
  approval to whichever account first claimed that username. Telegram
  usernames are transferable, so the prior behavior could lock out the
  intended user.
- **Telemetry token leak**: Redacted the Telegram bot token from
  file-download telemetry spans; the raw transport recorded it via the file
  URL into the `url.full` span attribute.

### Fixed
- **Receipt edit cancellation**: Canceling a receipt edit no longer deletes
  an already-confirmed expense — only unconfirmed drafts are deleted.
- **Amount-parsing DoS**: Rejected amount strings with extreme decimal
  exponents (e.g. `1e444444410`) that could hang the process; applied the
  same bound to the receipt and voice parsers.

### Changed
- **Go 1.27**: Upgraded the toolchain to Go 1.27.0 and golangci-lint to
  2.13.0, adopting `errors.AsType`, `strings.Cut`, and
  `httptest.NewTestServer` / `testing/synctest` where they simplified code.
- **Coverage gate**: Raised the enforced minimum test coverage from 50% to
  80%.

## [v0.14.0] - 2026-06-30 - Worth-It Reporting

### Added
- **Worth-it reporting**: The exported report CSV now includes each expense's
  worth-it / not-worth-it reflection state, so spending reviews can be analysed
  outside the bot.

### Fixed
- **Category in reflection flow**: Fixed expenses showing as "Uncategorized"
  after a worth-it / not-worth-it review. `GetByID` now joins the categories
  table so the original category is preserved in the driver prompt and the
  restored confirmation message.

### Security
- **Telemetry transport**: Enforced HTTPS for outbound OTel curl requests.

## [v0.13.0] - 2026-06-26 - Telemetry & Tracing

### Added
- **Telegram API tracing**:
  - Added an instrumented bot HTTP client that traces all outbound Telegram API
    calls, so every Bot API request now appears as a span with method, status,
    and latency.
- **Background job tracing**:
  - Added a root span for the draft-cleanup background job, giving the periodic
    cleanup a single traceable operation instead of loose spans.
- **Chart pipeline tracing**:
  - Added tracing spans for chart generation and the subsequent chart upload,
    covering the charting path end to end.

### Fixed
- **Telemetry robustness**:
  - Hardened the parsing of Telegram API methods from request paths and
    propagated the span context across the call boundary, so child spans are
    correctly correlated and unknown methods no longer produce noisy span names.

### Changed
- **Dependencies**:
  - Updated `google.golang.org/genai` to v1.60.0, `golang.org/x/image` to
    v0.43.0 (security), `golang.org/x/tools` to v0.46.0, and the Docker base
    images and CI actions to their latest digests.

## [v0.12.1] - 2026-06-24 - Spending Reflection & Receipt Draft Fixes

### Added
- **Configurable draft retention**:
  - Added the `DRAFT_EXPIRATION` environment variable to control how long an
    unconfirmed scanned/voice draft expense is kept before cleanup (default
    `24h`).

### Fixed
- **Spending reflection on new expenses**:
  - Answering "worth it" / "not worth it" on an expense confirmation message no
    longer pulls the user into reviewing previously unreviewed expenses.
    Completing the reflection now returns to the confirmation, while the
    `/review` command continues walking the backlog.
- **Receipt drafts expiring too soon**:
  - Raised the default unconfirmed-draft retention from 10 minutes to 24 hours
    so receipts can be confirmed later, and replaced the bare "Expense not
    found" confirmation error with a message explaining the draft expired and
    prompting a rescan.

### Changed
- **Dependencies**:
  - Updated `google.golang.org/genai` to v1.59.0, `jdx/mise` to v2026.6.1, and
    `codecov/codecov-action` to v7.

## [v0.12.0] - 2026-06-20 - Spending Reflection Habits & UTF-8/Category Fixes

### Added
- **Spending Reflection Habits**:
  - Added a `/habit` command with per-period summaries (last week and last 90
    days) for reviewed expenses.
  - Added "worth it" / "not worth it" review flow with spending-driver
    selection (Necessity, Convenience, Ritual, Comfort, Celebration, Social,
    Gift, Self-care, Hobby, Impulse, Productivity, Other) via inline keyboards.
  - Added best-value and most-regretted category analysis, plus the busiest
    not-worth-it weekday, in the habit summary.
  - Added `WorthIt`, `SpendDriver`, and `ReviewedAt` columns via an additive
    database migration.
- **Property-Based Testing**:
  - Added `hegel.dev/go/hegel` as a dependency and introduced Hegel
    property-based tests across the parser, CSV generator, currency
    conversion, date-range, reminder, category matcher, and config modules.

### Fixed
- **SanitizeText UTF-8 Safety**:
  - Fixed `SanitizeText` emitting invalid UTF-8 by slicing the long-text prefix
    by rune instead of by byte, so multi-byte characters are never split.
  - The `<N chars>` label now reports the rune count rather than the byte
    count, matching its content.
  - Guarded the prefix slice length so byte-long but rune-short inputs cannot
    panic.
- **Empty Category Name Handling**:
  - Fixed `aggregateByCategory` and `GenerateExpensesCSV` keying a non-nil
    `Category` with an empty `Name` as `""` instead of `"Uncategorized"`,
    making them consistent with `habitCategoryName`.
- **Inline Message Edits**:
  - Routed inline category edits and handled inline description edits in
    callback handlers.
- **Misc**:
  - Removed an invalid nil comparison on `MaybeInaccessibleMessage` structs.
  - Resolved `goconst` and `nolintlint` lint findings and used constants for
    repeated strings.

### Dependencies
- Updated `google.golang.org/genai` to v1.58.0.
- Updated `go.opentelemetry.io/otel` monorepo to v1.44.0 (and
  `contrib/instrumentation/net/http/otelhttp` to v0.69.0).
- Updated `github.com/go-telegram/bot` to v1.21.0.
- Updated `github.com/jackc/pgx/v5` to v5.10.0.
- Updated `github.com/exaring/otelpgx` to v0.11.1.
- Updated `golang.org/x/image` to v0.41.0 (security), `golang.org/x/crypto`
  to v0.52.0, `golang.org/x/net` to v0.55.0, `golang.org/x/text` to v0.37.0,
  and `golang.org/x/sys` to v0.45.0.
- Added `hegel.dev/go/hegel` v0.6.4 (direct) and `ebitengine/purego`,
  `fxamacker/cbor/v2`, `x448/float16` (indirect).
- Bumped Go toolchain to 1.26.4.

## [v0.11.0] - 2026-05-07 - Weekly Reports & CI Supply Chain Hardening

### Added
- **Scheduled Weekly Expense Report**:
  - Added a scheduled weekly summary flow for sending users an expense report
    for the previous week.
  - Added currency-aware report totals and deterministic period handling for
    weekly summaries.

### Changed
- **Report Rendering**:
  - Sorted currency keys for deterministic report output.
  - Reduced weekly report handler complexity by extracting helper functions.
- **CI Tool Installation**:
  - Locked Semgrep installation with a hash-pinned requirements file.
  - Locked CI `gosec` and `goimports` installs through dedicated Go tool
    modules and `go install -mod=readonly`.
  - Locked runner image `gofumpt` and `govulncheck` installs through dedicated
    Go tool modules and `go install -mod=readonly`.

### Fixed
- **Weekly Report Reliability**:
  - Fixed weekly summary bugs around currency-aware totals and report headers.
  - Added misconfiguration warnings and expanded weekly report test coverage.
- **CI and Runner Linting**:
  - Fixed runner Dockerfile lint findings while preserving lock-file-enforced
    Go tool installs.
  - Fixed GolangCI-Lint installation command handling in the pre-commit job.
- **Security Scanner Hygiene**:
  - Removed obsolete `gosec` suppression comments and annotated trusted test
    fixture database URLs for secret scanning.

### Dependencies
- Updated `golang.org/x/tools` to v0.44.0.
- Updated `google.golang.org/genai` to v1.55.0.
- Updated `pgregory.net/rapid` to v1.3.0.
- Updated `github.com/securego/gosec/v2` to v2.26.1.
- Updated `semgrep` to v1.161.0 and related runner/security tooling.

## [v0.10.1] - 2026-03-29

### Fixed
- **Dockerfile**: Moved inline comments above `FROM` lines — inline comments
  after `FROM` are not valid Dockerfile syntax, causing deploy failures.

## [v0.10.0] - 2026-03-29 - Mise Migration, Type Safety & Security Hardening

### Added
- **Mise as Canonical Task Runner**:
  - Migrated all dev tasks from Makefile to `mise.toml`.
  - Declared explicit tool versions in mise (`go`, `gofumpt`, `golangci-lint`,
    `goreleaser`, `prek`).
  - Standardized on `prek` pre-commit hooks.
### Changed
- **Type Safety Refactoring**:
  - Added typed `ExpenseStatus` and `logger.Level` for compile-time safety.
  - Added `ParseLevel` helper and decoupled config from zerolog.
- **Task Cleanup**:
  - Renamed mise task `push` to `push-all`.
  - Restricted `mise test` to `internal/` folder only.
  - Added explicit return statement in mise task scripts.
- **Documentation**:
  - Removed Makefile and all `make` references from README.
  - Updated README with actual repository clone URL.

### Fixed
- **Timezone Issue for Reminder**: Corrected reminder timezone handling.
- **Mise Extraction**: Fixed `strip-components=2` for mise installation.

### Security
- **StepSecurity Best Practices**: Applied harden-runner and permissions
  hardening across CI workflows.
- **CI Permission Tightening**: Moved read-all permissions to top-level,
  reduced per-job permissions.
- **Docker Image Pinning**: Pinned all Docker images by SHA256 digest in
  CI and Dockerfile.
- **CI Dependency Pinning**: Pinned all CI action versions with SHA256 hashes.
- **ShellCheck**: Added shellcheck pre-commit hook and CI step.

### Dependencies
- Updated `zerolog` to v1.35.0, `pgx` to v5.9.1, `go-telegram/bot` to
  v1.20.0, `genai` to v1.51.0, `gosec` to v2.25.0, `grpc` to v1.79.3.
- Updated `golangci-lint` to v2.11.4, `gitleaks` to v8.30.1, `semgrep`
  to v1.156.0.
- Updated Node.js to v24.14.1, mise to v2026.3.15.
- Removed `dependabot.yml` (fully migrated to Renovate).

## [v0.9.0] - 2026-03-09 - Parser Improvements and CI Reliability

### Added
- **Description-First Parsing**:
  - Added support for description-first inputs where amount appears at the end
    (for example: `Coffee 5.50`, `Lunch USD 12`, `Taxi 20 SGD`).
  - Added support for trailing currency symbols/codes in reordered inputs,
    including lowercase currency codes and inline tags.
- **Runner Tooling Support**:
  - Added Node.js 20 and Node.js 24 tooling in the self-hosted runner image for
    CI compatibility with security/quality workflows.

### Changed
- **CI/Test Infrastructure Hardening**:
  - Hardened PostgreSQL startup readiness checks in GitHub Actions.
  - Improved transient test DB handling and retry logic in test helper setup.
  - Updated test workflow container strategy to reduce flaky DB connectivity on
    self-hosted runners.
- **Repository Test Utilities**:
  - Consolidated DB test helpers under `internal/testutil/dbtest` and aligned
    usage across database, repository, and bot tests.
- **Security and Quality Automation**:
  - Expanded CI security/quality coverage with dedicated workflows and runner
    image/tooling updates.

### Fixed
- **Voice Currency Ambiguity**:
  - Treated ambiguous dollar inputs from voice parsing as default currency
    instead of forcing an incorrect specific dollar currency.
- **CI Flaky PostgreSQL Failures**:
  - Fixed intermittent test failures caused by transient DB startup/connectivity
    issues in CI.
  - Isolated CI PostgreSQL container naming per run to avoid collisions on
    self-hosted runners.
- **Telemetry and Dependency Updates**:
  - Updated OpenTelemetry modules and related dependencies to keep runtime and
    instrumentation behavior current.

### Security
- **Static Analysis Hygiene**:
  - Added/adjusted narrowly scoped suppressions for known false positives in
    trusted SQL cleanup paths.
- **Workflow Hardening**:
  - Applied StepSecurity and permissions hardening improvements in CI.

## [v0.7.0] - 2026-02-24 - Reminder Summary, Runner Tooling Automation & CI Hardening

### Added
- **Reminder Summary Fallback**:
  - Daily reminder flow now sends a "Today's Expenses" summary to users who
    have already recorded confirmed expenses for the day.
  - Keeps one-notification-per-user-per-day behavior while improving reminder
    usefulness.
  - Uses GMT+8 day boundaries for reminder window evaluation.
- **Runner Tooling Renovate Automation**:
  - Added regex custom managers for `runner/Dockerfile` ARG versions:
    `GO_VERSION`, `GOLANGCI_LINT_VERSION`, `GORELEASER_VERSION`, and
    `GITLEAKS_VERSION`.

### Changed
- **Reminder Authorization Path**:
  - Reminder selection now operates over authorized users and branches per user
    to either reminder prompt or daily summary.
- **Reminder Performance/Safety**:
  - Removed per-user total DB query in reminder summary path by summing fetched
    expenses in-memory.
  - Hardened summary rendering for `nil` tag repository fallback in tests.
- **Dockerfile Quality**:
  - Added shell `pipefail` handling for runner image build pipeline commands.
  - Addressed hadolint findings with explicit, scoped lint annotations.

### Fixed
- **Repository Tests/Authorization Coverage**:
  - Added dedicated test coverage for approved-only reminder authorization path
    (no superadmin whitelist).
- **Linting and Static Analysis**:
  - Fixed `gocritic` large-parameter warnings in reminder flow by passing users
    by pointer where appropriate.
- **Timezone-Safe Period Boundaries and File Naming**:
  - Reworked day/week/month range helpers to use calendar boundaries safely
    across DST transitions.
  - Aligned chart/report period selection and generated filenames to the
    configured display timezone, avoiding host-local timezone drift.
  - Added deterministic clock injection usage across handlers/reminders and
    expanded timezone boundary coverage for `/today`, `/week`, and `/report`.

## [v0.6.3] - 2026-02-15 - Runtime FX/AI Fixes

### Fixed
- **Gemini Category Suggestion Schema**:
  - Removed invalid empty enum values from the `category` response schema that caused Gemini `400 INVALID_ARGUMENT` errors.
  - Sanitized and deduplicated available category lists before prompt/schema generation.
- **Exchange Service Initialization**:
  - Wired exchange service initialization in `bot.New` so currency conversion works in production runtime instead of always falling back to `fx_unavailable`.
- **Currency Parsing for THB Inputs**:
  - Improved parser behavior for inputs like `20$ baht sim card` by recognizing `baht` as `THB`.
  - Added regression tests for THB keyword parsing.

## [v0.6.2] - 2026-02-15 - Currency Conversion, Security Hardening & CI Quality

### Added
- **Automatic Currency Conversion to User Default**:
  - When an expense is entered in a different currency than the user's default, the bot converts and stores it in the default currency.
  - Applied consistently across `/add`, free-text parsing, receipt OCR, and voice input flows.
  - The original amount and currency are preserved in `description` metadata (for example: `[orig: 18.00 USD -> 24.30 SGD @ 1.3500 (2026-02-14)]`).
- **Exchange Provider Configuration**:
  - Added optional `EXCHANGE_RATE_BASE_URL` and `EXCHANGE_RATE_TIMEOUT` configuration for rate lookup behavior.
  - Added optional `EXCHANGE_RATE_CACHE_TTL` for in-memory FX rate caching by currency pair.

## [v0.6.0] - 2026-02-13 - User Management, Daily Reminders & Reliability

### Added
- **Dynamic User Management**:
  - `/approve <user_id|@username>` - Grant bot access to a user.
  - `/revoke <user_id|@username>` - Revoke bot access from a user.
  - `/users` - List superadmins and approved users.
- **Daily Reminder**:
  - Optional reminders for users with no confirmed expenses for the day.
  - Configurable hour and timezone via `DAILY_REMINDER_ENABLED`, `REMINDER_HOUR`, and `REMINDER_TIMEZONE`.

### Changed
- **Input Parsing**:
  - Improved trailing currency symbol handling (for example `6.80$`, `10€`, `5.50S$`).
- **Timezone Display**:
  - Expense timestamps now display in the configured reminder/user timezone in key bot responses.
- **Code Quality**:
  - Comprehensive lint cleanup and broader test coverage across previously untested paths.
- **Dependencies/Tooling**:
  - Updated `google.golang.org/genai` to `v1.46.0`.
  - Updated Go Docker tag to `1.26`.
  - Updated `golangci-lint` Docker tag to `v2.9`.

### Fixed
- **Admin Argument Parsing**:
  - Preserved `@username` correctly in admin commands.
- **Reminder Reliability**:
  - Hardened reminder loop behavior and associated tests.
- **Integration Test Flow**:
  - Improved integration test workflow behavior and failure handling.
- **Approval Lookup Robustness**:
  - Replaced brittle no-row string matching with sentinel error handling.

### CI/CD
- **Pipeline Dependencies**:
  - Adjusted CI needs/dependencies, including test requirements on security checks.

## [v0.5.0] - 2026-02-09 - Tags, Category Management & GitLab Releases

### Added
- **Expense Tags**: Label expenses with `#hashtags` for flexible cross-category organization
  - Inline tags: `5.50 Coffee #work #meeting`
  - `/tag <id> <tag1> [tag2] ...` - Add tags to an existing expense
  - `/untag <id> <tag>` - Remove a tag from an expense
  - `/tags [name]` - List all tags or filter expenses by tag
  - Tag names must start with a letter, max 30 characters, up to 10 per command
  - Tags displayed in expense lists and reports
- **Category Rename**: `/renamecategory Old -> New` command to rename categories
- **Category Delete**: `/deletecategory <name>` command with atomic transaction (expenses become uncategorized)
- **GitLab Releases**: GoReleaser integration for GitLab CI with cross-compiled binaries
- **Fuzz Tests**: New fuzz tests for tag extraction, HTML escaping, command args parsing, receipt response parsing, and tag name validation

### Changed
- **golangci-lint**: Aligned version to v2.8 across local, GitHub Actions, and GitLab CI
- **Coverage Threshold**: Increased from 40% to 50%

### Fixed
- **Atomic Category Deletion**: Wrap nullify+delete in a database transaction to prevent partial updates
- **Race Condition**: `NullifyCategoryOnExpenses` now returns rows-affected count instead of pre-fetching
- **Command Parsing**: Extracted `extractCommandArgs` helper to eliminate duplicated bot-mention stripping logic
- **Receipt Parser**: Reject negative amounts from LLM responses (found via fuzz testing)
- **CI Pipeline**: Security jobs now run on tag pipelines; deploy only triggers on master branch

### Refactored
- Moved `MaxCategoryNameLength` from `gemini` package to `models` package as a domain constraint

## [v0.4.0] - 2026-02-08 - Voice Messages & Prompt Injection Mitigation

### Added
- **Voice Message Expense Tracking**: Send a voice message describing your expense (e.g., "spent five fifty on coffee") and Gemini extracts amount, description, currency, and category
- **Shared Sanitization Functions**: Exported `SanitizeForPrompt` and `SanitizeCategoryName` for reuse across parsers
- **Fuzz Testing**: Fuzz test for `SanitizeCategoryName`

### Security
- **Prompt Injection Mitigation**: Sanitize user-created category names before embedding in Gemini prompts
- **Category Name Validation**: `/addcategory` now rejects names with control characters and enforces a 50-character limit
- **Response Field Sanitization**: Sanitize Gemini response fields (merchant, description, category) before storage and display
- **Defensive Prompt Text**: Prompts now instruct Gemini that category lists are data, not instructions

## [v0.3.0] - 2026-02-08

### Added
- **Standalone Category Creation**: `/addcategory <name>` command to create categories directly
- **Per-User Expense Numbering**: Expenses now use per-user sequential numbers instead of global DB IDs
- **Merchant Capture**: Capture merchant name from receipt OCR and user input
- **Inline Edit/Delete Buttons**: Edit and delete buttons on expense confirmations
- **Multi-Currency Support**: Support for multiple currencies with `/currency` and `/setcurrency` commands
- **Username Whitelisting**: Allow whitelisting users by username in addition to user ID
- **Category Filter**: `/category <name>` command to filter expenses by category
- **Fuzz Testing**: Fuzz tests for parsing and sanitization functions
- **Privacy-Preserving Logging**: Hash user IDs in logs for privacy

### Changed
- **Go Version**: Upgraded to Go 1.25.7
- **PostgreSQL**: Updated to PostgreSQL 18

### Fixed
- **Partial Edit Preservation**: `/edit` now preserves unedited fields (description, category)
- **Stale Polling Sessions**: Clear existing webhook/polling sessions on bot startup
- **Prompt Injection**: Hardened category suggestion prompt against injection attacks

### Security
- **Startup Validation**: Added configuration validation on startup
- **Insecure Defaults Audit**: Addressed insecure default configurations

## [v0.2.0] - 2026-01-27 - Receipt OCR & Charts

### Added
- **Expense Breakdown Charts**: Generate visual pie charts showing expense distribution by category
  - `/chart week` - Generate weekly expense breakdown chart
  - `/chart month` - Generate monthly expense breakdown chart
  - PNG format with category percentages and legends
- **AI Auto-Categorization**: Automatically categorize expenses using Gemini AI when no category is specified
  - Only applies suggestions with >50% confidence
  - Smart distinction between "Food - Dining Out" and "Food - Grocery"
- **CSV Report Generation**: Export weekly and monthly expense reports
  - `/report week` - Generate weekly report (Monday-Sunday)
  - `/report month` - Generate monthly report
- **Receipt OCR**: Upload receipt photos for automatic expense extraction using Gemini AI
- **Smart Category Matching**: Intelligent category matching with case-insensitive and partial word matching
- **Draft Management**: Automatic cleanup of unconfirmed draft expenses (10-minute expiration)
- **Category Caching**: Performance-optimized category lookups (5-minute cache)

### Changed
- **Gemini Model**: Updated from `gemini-3-flash-preview` to `gemini-2.5-flash`
- **Token Limits**: Increased MaxOutputTokens from 200 to 500 to prevent response truncation

### Fixed
- **Response Truncation**: Fixed bug where Gemini responses were cut off mid-sentence
- **Monthly Report Filename**: Fixed inconsistent filename format

## [v0.1.0] - 2026-01-26 - Initial Release

### Added
- Basic expense tracking via Telegram bot
- PostgreSQL database with migrations
- User whitelisting for access control
- Commands: `/start`, `/help`, `/add`, `/list`, `/today`, `/week`, `/edit`, `/delete`
- Category management with predefined categories
- Quick expense entry with simple text messages
