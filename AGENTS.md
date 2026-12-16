# Agent Instructions

## Workflow

- When calling the `Agent` tool, always specify `agent` explicitly (including `"general-purpose"`) so its configured model and thinking settings are honored.

- For each lasting engineering decision, consider Semguard rules for deterministic import or source constraints, advisory prompts for judgment calls, tests for observable behavior, and agent instructions for required approvals. Combine them where useful without duplicating existing checks.
- For focused formatting, generation, module tidying, linting, testing, and vetting, always use the mise tasks below instead of invoking the underlying tools directly.
- When adding or changing tests, reviewing test boundaries, or choosing validation scope, read [docs/guides/testing.md](docs/guides/testing.md).
- For dashboard UI development, story authoring, or browser component verification, read [docs/guides/storybook.md](docs/guides/storybook.md) and start this checkout's managed server with `mise run storybook-start`; it writes the MCP endpoint to the ignored `.opencode/opencode.json`. Use the `hearth-storybook` MCP server to discover existing components and stories, and verify affected stories with `mise run --skip-deps storybook-test -- <story-file>`.
- For dashboard interactions, reuse a Hearth control first. When building or extending one, read the [ui-sdk skill](.agents/skills/ui-sdk/SKILL.md) after installing web dependencies. Prefer a dedicated UI SDK component, then compose public SDK behaviors. Follow the [SDK import boundaries](CODING_STANDARDS.md#use-public-ui-sdk-entries). Keep Hearth's runtime Agent unchanged.
- For each UI SDK conversion, compare Hearth's behavior and visuals with SDK defaults before coding and whenever a mismatch emerges. Never assume parity is the goal. Flag every opportunity to simplify the conversion by changing behavior or even a small visual detail. Explain Hearth's current behavior or appearance, the SDK default, the tradeoff for users, what custom code the change would avoid, and your recommendation.
- Honor explicit user decisions. Batch related open choices and ask the user to decide before implementing either a workaround or a change to behavior or visuals.
- Add custom interaction logic only for a demonstrated UI SDK gap. Cover the behavior with a regression test and reassess each workaround on SDK upgrades. Use `createAgent` only in tests for control discovery and actions.
- During iteration, use `GO_PACKAGES='...' mise run test` for focused tests, with the existing focused lint and vet tasks as needed. Tests run without race instrumentation locally; CI enables it. Use `mise run test -- -race` for an optional local race check. After integrating the final changes, unset `GO_PACKAGES`, run `mise run validate`, and review any generated, formatting, or module changes before committing.
- Review the resulting diff and include intended generated or formatting changes.
- For changes under `web/`, run `mise run web-fix`, review the diff, and run `mise run web-check`. Fix violations against Ultracite's defaults rather than adding rule exceptions.
- When reviewing a change, read `CODING_STANDARDS.md` before reporting findings.
- For simulator development, start worktree-local NATS with `mise run simulator-start`; stop it with `mise run simulator-stop`.
- For latency, slow operations, or correlating errors with traces, use the `inspect-hearth-telemetry` skill; `mise run clickstack-start` runs this worktree's ClickStack.
- Real-Mosquitto integration tests always require a reachable Docker daemon and fail without one.
- Keep verification evidence and one-off reports off `main`. Screenshots, recordings, measurement dumps, capture scripts, review notes, and point-in-time analyses belong in the PR, not the tree. Attach images and videos with `gh pr create`, `gh pr edit`, or `gh pr comment --attach <file>` (gh 2.99 or later) instead of committing them; put other evidence, such as measurements, in the PR body. Put lasting conclusions in the living doc they change.
- Before adding complexity for a speculative or vanishingly unlikely race or security edge case, explain the concrete failure mode, likelihood, and complexity cost to the user and get their buy-in. Do not silently expand scope for theoretical robustness.

## Commands

| Activity                       | Command                               |
| ------------------------------ | ------------------------------------- |
| Format Go files                | `mise run --skip-deps format`         |
| Regenerate checked-in code     | `mise run --skip-deps generate`       |
| Lint                           | `mise run --skip-deps lint`           |
| Test and run Semguard rules    | `mise run semguard`                   |
| Tidy module metadata           | `mise run --skip-deps tidy`           |
| Test                          | `mise run --skip-deps test`           |
| Vet                            | `mise run --skip-deps vet`            |
| Run completion validation      | `mise run validate`                   |
| Start simulator stack          | `mise run simulator-start`           |
| Stop simulator stack           | `mise run simulator-stop`            |

Focused Go tasks run independently. Run `mise run generate` first when generated files need updating. For `lint`, `test`, and `vet`, set `GO_PACKAGES` to space-separated Go package patterns, for example `GO_PACKAGES='./adapters/ecowitt/...' mise run test`. Local `test` defaults to untagged unit tests; add `-- -tags=integration` to include both integration and E2E tests. Lint and vet analyze every level in the selected packages. Unset `GO_PACKAGES` for full validation, which runs every default level locally without race detection; CI runs every default level with race detection.

## External References

| Need                           | File                   |
| ------------------------------ | ---------------------- |
| Setup and development workflow | `README.md`            |
| Canonical domain language      | `GLOSSARY.md`          |
| Architectural constraints      | `docs/architecture/architecture.md` |
| Product scope                  | `docs/architecture/product.md`      |
