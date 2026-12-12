import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { test } from 'node:test';
import { changedRanges } from './mutation-ts.mjs';

function repository(t) {
  const cwd = mkdtempSync(join(tmpdir(), 'goldfin-mutation-'));
  t.after(() => rmSync(cwd, { recursive: true, force: true }));

  const git = (...args) => execFileSync('git', args, { cwd, encoding: 'utf8' }).trim();
  git('init', '-q');

  function write(file, contents) {
    const path = join(cwd, file);
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, contents);
  }

  return { cwd, git, write };
}

test('keeps both changed hunks and includes an added component helper', (t) => {
  const { cwd, git, write } = repository(t);
  const file = 'src/lib/sample file.ts';
  const helper = 'Goldfin_Components/src/lib/sample.ts';
  write(file, 'const first = 1\nconst middle = 2\nconst last = 3\n');
  git('add', '.');
  const base = git('write-tree');

  write(file, 'const first = 4\nconst middle = 2\nconst last = 6\n');
  write(helper, 'export const x = 1\nexport const y = 2\n');
  git('add', helper);

  assert.deepEqual(changedRanges(base, cwd).sort(), [
    `${helper}:1-2`,
    `${file}:1-1`,
    `${file}:3-3`
  ]);
});

test('skips deletion-only hunks, unchanged renames, runes and paths outside the scope', (t) => {
  const { cwd, git, write } = repository(t);
  write('src/lib/shorter.ts', 'const kept = 1\nconst removed = 2\n');
  write('src/lib/old.ts', 'const renamed = 3\n');
  git('add', '.');
  const base = git('write-tree');
  assert.deepEqual(changedRanges(base, cwd), []);

  write('src/lib/shorter.ts', 'const kept = 1\n');
  git('mv', 'src/lib/old.ts', 'src/lib/new.ts');
  write('src/lib/store.svelte.ts', 'const value = $state(1)\n');
  write('Goldfin_Components/src/lib/index.ts', 'export { default } from "./Component.svelte"\n');
  write('src/routes/helper.ts', 'const value = 1\n');
  git('add', '.');

  assert.deepEqual(changedRanges(base, cwd), []);
});
