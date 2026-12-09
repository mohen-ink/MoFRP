#!/usr/bin/env node
// Compute which release components really changed between the previous tag and
// HEAD, then emit components.json for the GitHub release.
//
//   node scripts/changed-components.mjs --version v0.2.0 --out components.json
//   node scripts/changed-components.mjs --version v0.2.0 --github-output "$GITHUB_OUTPUT"
//
// The manifest is intentionally conservative: shared Go code (pkg/**, go.mod,
// go.sum) marks every binary as changed, and desktop tracks client because the
// Tauri installer bundles the client sidecar.
import { execFileSync } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');

/** Classify a list of repository-relative paths into release components. */
export function classifyFiles(files) {
  const components = { master: false, node: false, client: false, desktop: false };
  const markAll = () => {
    components.master = true;
    components.node = true;
    components.client = true;
    components.desktop = true;
  };

  for (const raw of files) {
    const file = raw.replace(/\\/g, '/');
    if (!file) continue;

    // Shared runtime/protocol code is linked into every Go binary; the
    // desktop app embeds the client sidecar, so it changes as well.
    if (file === 'go.mod' || file === 'go.sum' || file.startsWith('pkg/')) {
      markAll();
      continue;
    }
    // Shared UI code and root npm dependency changes are compiled into both the
    // embedded web console (master) and the desktop app.
    if (
      file.startsWith('packages/shared/') ||
      file === 'package.json' ||
      file === 'package-lock.json'
    ) {
      components.master = true;
      components.desktop = true;
      continue;
    }
    // The web console is compiled into the master binary.
    if (
      file.startsWith('cmd/master/') ||
      file.startsWith('internal/master/') ||
      file.startsWith('internal/store/') ||
      file.startsWith('apps/web/')
    ) {
      components.master = true;
      continue;
    }
    if (file.startsWith('cmd/node/') || file.startsWith('internal/node/')) {
      components.node = true;
      continue;
    }
    // Desktop bundles the client binary as its sidecar.
    if (file.startsWith('cmd/client/') || file.startsWith('internal/client/')) {
      components.client = true;
      components.desktop = true;
      continue;
    }
    if (file.startsWith('apps/desktop/')) {
      components.desktop = true;
    }
  }
  return components;
}

function git(args) {
  return execFileSync('git', args, { cwd: root, encoding: 'utf8' }).trim();
}

function resolvePreviousTag(explicit) {
  if (explicit) return explicit;
  try {
    // HEAD points at the release commit; its parent carries the previous tag.
    return git(['describe', '--tags', '--abbrev=0', '--match', 'v[0-9]*', 'HEAD^']);
  } catch {
    return '';
  }
}

function changedFiles(previous) {
  const out = git(['diff', '--name-only', `${previous}..HEAD`]);
  return out.split('\n').map((line) => line.trim()).filter(Boolean);
}

function parseArgs(argv) {
  const args = { version: '', base: '', out: '', githubOutput: '', all: false };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--all') args.all = true;
    else if (arg === '--version') args.version = argv[++i] ?? '';
    else if (arg === '--base') args.base = argv[++i] ?? '';
    else if (arg === '--out') args.out = argv[++i] ?? '';
    else if (arg === '--github-output') args.githubOutput = argv[++i] ?? '';
    else throw new Error(`unknown argument: ${arg}`);
  }
  return args;
}

function main() {
  const args = parseArgs(process.argv.slice(2));
  let version = args.version.trim();
  if (!version) {
    version = readFileSync(resolve(root, 'VERSION'), 'utf8').trim();
  }

  const previous = args.all ? '' : resolvePreviousTag(args.base.trim());
  let components;
  if (!previous) {
    // First release (or forced): assume every artifact differs.
    components = { master: true, node: true, client: true, desktop: true };
  } else {
    components = classifyFiles(changedFiles(previous));
  }

  const manifest = { version, previous: previous || undefined, components };
  const json = `${JSON.stringify(manifest, null, 2)}\n`;

  if (args.out) {
    writeFileSync(resolve(process.cwd(), args.out), json);
  } else {
    process.stdout.write(json);
  }

  if (args.githubOutput) {
    const lines = Object.entries(components).map(([name, changed]) => `${name}=${changed}`);
    lines.push(`previous=${previous}`);
    writeFileSync(args.githubOutput, `${lines.join('\n')}\n`, { flag: 'a' });
  }

  const changed = Object.entries(components)
    .filter(([, value]) => value)
    .map(([name]) => name);
  console.error(
    `[components] ${version}: ${changed.length ? changed.join(', ') : 'no component changes'}` +
      (previous ? ` (since ${previous})` : ' (no previous tag)'),
  );
}

// Only run the CLI when executed directly, so tests can import classifyFiles.
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    main();
  } catch (err) {
    console.error(`[components] ${err.message}`);
    process.exit(1);
  }
}
