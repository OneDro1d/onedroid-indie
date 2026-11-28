// Generates the parity fixture: a Claude Code projects folder with made-up transcripts.
// Nothing in it is real: ids, folders, branches and texts are invented, the numbers come
// from a seeded generator. Deterministic: the same seed writes the same bytes.
//
//   node tools/parity/gen-fixtures.mjs [outDir]   (default testdata/parity/projects)
//
// It covers what this kit and the original implementation must count alike: messages written over several lines
// (counted once, at the most output), a top level of zeros with iterations, 1-hour cache
// writes, fast mode, dated and provider-prefixed model ids, <synthetic> messages, lines a
// resumed session carried over, sub-agents and workflow agents, prompts, tool results,
// rate-limit events, a malformed line, a CRLF line and a last line still being written.
// Left out on purpose: one message id on non-consecutive lines (Valor counts it once,
// the original twice; see internal/transcript TestReadFileTable).
import fs from 'node:fs';
import path from 'node:path';

const out = path.resolve(process.argv[2] || 'testdata/parity/projects');
let seed = 0x5eed1a;
const rnd = () => { seed = (seed + 0x6d2b79f5) | 0; let t = Math.imul(seed ^ (seed >>> 15), 1 | seed); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
const int = (lo, hi) => lo + Math.floor(rnd() * (hi - lo + 1));
const pick = (xs) => xs[int(0, xs.length - 1)];
const hex = (n) => Array.from({ length: n }, () => '0123456789abcdef'[int(0, 15)]).join('');
const uuid = () => `${hex(8)}-${hex(4)}-4${hex(3)}-a${hex(3)}-${hex(12)}`;

const MODELS = ['claude-opus-5-5', 'claude-opus-5-5-20261001', 'claude-sonnet-5-5', 'us.anthropic.claude-sonnet-4-5-20250929-v1:0', 'claude-haiku-5-5', 'claude-haiku-4-5-20251001', 'claude-opus-4-8[1m]', 'claude-fable-5'];
let clock = Date.parse('2026-10-20T08:00:00.000Z');
const tick = () => { clock += int(1, 90) * 1000; return new Date(clock).toISOString(); };

function usage({ zeros = false, fast = false } = {}) {
  const one = () => {
    const cw = rnd() < 0.5 ? int(0, 30000) : 0;
    const u = { input_tokens: int(1, 4000), output_tokens: int(1, 3000), cache_read_input_tokens: int(0, 200000), cache_creation_input_tokens: cw };
    if (cw && rnd() < 0.7) { const h = int(0, cw); u.cache_creation = { ephemeral_1h_input_tokens: h, ephemeral_5m_input_tokens: cw - h }; }
    return u;
  };
  const u = zeros ? { input_tokens: 0, output_tokens: 0, cache_read_input_tokens: 0, cache_creation_input_tokens: 0, iterations: [one(), one()] } : one();
  if (fast) u.speed = 'fast';
  return u;
}

const TOOLS = [
  () => ({ type: 'tool_use', id: `toolu_${hex(12)}`, name: 'Bash', input: { command: `git -C /home/dev/work/${pick(['alpha', 'beta'])} status` } }),
  () => ({ type: 'tool_use', id: `toolu_${hex(12)}`, name: 'Edit', input: { file_path: `/home/dev/work/alpha/src/file${int(1, 9)}.go`, old_string: 'placeholder', new_string: 'placeholder two' } }),
  () => ({ type: 'tool_use', id: `toolu_${hex(12)}`, name: 'Read', input: { file_path: `/tmp/scratch/notes${int(1, 9)}.txt` } }),
];

function assistantLines(base, { model, zeros, fast, parts, noId }) {
  const id = noId ? null : `msg_${hex(20)}`;
  const req = `req_${hex(16)}`;
  const u = usage({ zeros, fast });
  const at = tick();
  const lines = [];
  // One line per content block; the output grows as blocks stream, the last line need not be the largest.
  const outs = Array.from({ length: parts }, (_, i) => Math.max(1, Math.round(u.output_tokens * (i + 1) / parts)));
  if (parts > 2 && rnd() < 0.4) [outs[parts - 1], outs[parts - 2]] = [outs[parts - 2], outs[parts - 1]];
  for (let i = 0; i < parts; i++) {
    const uu = JSON.parse(JSON.stringify(u));
    if (!zeros) uu.output_tokens = outs[i];
    const block = i === 0 && rnd() < 0.5 ? { type: 'thinking', thinking: 'placeholder thinking', signature: hex(16) } : rnd() < 0.5 ? { type: 'text', text: `placeholder answer ${int(1, 999)}` } : pick(TOOLS)();
    lines.push({ ...base, type: 'assistant', uuid: uuid(), timestamp: at, requestId: req, message: { ...(id ? { id } : {}), type: 'message', role: 'assistant', model, content: [block], stop_reason: i === parts - 1 ? 'end_turn' : null, usage: uu } });
  }
  return lines;
}

function session(dir, sid, { cwd, branch, turns, carried = 0, sub = false, file = null }) {
  const lines = [];
  const base = { sessionId: sid, cwd, gitBranch: branch, version: '2.1.300', userType: 'external', isSidechain: sub };
  for (let i = 0; i < carried; i++) lines.push(...assistantLines({ ...base, sessionId: `older-${hex(8)}` }, { model: pick(MODELS), parts: 1 }));
  if (!sub) lines.push({ ...base, type: 'user', uuid: uuid(), timestamp: tick(), message: { role: 'user', content: `placeholder prompt ${int(1, 99)}` } });
  for (let i = 0; i < turns; i++) {
    const r = rnd();
    if (r < 0.06) { lines.push(...assistantLines(base, { model: '<synthetic>', parts: 1 }).map((l) => ({ ...l, message: { ...l.message, usage: { input_tokens: 0, output_tokens: 0, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 } } }))); continue; }
    if (r < 0.09) { lines.push({ type: 'rate_limit_event', timestamp: tick(), sessionId: sid, rate_limit_info: { five_hour: { utilization: int(1, 99) / 100 } } }); continue; }
    if (r < 0.13) { lines.push({ type: 'summary', summary: 'placeholder summary', leafUuid: uuid() }); continue; }
    lines.push(...assistantLines(base, { model: pick(MODELS), zeros: rnd() < 0.08, fast: rnd() < 0.12, parts: int(1, 4), noId: rnd() < 0.03 }));
    if (rnd() < 0.6) lines.push({ ...base, type: 'user', uuid: uuid(), timestamp: tick(), message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: `toolu_${hex(12)}`, content: 'placeholder tool output' }] }, toolUseResult: { stdout: 'placeholder' } });
  }
  const f = file || path.join(dir, `${sid}.jsonl`);
  fs.mkdirSync(path.dirname(f), { recursive: true });
  return { f, text: lines.map((l) => JSON.stringify(l)).join('\n') + '\n' };
}

