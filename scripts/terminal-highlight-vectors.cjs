'use strict';
// Writes the test vectors that keep the native Terminal's highlighting
// (internal/nativeui/terminal/highlight) equal to the page's:
//   node scripts/terminal-highlight-vectors.cjs
// Lines come from the page's own highlighting tests plus a fictional corpus.
const fs = require('node:fs'), vm = require('node:vm'), path = require('node:path');
const root = path.join(__dirname, '..');
const context = { performance: { now: () => 0 } };
vm.createContext(context);
for (const name of ['terminal-shell-syntax.js', 'terminal-syntax-rules.js', 'terminal-highlight.js'])
  vm.runInContext(fs.readFileSync(path.join(root, 'web/assets', name), 'utf8'), context);
const H = context.NTTerminalHighlight, R = context.NTKTerminalSyntaxRules, S = context.NTKTerminalShellSyntax;

const lines = new Set();
for (const name of ['terminal-highlight.test.cjs', 'terminal-highlight-universal.test.cjs', 'terminal-shell-syntax.test.cjs', 'terminal-syntax-rules.test.cjs', 'terminal-local-shells.test.cjs']) {
  const source = fs.readFileSync(path.join(__dirname, name), 'utf8');
  for (const m of source.matchAll(/'((?:[^'\\\n]|\\.)*)'|"((?:[^"\\\n]|\\.)*)"/g)) {
    let value;
    try { value = JSON.parse('"' + (m[1] ?? m[2]).replace(/\\'/g, "'").replace(/(^|[^\\])"/g, '$1\\"') + '"'); } catch (_) { continue; }
    if (value.length < 3 || value.length > 400 || /[\r\n\u0000-\u0008]/.test(value) || !/[A-Za-z0-9]/.test(value)) continue;
    lines.add(value);
  }
}
for (const line of [
  'switch01# show interfaces status', 'SW1(config-if)# no shutdown', 'admin@fw01 ~ % ls -la', '<HUAWEI>display version', '[~HUAWEI-GigabitEthernet0/0/1]',
  'Gi1/0/1    connected    10   a-full a-1000 10/100/1000BaseTX', 'Gi1/0/2    notconnect   1      auto   auto 10/100/1000BaseTX',
  'GigabitEthernet0/1 is up, line protocol is up', 'Vlan10    192.0.2.1    YES manual up    up', 'port1  static  192.0.2.10  255.255.255.0  up',
  '    set ip 192.0.2.1 255.255.255.0', '    set allowaccess ping https ssh', '    set description "Uplink to core"', 'config system interface', '    edit "port1"', '    next', 'end',
  'interface GigabitEthernet1/0/1', ' switchport mode trunk', ' switchport trunk allowed vlan 10,20,30', ' spanning-tree portfast', '! Last change by admin',
  '64 bytes from 192.0.2.1: icmp_seq=1 ttl=64 time=0.512 ms', '4 packets transmitted, 4 received, 0% packet loss, time 3004ms', '4 packets transmitted, 0 received, 100% packet loss',
  'Success rate is 100 percent (5/5), round-trip min/avg/max = 1/2/4 ms', 'Request timed out.', 'Reply from 192.0.2.1: bytes=32 time<1ms TTL=128',
  '2026-12-05T10:15:00Z fw01 kernel: ERROR link down on eth0', 'Dec  5 10:15:00 host1 sshd[1234]: WARNING possible break-in attempt', '[INFO] service started',
  '%LINK-3-UPDOWN: Interface GigabitEthernet0/1, changed state to down', '%SYS-5-CONFIG_I: Configured from console by admin on vty0 (192.0.2.50)',
  'level=error msg="connection refused"', '{"level":"info","msg":"ready"}', 'bash: foo: command not found', 'ls: cannot access /tmp/x: No such file or directory',
  "'foo' is not recognized as an internal or external command,", '[OK]', 'Building configuration...', 'Destination filename [startup-config]?',
  '192.0.2.2       4 65001     100     120       10    0    0 01:02:03 Established', '192.0.2.3       4 65002       0       0        0    0    0 never    Active',
  '192.0.2.4        1   FULL/DR         00:00:35    192.0.2.4       Gi0/0', '   Active: active (running) since Fri 2026-12-04 08:00:00 UTC; 1 day ago',
  '   Active: failed (Result: exit-code)', 'HTTP/1.1 200 OK', 'HTTP/1.1 404 Not Found', 'HTTP/2 503', '<11>1 2026-12-05T10:00:00Z host app - - - failed',
  'Visit https://example.com/docs?id=1 for details.', 'Copy to \\\\fileserver.example.com\\share\\configs\\sw1.cfg', 'scp backup.tar.gz admin@192.0.2.20:/srv/backups/',
  'MAC 00:1a:2b:3c:4d:5e on port 3', 'aabb.cc00.0110 DYNAMIC Gi1/0/3', 'fe80::1%eth0 and 2001:db8::/32', '192.0.2.10:443 ESTABLISHED', 'Firmware version 7.2.5 build 1517',
  'Last login: Fri Dec  4 08:00:00 2026 from 192.0.2.50', 'State: up   Speed: 1000   Duplex: full', 'mtu 1500 qdisc fq_codel state UP mode DEFAULT group default qlen 1000',
  'eth0: <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500', 'Permission denied (publickey,password).', 'ssh: connect to host 192.0.2.1 port 22: Connection refused',
  'set security zones security-zone trust interfaces ge-0/0/1.0', 'ae0.100  up  up  inet 192.0.2.33/30', 'xe-0/0/0  up  down', 'Te1/1/1  disabled  1  full  10G',
  'PS C:\\Users\\admin> Get-NetIPAddress -AddressFamily IPv4 | Where-Object { $_.InterfaceAlias -eq "Ethernet" }', 'PS C:\\> $x = 42; Write-Host "Value: $x" # done',
  'C:\\Windows\\system32>ipconfig /all', 'C:\\>echo %PATH% & dir /b "C:\\Program Files"', 'C:\\>rem this is a comment', '   IPv4 Address. . . . . . . . . . . : 192.0.2.15(Preferred)',
  'Ethernet adapter Ethernet0:', 'Windows IP Configuration', '   Media State . . . . . . . . . . . : Media disconnected', 'Status   Name               DisplayName',
  'Running  WinRM              Windows Remote Management (WS-Manag...', 'Stopped  Spooler            Print Spooler',
  'echo $HOME && cd /tmp || exit 1 # comment', 'if [ -f /etc/hosts ]; then cat /etc/hosts; fi', 'export PATH=$(pwd)/bin:$PATH',
  'my $count = scalar(@items); die "no items" unless $count;', 'use strict; use warnings;', 'SELECT name FROM users WHERE id = 1;', 'DROP TABLE logs; -- error',
  'Connection to 192.0.2.1 closed.', 'Warning: Permanently added \'192.0.2.1\' (ED25519) to the list of known hosts.', 'access denied', 'authentication failed for user admin',
  'The quick brown fox is down by the river', 'Error: interface port9 not found', 'connected to 192.0.2.1 on port 23', 'Gi1/0/1 up/down', 'status: down', 'admin state: enabled',
]) lines.add(line);

