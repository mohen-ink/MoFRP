#!/usr/bin/env node
// Keep every version-bearing manifest in sync with the VERSION file.
//
//   node scripts/sync-version.mjs          # rewrite files
//   node scripts/sync-version.mjs --check  # fail when out of sync (CI)
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const targets = [
  'apps/desktop/src-tauri/tauri.conf.json',
  'apps/desktop/package.json',
];

const check = process.argv.includes('--check');

let version;
try {
  version = readFileSync(resolve(root, 'VERSION'), 'utf8').trim().replace(/^v/i, '');
} catch (err) {
  console.error(`[version] cannot read VERSION: ${err.message}`);
  process.exit(2);
}
if (!/^\d+\.\d+\.\d+$/.test(version)) {
  console.error(`[version] VERSION must look like vX.Y.Z, got "${version}"`);
  process.exit(2);
}

const stale = [];
for (const rel of targets) {
  const path = resolve(root, rel);
  const text = readFileSync(path, 'utf8');
  let json;
  try {
    json = JSON.parse(text);
  } catch (err) {
    console.error(`[version] ${rel} is not valid JSON: ${err.message}`);
    process.exit(2);
  }
  if (json.version === version) continue;
  stale.push({ rel, path, json, from: json.version });
}

if (stale.length === 0) {
  console.log(`[version] all manifests already at ${version}`);
  process.exit(0);
}

if (check) {
  console.error('[version] version files are out of sync with VERSION:');
  for (const s of stale) {
    console.error(`  ${s.rel}: ${s.from ?? '(missing)'} -> ${version}`);
  }
  console.error('Run `node scripts/sync-version.mjs` and commit the result.');
  process.exit(1);
}

for (const s of stale) {
  s.json.version = version;
  writeFileSync(s.path, `${JSON.stringify(s.json, null, 2)}\n`);
  console.log(`[version] ${s.rel}: ${s.from ?? '(missing)'} -> ${version}`);
}
