# Quality checks

Run commands from the repository root. Follow [Landing a change](landing.md) for review and PR evidence.

## Before coding

Name the behavior to preserve and the smallest test that would catch a regression.
For UI work, start with [PRODUCT.md](../../PRODUCT.md) and [DESIGN.md](../../DESIGN.md).
Identify the operator’s task, the relevant empty, loading, error and success states, and the keyboard path.
Choose existing components and tokens before writing CSS. Check the narrow layout before adding a breakpoint.

## Set up once per checkout

- Run `pnpm install --frozen-lockfile` and `pnpm --dir Goldfin_Components install --frozen-lockfile`. The root install enables Git hooks.
- Match the tools in [CI](../../.github/workflows/check.yml). Set `API_URL` to the local API origin. Point `TEST_DATABASE_URL` at disposable Postgres using the [Makefile](../../Makefile) example.
- Fetch the target branch. For a stack, review the parent PR first and compare each child against its parent branch.

## While changing code

- Run the focused test first, then `make lint`. Review changed functions and selectors even when lint passes. Existing per-file allowances can hide a new violation if another disappears. Remove obsolete allowances and keep limits intact.
- For changed Go or TypeScript logic, run `make mutation-go` or `make mutation-web` respectively. Use `make mutation` for both. The default base is `origin/main`. Override it with `MUTATION_BASE=origin/branch-name` for a stack.
- Go requires gomutants v0.7.5. The 80% gate uses killed divided by killed plus lived. Report uncovered mutants separately. Stryker requires 80% on eligible TypeScript mutations fully inside changed hunks. Svelte components and rune modules are outside that check. Inspect survivors and test observable behavior.
- For UI changes, run the affected Playwright specs and `pnpm --dir Goldfin_Components test:e2e` for shared components. Check both themes at 375px and 1280px, keyboard focus and reduced motion. Review visual differences against the intended states before accepting them. The automated Connector checks cover the list and Add dialog.

## Before pushing

1. Inspect `git diff --cached`. Pre-commit checks the staged content for secrets, whitespace and Go formatting. Fix the source and stage the intended changes again if a check fails.
2. Run `make check`. It includes security scans, shuffled Go tests with the race detector, and both web unit suites. Review `reports/go/coverage.html` for gaps. There is no coverage minimum.
3. Pre-push repeats `make lint` and both web unit suites. Fix failures before retrying. In the PR, report the regression test, relevant mutation results, visual evidence, and any checks skipped with reasons.