// Pairs of lines on one line, upper-cased lines and indented lines widen the
// coverage of positions and case without inventing new content.
const base = [...lines];
for (let i = 0; i + 1 < base.length; i += 2) lines.add(base[i] + '  ' + base[i + 1]);
for (let i = 0; i < base.length; i += 3) lines.add(base[i].toUpperCase());
for (let i = 1; i < base.length; i += 3) lines.add('   ' + base[i]);
const corpus = [...lines].filter(line => line.length <= 4096);
const configs = [
  { name: 'universal' }, { name: 'universal-always', options: { prompt: 'always' } }, { name: 'universal-off', options: { prompt: 'off' } },
  { name: 'universal-no-url', rules: { url: false, prompt: false } },
  ...R.BUILT_IN.map(set => ({ name: 'ruleset-' + set.id, ruleset: set.id })),
  { name: 'ruleset-standard-always', ruleset: 'standard', options: { prompt: 'always' } },
  { name: 'ruleset-network-noprompt', ruleset: 'network', options: { promptRule: false } },
  { name: 'ruleset-network-off', ruleset: 'network', options: { prompt: 'off', promptRule: false } },
  { name: 'ruleset-network-off-rule', ruleset: 'network', options: { prompt: 'off' } },
  { name: 'custom-msyn', custom: { name: 'Custom', regex: true, caseSensitive: false, rules: { red: '[^[:alnum:]](fail(ed)?|down)[^[:alnum:]]', green: '¨([a-z]+)#', yellow: '\\<vlan\\>', blue: '[]x]+', magenta: '[^\\]"[^"]*"', cyan: '[[:digit:]]+ms', underline: 'https?://[^ ]+' } } },
  { name: 'custom-words', custom: { name: 'Words', regex: false, caseSensitive: true, rules: { red: 'ERROR,failed, not found', green: 'OK,up', yellow: '', blue: 'vlan', magenta: '', cyan: 'show ip', underline: '' } } },
  { name: 'powershell', language: 'powershell' }, { name: 'cmd', language: 'cmd' },
];
const out = { lines: corpus, configs: [] };
for (const c of configs) {
  const set = c.ruleset ? R.builtIn(c.ruleset) : c.custom ? R.normalize(c.custom) : null;
  const matcher = set ? R.compile(set) : null;
  const results = corpus.map(line => Array.from(H.analyze(line, c.language, c.rules, matcher, c.options || {}), hit => [hit.start, hit.end, hit.kind]));
  out.configs.push({ name: c.name, language: c.language || '', rules: c.rules || null, ruleset: c.ruleset || '', custom: c.custom || null, options: c.options || {}, results });
}
// The rule converter on its own (MobaXterm patterns).
out.convert = ['[]x]', '[^\\]', '[[:alpha:]_]+', '\\<word\\>', '(?i)abc', 'a\\', '[a/b]', '[\\d\\w]', '[unclosed', '¨start'].map(p => [p, R.convert(p).source, R.convert(p).caseless]);
fs.writeFileSync(path.join(root, 'internal/nativeui/terminal/highlight/testdata/vectors.json'), JSON.stringify(out) + '\n');
// The built-in rule sets, embedded by the Go package (one source: the page's list).
fs.writeFileSync(path.join(root, 'internal/nativeui/terminal/highlight/builtin.json'), JSON.stringify(R.BUILT_IN, null, 1) + '\n');
console.log(corpus.length + ' lines x ' + configs.length + ' configurations');
