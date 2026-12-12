import { execFileSync, spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const webDirectories = new Set(['src', 'tests', 'e2e', 'scripts']);
const webExtensions = /\.(?:[cm]?[jt]s|[jt]sx|svelte|css|html)$/;
const webConfiguration = /^(?:package|tsconfig|\.prettierrc)\.json$/;

function gitFiles(args) {
  return execFileSync('git', args, { encoding: 'utf8' }).split('\0').filter(Boolean);
}

function comparisonBase() {
  const eventPath = process.env.GITHUB_EVENT_PATH;
  if (eventPath) {
    // CI checks out the PR merge commit, or the new tip of main on a push.
    const event = JSON.parse(readFileSync(eventPath, 'utf8'));
    const base = event.pull_request?.base.sha ?? event.before;
    if (base) return base;
  }

  for (const ref of ['origin/main', 'main']) {
    const mergeBase = spawnSync('git', ['merge-base', 'HEAD', ref], { encoding: 'utf8' });
    if (mergeBase.status === 0) return mergeBase.stdout.trim();
  }
  return 'HEAD';
}

const base = comparisonBase();
const tracked = /^0+$/.test(base)
  ? gitFiles(['ls-files', '-z'])
  : gitFiles(['diff', '--name-only', '--no-renames', '--diff-filter=ACMT', '-z', base, '--']);
const untracked = gitFiles(['ls-files', '--others', '--exclude-standard', '-z']);
const files = [...new Set([...tracked, ...untracked])].filter((path) => {
  const packagePath = path.replace(/^Goldfin_Components\//, '');
  const inWebDirectory =
    !packagePath.includes('/') || webDirectories.has(packagePath.split('/')[0]);
  return (inWebDirectory && webExtensions.test(packagePath)) || webConfiguration.test(packagePath);
});

if (files.length > 0) {
  const prettier = fileURLToPath(import.meta.resolve('prettier/bin/prettier.cjs'));
  const result = spawnSync(process.execPath, [prettier, '--check', '--', ...files], {
    stdio: 'inherit'
  });
  if (result.error) throw result.error;
  process.exitCode = result.status ?? 1;
}
