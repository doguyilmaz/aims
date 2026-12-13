// Builds the npm package and optionally publishes it.
//
//   node scripts/npm/build.mjs v1.2.3 [--from <dir>] [--publish]
//
// --from takes the binaries from the release archives in <dir>: the signed and
// notarized ones the tapster hub published. Without it they come from
// GoReleaser's local output, which is fine for trying the package locally.
//
// @doguyilmaz/aims is one package: a small launcher and the binary for every
// supported platform, in bin/<platform>-<arch>/. One name on npm, no install
// scripts, and it works offline and with --ignore-scripts.
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { chmodSync, copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const args = process.argv.slice(2);
const tag = args[0];
const from = args.includes('--from') ? args[args.indexOf('--from') + 1] : null;
const flag = args.includes('--publish') ? '--publish' : null;
if (!/^v\d+\.\d+\.\d+(-[\w.]+)?$/.test(tag ?? '') || (args.includes('--from') && !from) || (flag && !from)) {
  console.error('usage: node scripts/npm/build.mjs vX.Y.Z [--from <dir>] [--publish]');
  process.exit(2);
}
const version = tag.slice(1);
const name = '@doguyilmaz/aims';
const out = join(root, 'dist', 'npm', 'aims');

// GoReleaser's names for a platform -> Node's (process.platform, process.arch).
const nodeOS = { darwin: 'darwin', linux: 'linux', windows: 'win32' };
const nodeCPU = { amd64: 'x64', arm64: 'arm64' };

// One { goos, goarch, path } per binary, from the release archives or GoReleaser's output.
function fromArchives(dir) {
  const sums = new Map();
  for (const line of readFileSync(join(dir, 'checksums.txt'), 'utf8').split(/\r?\n/)) {
    const match = /^([a-fA-F0-9]{64}) [ *](.+)$/.exec(line);
    if (!match) continue;
    if (sums.has(match[2])) throw new Error(`duplicate checksum for ${match[2]}`);
    sums.set(match[2], match[1].toLowerCase());
  }
  const work = mkdtempSync(join(tmpdir(), 'aims-npm-'));
  process.on('exit', () => rmSync(work, { recursive: true, force: true }));
  const found = [];
  for (const goos of Object.keys(nodeOS)) {
    for (const goarch of goos === 'windows' ? ['amd64'] : Object.keys(nodeCPU)) {
      const windows = goos === 'windows';
      const file = `aims_${version}_${goos}_${goarch}.${windows ? 'zip' : 'tar.gz'}`;
      const archive = join(dir, file);
      if (!sums.has(file)) throw new Error(`missing checksum for ${file}`);
      if (createHash('sha256').update(readFileSync(archive)).digest('hex') !== sums.get(file)) {
        throw new Error(`checksum mismatch for ${file}`);
      }
      const into = join(work, `${goos}-${goarch}`);
      mkdirSync(into);
      const exe = windows ? 'aims.exe' : 'aims';
      if (windows) execFileSync('unzip', ['-q', archive, exe, '-d', into]);
      else execFileSync('tar', ['-xzf', archive, '-C', into, exe]);
      found.push({ goos, goarch, path: join(into, exe) });
    }
  }
  return found;
}

const binaries = from
  ? fromArchives(from)
  : JSON.parse(readFileSync(join(root, 'dist', 'artifacts.json'), 'utf8'))
      .filter((a) => a.type === 'Binary' && a.extra?.ID === 'aims')
      .map((a) => ({ goos: a.goos, goarch: a.goarch, path: join(root, a.path) }));
if (binaries.length === 0) throw new Error(from ? `no aims archives in ${from}` : 'no binaries in dist/artifacts.json; run goreleaser first');

rmSync(out, { recursive: true, force: true });
const oses = new Set();
const cpus = new Set();
for (const b of binaries) {
  const os = nodeOS[b.goos];
  const cpu = nodeCPU[b.goarch];
  if (!os || !cpu) continue;
  const exe = os === 'win32' ? 'aims.exe' : 'aims';
  const dir = join(out, 'bin', `${os}-${cpu}`);
  mkdirSync(dir, { recursive: true });
  copyFileSync(b.path, join(dir, exe));
  chmodSync(join(dir, exe), 0o755);
  oses.add(os);
  cpus.add(cpu);
}

copyFileSync(join(root, 'scripts', 'npm', 'aims.js'), join(out, 'bin', 'aims.js'));
chmodSync(join(out, 'bin', 'aims.js'), 0o755);
// npm displays the README outside the repository. Resolve its assets and guides at the published tag.
writeFileSync(
  join(out, 'README.md'),
  readFileSync(join(root, 'README.md'), 'utf8')
    .replace(/\b(src|srcset)="(assets|docs\/static)\//g, `$1="https://raw.githubusercontent.com/doguyilmaz/aims/${tag}/$2/`)
    .replace(/(\]\(|href=")(LICENSE|(?:docs|skills|macos)\/)/g, `$1https://github.com/doguyilmaz/aims/blob/${tag}/$2`),
);
copyFileSync(join(root, 'LICENSE'), join(out, 'LICENSE'));
writeFileSync(
  join(out, 'package.json'),
  JSON.stringify(
    {
      name,
      version,
      description: 'CLI account switcher and token usage tracker for Claude Code and Codex. Automatically resume shared sessions on another account when you hit a limit.',
      license: 'MIT',
      homepage: 'https://aims.doguyilmaz.com',
      repository: { type: 'git', url: 'git+https://github.com/doguyilmaz/aims.git' },
      keywords: ['claude-code', 'codex', 'account-switcher', 'multi-account', 'failover', 'token-usage', 'usage-monitor', 'mcp', 'cli'],
      bin: { aims: 'bin/aims.js' },
      files: ['bin'],
      os: [...oses],
      cpu: [...cpus],
      engines: { node: '>=18' },
    },
    null,
    2,
  ) + '\n',
);
console.log(`built ${name}@${version} with ${binaries.length} binaries in ${out}`);

if (flag === '--publish') {
  // Publishing the same version twice fails; a re-run (of the release job, say) skips it.
  const published = (() => {
    try {
      execFileSync('npm', ['view', `${name}@${version}`, 'version'], { stdio: 'pipe' });
      return true;
    } catch {
      return false;
    }
  })();
  if (published) {
    console.log(`${name}@${version} is already on npm`);
  } else {
    // Provenance is up to the caller (NPM_CONFIG_PROVENANCE): npm accepts it
    // only from a public repository.
    const args = ['publish', '--access', 'public'];
    if (version.includes('-')) args.push('--tag', 'next');
    else if (olderThan(version, latestOnNpm())) args.push('--tag', 'older');
    execFileSync('npm', args, { cwd: out, stdio: 'inherit' });
  }
}

// latestOnNpm is the package's "latest" version, "" when it has none yet.
function latestOnNpm() {
  try {
    return execFileSync('npm', ['view', name, 'dist-tags.latest'], { stdio: 'pipe' }).toString().trim();
  } catch {
    return '';
  }
}

// olderThan reports whether release version a comes before b; releases
// published out of order must not move "latest" back.
function olderThan(a, b) {
  if (!/^\d+\.\d+\.\d+$/.test(b)) return false;
  const [x, y] = [a, b].map((v) => v.split('.').map(Number));
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] < y[i];
  return false;
}
