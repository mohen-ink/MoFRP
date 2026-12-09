import test from 'node:test';
import assert from 'node:assert/strict';

import { classifyFiles } from './changed-components.mjs';

const none = { master: false, node: false, client: false, desktop: false };

test('docs and tooling changes do not mark any component', () => {
  assert.deepEqual(classifyFiles(['README.md', 'CHANGELOG.md', 'scripts/x.mjs', '.github/workflows/release.yml']), none);
});

test('master code and the embedded web console mark only master', () => {
  assert.deepEqual(classifyFiles(['cmd/master/main.go', 'internal/master/api/router.go']), { ...none, master: true });
  assert.deepEqual(classifyFiles(['apps/web/src/App.tsx']), { ...none, master: true });
});

test('node code marks only node', () => {
  assert.deepEqual(classifyFiles(['cmd/node/main.go', 'internal/node/agent.go']), { ...none, node: true });
});

test('client code also marks desktop because of the bundled sidecar', () => {
  assert.deepEqual(classifyFiles(['internal/client/updater.go']), {
    ...none,
    client: true,
    desktop: true,
  });
});

test('desktop-only changes do not mark the CLI client', () => {
  assert.deepEqual(classifyFiles(['apps/desktop/src/App.tsx']), { ...none, desktop: true });
});

test('shared UI code and root npm manifests mark master and desktop', () => {
  const expected = { ...none, master: true, desktop: true };
  assert.deepEqual(classifyFiles(['packages/shared/src/types.ts']), expected);
  assert.deepEqual(classifyFiles(['package.json']), expected);
  assert.deepEqual(classifyFiles(['package-lock.json']), expected);
});

test('shared pkg and go.mod mark every component', () => {
  const all = { master: true, node: true, client: true, desktop: true };
  assert.deepEqual(classifyFiles(['pkg/protocol/messages.go']), all);
  assert.deepEqual(classifyFiles(['go.mod']), all);
  assert.deepEqual(classifyFiles(['go.sum']), all);
});

test('mixed changes union correctly', () => {
  assert.deepEqual(classifyFiles(['internal/master/service/x.go', 'internal/node/agent.go', 'apps/desktop/src/App.tsx']), {
    master: true,
    node: true,
    client: false,
    desktop: true,
  });
});
