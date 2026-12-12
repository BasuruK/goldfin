import { execFileSync } from 'node:child_process';

export function changedRanges(base, cwd) {
  const git = (...args) => execFileSync('git', args, { cwd, encoding: 'utf8' });
  const tree = git('rev-parse', '--verify', '--end-of-options', `${base}^{tree}`).trim();
  const diff = (options, paths) =>
    git('--literal-pathspecs', 'diff', '--find-renames', ...options, tree, '--', ...paths);

  const entries = diff(
    ['--name-status', '-z', '--diff-filter=AMR'],
    ['src/lib', 'Goldfin_Components/src/lib']
  ).split('\0');
  const ranges = [];

  for (let i = 0; i < entries.length - 1;) {
    const status = entries[i++];
    const original = entries[i++];
    const file = status.startsWith('R') ? entries[i++] : original;
    if (!file.endsWith('.ts') || /\.(svelte|d)\.ts$/.test(file)) continue;
    if (file === 'Goldfin_Components/src/lib/index.ts') continue;

    const patch = diff(
      ['--no-color', '--no-ext-diff', '--no-textconv', '--unified=0', '--inter-hunk-context=0'],
      original === file ? [file] : [original, file]
    );
    for (const [, line, count = '1'] of patch.matchAll(
      /^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@/gm
    )) {
      if (count === '0') continue;
      ranges.push(`${file}:${line}-${Number(line) + Number(count) - 1}`);
    }
  }
  return ranges;
}

async function main(args) {
  if (args.length !== 2 || args[0] !== '--base' || !args[1]) {
    console.error('Usage: pnpm exec node scripts/mutation-ts.mjs --base <git-base>');
    process.exitCode = 1;
    return;
  }

  const mutate = changedRanges(args[1], process.cwd());
  if (mutate.length === 0) {
    console.log('No changed TypeScript lines to mutate.');
    return;
  }

  const { Stryker } = await import('@stryker-mutator/core');
  await new Stryker({ mutate, thresholds: { break: 80 } }).runMutationTest();
}

if (import.meta.main) await main(process.argv.slice(2));
