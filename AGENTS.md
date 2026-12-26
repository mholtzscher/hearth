# Agent Instructions

## Workflow

- When calling the `Agent` tool, always specify `agent` explicitly (including `"general-purpose"`) so its configured model and thinking settings are honored.

- For each lasting engineering decision, consider Semguard rules for deterministic import or source constraints, advisory prompts for judgment calls, tests for observable behavior, and agent instructions for required approvals. Combine them where useful without duplicating existing checks.
- For focused formatting, generation, linting, testing, and vetting, always use the mise tasks below instead of invoking the underlying tools directly.
- When adding or changing tests, reviewing test boundaries, or choosing validation scope, read [docs/guides/testing.md](docs/guides/testing.md).
- For dashboard UI development, story authoring, or browser component verification, read [docs/guides/storybook.md](docs/guides/storybook.md) and start this checkout's managed server with `mise run storybook-start`; it writes the MCP endpoint to the ignored `.opencode/opencode.json`. Use the `hearth-storybook` MCP server to discover existing components and stories, and verify affected stories with `mise run --skip-deps storybook-test -- <story-file>`.
- For dashboard interactions, reuse a Hearth control first. When building or extending one, read the [ui-sdk skill](.agents/skills/ui-sdk/SKILL.md) after installing web dependencies. Prefer a dedicated UI SDK component, then compose public SDK behaviors. Follow the [SDK import boundaries](CODING_STANDARDS.md#use-public-ui-sdk-entries). Keep Hearth's runtime Agent unchanged.
- For each UI SDK conversion, compare Hearth's behavior and visuals with SDK defaults before coding and whenever a mismatch emerges. Never assume parity is the goal. Flag every opportunity to simplify the conversion by changing behavior or even a small visual detail. Explain Hearth's current behavior or appearance, the SDK default, the tradeoff for users, what custom code the change would avoid, and your recommendation.
- Honor explicit user decisions. Batch related open choices and ask the user to decide before implementing either a workaround or a change to behavior or visuals.
- Add custom interaction logic only for a demonstrated UI SDK gap. Cover the behavior with a regression test and reassess each workaround on SDK upgrades. Use `createAgent` only in tests for control discovery and actions.
- During iteration, use `mise run blood-test -- <target>` for focused native Blood tests, with `mise run blood-parity` for contract and example checks as needed. After integrating the final changes, run `mise run validate` and review any generated, formatting, or lockfile changes before committing.
- Review the resulting diff and include intended generated or formatting changes.
- For changes under `web/`, run `mise run web-fix`, review the diff, and run `mise run web-check`. Fix violations against Ultracite's defaults rather than adding rule exceptions.
- When reviewing a change, read `CODING_STANDARDS.md` before reporting findings.
- For simulator development, use explicit `kind: simulator` Adapter instances bound to numeric loopback. Start the worktree-local scripted simulator and dashboard with `mise run simulator-start`; stop them with `mise run simulator-stop`.
- For latency, slow operations, or correlating errors with traces, use the `inspect-hearth-telemetry` skill; `mise run clickstack-start` runs this worktree's ClickStack.
- Docker-backed provider journeys and packaged image checks always require a reachable Docker daemon and fail without one.
- Keep verification evidence and one-off reports off `main`. Screenshots, recordings, measurement dumps, capture scripts, review notes, and point-in-time analyses belong in the PR, not the tree. Attach images and videos with `gh pr create`, `gh pr edit`, or `gh pr comment --attach <file>` (gh 2.99 or later) instead of committing them; put other evidence, such as measurements, in the PR body. Put lasting conclusions in the living doc they change.
- Before adding complexity for a speculative or vanishingly unlikely race or security edge case, explain the concrete failure mode, likelihood, and complexity cost to the user and get their buy-in. Do not silently expand scope for theoretical robustness.

## Commands

| Activity                               | Command                            |
| -------------------------------------- | ---------------------------------- |
| Build the release binary               | `mise run blood-build`              |
| Run focused native Blood tests         | `mise run blood-test -- <target>`   |
| Test, check, lint and verify lifecycle | `mise run blood-test`               |
| Verify contracts and native examples   | `mise run blood-parity`             |
| Run host release acceptance checks     | `mise run blood-release-check`      |
| Verify the commit cut and restart      | `mise run blood-instrumented`       |
| Run public household journey           | `mise run blood-journey-public`     |
| Build and verify packaged images       | `mise run blood-package-check`      |
| Run host Blood validation gate         | `mise run blood-check`              |
| Regenerate dashboard view schema       | `mise run generate`                 |
| Test and run Semguard rules            | `mise run semguard`                 |
| Run completion validation              | `mise run validate`                 |
| Start simulator stack                  | `mise run simulator-start`          |
| Stop simulator stack                   | `mise run simulator-stop`           |

Focused tasks run independently. Run `mise run generate` when the dashboard view schema changes, and `mise run blood-catalog -- --write` when derived SDK contracts change; review the diff. `mise run blood-test -- <target>` runs focused native tests in `blood/`; a bare `mise run blood-test` verifies the standalone SDK, the Blood workspace, `blood check`, `blood lint`, and the release lifecycle. `mise run validate` runs the ordered host Blood gate, Semguard, web and Storybook checks, packaged backend checks for Linux amd64 and arm64, and the packaged dashboard browser journey.

## External References

| Need                           | File                   |
| ------------------------------ | ---------------------- |
| Setup and development workflow | `README.md`            |
| Canonical domain language      | `GLOSSARY.md`          |
| Architectural constraints      | `docs/architecture/architecture.md` |
| Product scope                  | `docs/architecture/product.md`      |