fs.rmSync(out, { recursive: true, force: true });
const writes = [];
const projA = path.join(out, '-home-dev-work-alpha');
const projB = path.join(out, '-home-dev-work-beta');
const projN = path.join(out, '-home-dev-notepad');
const sids = Array.from({ length: 6 }, () => uuid());
writes.push(session(projA, sids[0], { cwd: '/home/dev/work/alpha', branch: 'feat/ALPHA-12-reader', turns: 60 }));
writes.push(session(projA, sids[1], { cwd: '/home/dev/work/alpha', branch: 'main', turns: 40, carried: 5 }));
writes.push(session(projB, sids[2], { cwd: '/home/dev/work/beta', branch: 'fix/BETA-3', turns: 50 }));
writes.push(session(projN, sids[3], { cwd: '/home/dev/notepad', branch: 'main', turns: 45, carried: 3 }));
// Sub-agents of session 0 (one with its meta), a workflow agent of session 3.
writes.push(session(null, sids[0], { cwd: '/home/dev/work/alpha', branch: 'feat/ALPHA-12-reader', turns: 25, sub: true, file: path.join(projA, sids[0], 'subagents', `agent-${hex(16)}.jsonl`) }));
writes.push(session(null, sids[0], { cwd: '/home/dev/work/alpha', branch: 'feat/ALPHA-12-reader', turns: 15, sub: true, file: path.join(projA, sids[0], 'subagents', `agent-${hex(16)}.jsonl`) }));
writes.push(session(null, sids[3], { cwd: '/home/dev/notepad', branch: 'main', turns: 20, sub: true, file: path.join(projN, sids[3], 'subagents', 'workflows', 'wf_1', `agent-${hex(16)}.jsonl`) }));
// A session whose last line is still being written (no line break) and holds a malformed line and a CRLF line.
const w = session(projB, sids[4], { cwd: '/home/dev/work/beta', branch: 'fix/BETA-3', turns: 30 });
const ls = w.text.trimEnd().split('\n');
ls.splice(5, 0, '{"type":"assistant","message":{"id":"broken"');
ls[8] = `${ls[8]}\r`;
const tail = JSON.stringify(assistantLines({ sessionId: sids[4], cwd: '/home/dev/work/beta' }, { model: 'claude-opus-5-5', parts: 1 })[0]);
w.text = `${ls.join('\n')}\n${tail.slice(0, Math.floor(tail.length / 2))}`;
writes.push(w);
for (const { f, text } of writes) fs.writeFileSync(f, text);
const sub0 = path.join(projA, sids[0], 'subagents');
const first = fs.readdirSync(sub0).find((n) => n.endsWith('.jsonl'));
fs.writeFileSync(path.join(sub0, first.replace(/\.jsonl$/, '.meta.json')), JSON.stringify({ agentType: 'general-purpose', description: 'placeholder task' }));
console.log(`wrote ${writes.length} transcripts under ${out}`);
