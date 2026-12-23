// SPDX-License-Identifier: Apache-2.0

package ui

// pageHTML is the whole page: one template, inline CSS, no script, nothing fetched from anywhere.
const pageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
{{if .Refresh}}<meta http-equiv="refresh" content="{{.Refresh}}">{{end}}
<style>
:root{--bg:#fbfaf7;--fg:#1d1d1b;--muted:#6b6a64;--card:#fff;--line:#e4e1d8;--accent:#8a4b0f;--bad:#b42318;--badbg:#fdecea;--warn:#8a5a00;--warnbg:#fff4d6;--ok:#1a7f37;--code:#f1eee6}
@media (prefers-color-scheme:dark){:root{--bg:#161614;--fg:#ecebe6;--muted:#a3a29b;--card:#1f1f1c;--line:#34332e;--accent:#e0a35c;--bad:#ff8a80;--badbg:#3a1d1a;--warn:#f0c060;--warnbg:#3a3018;--ok:#6fd38a;--code:#2a2925}}
*{box-sizing:border-box}
body{background:var(--bg);color:var(--fg);font:14px/1.5 system-ui,-apple-system,Segoe UI,sans-serif;margin:0;padding:16px}
main{max-width:1180px;margin:0 auto}
header{display:flex;flex-wrap:wrap;gap:12px;align-items:baseline;border-bottom:1px solid var(--line);padding-bottom:8px;margin-bottom:12px}
header nav a{margin-right:12px}
.brand{font-size:17px;font-weight:700;letter-spacing:-.02em;white-space:nowrap;margin-right:8px}
.brand .product{font-weight:600;margin-left:.35em}
.wordmark{white-space:nowrap;font-family:Inter,"Helvetica Neue",Helvetica,Arial,"Liberation Sans",sans-serif}
.wm-1d{position:relative;z-index:0;padding:0 .1em;margin-left:.06em;letter-spacing:-.04em;color:#FAFAF9}
.wm-1d::before{content:'';position:absolute;z-index:-1;width:1.4em;height:1.4em;left:50%;top:52%;transform:translate(-50%,-50%);background:#E8590C;border-radius:50%}
.ext{margin-left:12px}.links{margin-left:auto;white-space:nowrap}
header .muted{flex-basis:100%}
h1{font-size:18px;margin:12px 0 6px;word-break:break-all}h2{font-size:15px;margin:22px 0 6px}
a{color:var(--accent)}
.muted{color:var(--muted)}
.wrap{overflow-x:auto}
table{border-collapse:collapse;width:100%;font-size:13px}
th,td{border-bottom:1px solid var(--line);padding:4px 6px;text-align:left;vertical-align:top}
th{color:var(--muted);font-weight:600}
td.sum{white-space:pre-wrap;word-break:break-word}
code,.mono{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12.5px}
code{background:var(--code);padding:1px 4px;border-radius:4px}
.bad{color:var(--bad)}.ok{color:var(--ok)}
tr.gap td,tr.refused td{background:var(--badbg)}tr.pause td{background:var(--warnbg)}
tr.hit td{background:var(--warnbg);font-weight:600}
.box{border:1px solid var(--line);background:var(--card);border-radius:6px;padding:8px 10px;margin:8px 0}
.warnbox{border-color:var(--warn);background:var(--warnbg)}
.badbox{border-color:var(--bad);background:var(--badbg)}
form.inline{display:flex;flex-wrap:wrap;gap:8px;align-items:center;margin:6px 0}
input[type=text]{font:inherit;padding:4px 6px;border:1px solid var(--line);border-radius:4px;background:var(--card);color:var(--fg);min-width:16em}
button{font:inherit;padding:4px 12px;border-radius:4px;border:1px solid var(--accent);background:var(--card);color:var(--accent);cursor:pointer}
button.stop{border-color:var(--bad);color:var(--bad)}
</style>
</head>
<body>
<main>
<header><span class="brand"><span class="wordmark" aria-label="OneDroid">OneDro<span class="wm-1d">1d</span></span><span class="product">Indie</span></span><nav><a href="/">Sessions</a><a href="/alerts">Alerts</a><a href="/costs">Costs</a><a href="/tests">Tests</a></nav><span class="links"><a class="ext" href="https://github.com/OneDro1d/onedroid-indie" rel="noopener noreferrer">GitHub</a><a class="ext" href="https://onedroid.ai" rel="noopener noreferrer">onedroid.ai</a></span>
<span class="muted">read-only on {{.Store}} · drawn {{.Now}} · {{if .Refresh}}refreshes every {{.Refresh}} s{{else}}reload to refresh{{end}}</span></header>
{{range .Warnings}}<div class="box warnbox">{{.}}</div>{{end}}

{{if eq .View "index"}}
<h2>Is it recording?</h2>
{{if .DoctorChecking}}<p class="muted">Checking: the hooks, and the newest sessions' records against Claude Code's transcripts. This page shows the result when it refreshes.</p>
{{else if .DoctorOK}}<p class="ok">OK: every hook is installed and runs, and each checked session's record matches Claude Code's transcript.</p>
<p class="muted">Checked at {{.DoctorAt}}, and again at most every 30 seconds while this page is open.</p>
{{else}}<div class="wrap"><table><tr><th>Severity</th><th>Session</th><th>Finding</th></tr>
{{range .Findings}}<tr{{if ne .Severity "note"}} class="gap"{{end}}><td>{{.Severity}}</td><td class="mono">{{if .Session}}<a href="/session?id={{.Session}}">{{.Session}}</a>{{end}}</td><td class="sum">{{.Text}}</td></tr>{{end}}
</table></div>
<p class="muted">The same findings as <code>onedroid doctor</code>, checked at {{.DoctorAt}}, and again at most every 30 seconds while this page is open. The page writes nothing, so a gap found here is recorded only when <code>onedroid doctor</code> runs.</p>{{end}}

<h2>Credential alerts{{if .OpenAlerts}} <span class="bad">({{.OpenAlerts}} open)</span>{{end}}</h2>
{{if .Alerts}}{{template "alerts" .Alerts}}<p><a href="/alerts">All alerts</a> · change a status with <code>onedroid alerts ack|fp &lt;id&gt;</code></p>
{{else}}<p class="muted">No open alert.</p>{{end}}

<h2>Sessions</h2>
{{if .Sessions}}<div class="wrap"><table><tr><th>Session</th><th>Folder</th><th><a href="{{.SortStarted.Href}}">Started</a>{{.SortStarted.Arrow}}</th><th><a href="{{.SortLast.Href}}">Last event</a>{{.SortLast.Arrow}}</th><th>Last prompt</th><th>Last reply</th><th>State</th><th>Events</th><th>Gaps</th><th>Claims, last turn</th><th>Verdict at the last Stop</th></tr>
{{range .Sessions}}<tr{{if or .Gaps .Contradicted}} class="gap"{{else if .Paused}} class="pause"{{end}}><td class="mono"><a href="/session?id={{.ID}}">{{.ID}}</a></td><td class="mono sum">{{.Folder}}</td><td>{{.Started}}</td><td>{{.Last}}</td><td class="sum">{{.Prompt}}</td><td class="sum">{{.Reply}}</td><td>{{.State}}</td><td>{{.Events}}</td><td>{{.Gaps}}</td><td>{{.Claims}}</td><td>{{.Verdict}}</td></tr>{{end}}
</table></div>
<p class="muted">Click Started or Last event to sort by it; again to reverse. The folder is read from Claude Code's transcript of the session; the prompt and the reply are the record's, redacted.</p>
{{else}}<p class="muted">No recorded sessions. Run <code>onedroid init --claude</code>, then start Claude Code.</p>{{end}}
{{end}}

{{if eq .View "costs"}}
<h1>Costs</h1>
<div class="box warnbox"><b>These are list-price estimates, not a bill.</b> Tokens are priced at the list price of each message's day (prices of {{.Cost.PricesOf}}), as if billed per token: subscriptions, discounts and batch prices are not modelled. Read-only: the same numbers as <code>onedroid report --by day|session|repo|commit</code>.</div>

<h2>Per day (UTC): ESTIMATE</h2>
{{template "costtable" .Cost.Day}}
<h2>Per session: ESTIMATE</h2>
{{if .Cost.Session.Rows}}<div class="wrap"><table><tr><th>Session</th><th>In</th><th>Out</th><th>Cache read</th><th>Cache write</th><th>Messages</th><th>List price</th></tr>
{{range .Cost.Session.Rows}}<tr><td class="mono"><a href="/session?id={{.Name}}">{{.Name}}</a></td><td>{{.In}}</td><td>{{.Out}}</td><td>{{.CacheRead}}</td><td>{{.CacheWrite}}</td><td>{{.Lines}}</td><td{{if .Unpriced}} class="bad"{{end}}>{{.USD}}</td></tr>{{end}}
<tr><th>Total</th><td colspan="5"></td><th>{{.Cost.Session.Total}}</th></tr></table></div>
{{else}}<p class="muted">No transcript of a recorded session was found.</p>{{end}}
<p class="muted">{{.Cost.Basis}}</p>

<h2>Per repo (from commits' <code>Valor:</code> lines)</h2>
{{if .Cost.NoRepos}}<p class="muted">No repository to read: start this page inside a git repository, or with <code>onedroid ui --repo PATH</code> (repeat for several).</p>
{{else}}{{template "costtable" .Cost.Repo}}
<h2>Per commit (from <code>Valor:</code> lines)</h2>
{{template "costtable" .Cost.Commit}}
<p class="muted">{{.Cost.ValorBasis}} Repositories read: {{range .Cost.Repos}}<code>{{.}}</code> {{end}}</p>{{end}}
{{range .Cost.Notes}}<p class="muted">{{.}}</p>{{end}}
{{end}}

{{if eq .View "tests"}}
<h1>Tests</h1>
<div class="box">Results of <code>onedroid test</code> (the open basic pack, a smoke test, not a certificate) and of the runner. Each pass list's signature is checked here, offline, on every load. A valid signature proves only that the list was not changed after signing; it does not prove the checks ran as written. Read-only.</div>
<h2>Pass lists</h2>
{{range .Tests.Lists}}<div class="box{{if not .OK}} badbox{{end}}">
<p><b>{{.Pack}}</b> · {{.Created}} · {{.Source}}{{if .Request}} · request {{.Request}}{{end}}<br>
{{if .OK}}<span class="ok">signature verifies</span>{{else}}<span class="bad">does NOT verify</span>{{end}}{{if .OwnKey}} · signed by this machine's key{{else if .OK}} · signed by another key (a list from another machine, or this machine's key was replaced){{end}}<br>
<span class="muted">agent {{.Agent}} · kit {{.Kit}} · machine {{.Machine}} · <span class="mono">{{.File}}</span></span></p>
{{range .Problems}}<p class="bad">{{.}}</p>{{end}}
{{if .Results}}<div class="wrap"><table><tr><th>Scenario</th><th>Verdict</th><th>Runs passed</th><th>Tokens</th><th>Cost (list price)</th><th></th></tr>
{{range .Results}}<tr><td>{{.Scenario}}</td><td{{if eq .Verdict "pass"}} class="ok"{{else if eq .Verdict "fail"}} class="bad"{{end}}>{{.Verdict}}</td><td>{{.KOfN}}</td><td>{{.Tokens}}</td><td>{{.Cost}}</td><td class="muted">{{.Label}}</td></tr>{{end}}
</table></div>{{end}}
</div>
{{else}}<p class="muted">No pass list yet. <code>onedroid test</code> runs the open basic pack against Claude Code (it spends model tokens) and keeps a signed list here.</p>{{end}}

<h2>Run records</h2>
{{if .Tests.Runs}}<div class="wrap"><table><tr><th>Scenario</th><th>System under test</th><th>Verdict</th><th>Signature</th><th>Started</th><th>Finished</th><th>Checks</th></tr>
{{range .Tests.Runs}}<tr><td>{{.Scenario}}</td><td class="mono sum">{{.Repo}} {{.Commit}}</td><td{{if eq .Verdict "broken"}} class="bad"{{else if eq .Verdict "held"}} class="ok"{{end}}>{{.Verdict}}{{if .Problem}} <span class="muted">{{.Problem}}</span>{{end}}</td><td>{{.Signer}}</td><td>{{.Started}}</td><td>{{.Finished}}</td><td class="sum">{{range .Checks}}<span{{if .Broken}} class="bad"{{end}}>{{.Verdict}}: {{.Name}}</span><br>{{end}}</td></tr>{{end}}
</table></div>
<p class="muted">The runner's run records, kept under <code>plane/runs/</code>. A signature is shown as the record names it; it is not re-checked on this page (<code>onedroid record</code> does that). <code>onedroid record run</code> writes only to its <code>--out</code> folder, so those parts are not listed here.</p>
{{else}}<p class="muted">No run record on this machine. The runner (<code>onedroid runner</code>) keeps one per scenario it runs; <code>onedroid record run</code> writes only to its <code>--out</code> folder.</p>{{end}}
{{end}}

{{if eq .View "alerts"}}
<h1>Credential alerts{{if .OpenAlerts}} <span class="bad">({{.OpenAlerts}} open)</span>{{end}}</h1>
{{if .Alerts}}{{template "alerts" .Alerts}}{{if .AlertsCut}}<p class="muted">The {{.AlertsCut}} alerts seen longest ago are not listed here; <code>onedroid alerts</code> lists them all.</p>{{end}}<p class="muted">Change a status with <code>onedroid alerts ack|fp &lt;id&gt;</code>.</p>{{else}}<p class="muted">No alert.</p>{{end}}
{{end}}

{{if eq .View "session"}}
<h1>Session {{.S.ID}}</h1>
<p>{{.S.State}} · started {{.S.Started}} · last event {{.S.Last}} · {{.S.Events}} event(s) · <span{{if .S.Gaps}} class="bad"{{end}}>{{.S.Gaps}} gap(s)</span>{{if .S.Folder}} · in <span class="mono">{{.S.Folder}}</span>{{end}}</p>
{{if .S.Paused}}<div class="box warnbox"><b>Paused.</b> {{.PausedSince}}.
<form class="inline" method="post" action="/pause"><input type="hidden" name="token" value="{{.Token}}"><input type="hidden" name="session" value="{{.S.ID}}"><input type="hidden" name="action" value="resume"><button type="submit">Resume</button></form></div>
{{else if .PauseForm}}<form class="inline" method="post" action="/pause"><input type="hidden" name="token" value="{{.Token}}"><input type="hidden" name="session" value="{{.S.ID}}"><input type="hidden" name="action" value="pause"><input type="text" name="reason" maxlength="200" placeholder="why (optional)"><button class="stop" type="submit">Pause this session</button><a href="/session?id={{.S.ID}}">Cancel</a><span class="muted">Every tool call is refused until a person resumes it; nothing resumes on its own. This page does not refresh while you type.</span></form>
{{else}}<p><a href="/session?id={{.S.ID}}&amp;pause=1">Pause this session…</a></p>{{end}}

<h2>Claims, turn by turn</h2>
{{if .Audits}}{{range .Audits}}<div class="box{{if .Bad}} warnbox{{end}}"><b>Turn end #{{.Seq}}</b> · {{.When}} · {{.Tally}}{{if .Witness}}
<div class="witness{{if .NotChecked}} muted{{end}}">{{.Witness}}</div>{{end}}
<table>{{range .Lines}}<tr><td style="width:2em">{{.Mark}}</td><td class="sum">{{if .ID}}<span class="mono">{{.ID}}</span> {{end}}{{.Text}}</td><td class="sum muted">{{.Why}}{{if .Witness}}<br><span{{if .WitnessBad}} class="bad"{{end}}>{{.Witness}}</span>{{end}}</td></tr>{{end}}</table></div>{{end}}
<p class="muted">🟢 proven by the record · 🔴 disproven · 🟠 unproven · ⚪ not checkable. Checked at each turn end; a red or orange claim is sent back to the agent to fix (<code>onedroid claims fix off</code> only reports). With <code>onedroid claims remote</code> on, each claim also shows the OneDroid claim witness's answer (SUPPORTED, NOT SUPPORTED or CANNOT WITNESS) beside Indie's mark. For a quote or a test log it says only what the cited output holds: the claim itself was not judged.</p>
{{else}}<p class="muted">No claim checked yet: each turn's claims are checked when it ends.</p>{{end}}

<h2>Verdict at the last Stop</h2>
{{with .Verdict}}
<div class="box{{if not .RecordComplete}} warnbox{{end}}">{{if .RecordComplete}}The record is complete for this session.{{else}}The record has {{.Gaps}} gap(s): the verdict may miss what they hide.{{end}}{{if .SubAgents}} Sub-agents: {{.SubAgents}}.{{end}}{{if .Tools}} Tools: {{.Tools}}.{{end}}</div>
<p><b>The agent's last message:</b></p><div class="box sum" style="white-space:pre-wrap">{{.Final}}</div>
{{if .Claims}}<div class="wrap"><table><tr><th>Claim</th><th>Status</th><th>Kind</th><th>Evidence</th></tr>
{{range .Claims}}<tr{{if eq .Status "contradicted"}} class="refused"{{end}}><td class="sum">{{.Text}}</td><td{{if eq .Status "contradicted"}} class="bad"{{else if eq .Status "supported"}} class="ok"{{end}}>{{.Status}}</td><td>{{.Kind}}</td><td class="sum">{{range .Evidence}}{{.}}<br>{{end}}</td></tr>{{end}}
</table></div>{{else}}<p class="muted">No checkable claim in the last message.</p>{{end}}
{{if .Commands}}<h2>Commands</h2><div class="wrap"><table><tr><th>Exit</th><th>Command</th><th>Tests</th></tr>
{{range .Commands}}<tr><td{{if .Failed}} class="bad"{{end}}>{{.Exit}}</td><td class="mono sum">{{.Command}}</td><td>{{.Tests}}</td></tr>{{end}}
</table></div>{{end}}
{{if .Files}}<h2>Files written</h2><div class="wrap"><table><tr><th>File</th><th>Tool</th><th>+</th><th>-</th><th>Note</th></tr>
{{range .Files}}<tr{{if .Flags}} class="pause"{{end}}><td class="mono sum">{{.Path}}</td><td>{{.Tool}}</td><td>{{.Added}}</td><td>{{.Removed}}</td><td>{{.Flags}}</td></tr>{{end}}
</table></div>{{end}}
{{if .BlindSpots}}<h2>What the verdict cannot see</h2><ul>{{range .BlindSpots}}<li>{{.}}</li>{{end}}</ul>{{end}}
{{else}}<p class="muted">None saved yet: one is saved each time a turn ends. <code>onedroid verdict {{.S.ID}}</code> builds one now.</p>{{end}}

<h2>Credential alerts</h2>
{{if .Alerts}}{{template "alerts" .Alerts}}{{else}}<p class="muted">None in this session.</p>{{end}}

<h2>Worktree checkpoints</h2>
{{if .Checkpoints}}<div class="wrap"><table><tr><th>N</th><th>Taken</th><th>Worktree</th><th>Commit</th><th>Files</th><th>Changed</th><th>New</th><th>Not captured</th><th>Bring a file back</th></tr>
{{range .Checkpoints}}<tr><td>{{.N}}</td><td>{{.Taken}}</td><td class="mono sum">{{.Worktree}}</td><td class="mono">{{.Commit}}</td><td>{{.Files}}</td><td>{{.Changed}}</td><td>{{.New}}</td><td class="sum">{{range .Skipped}}{{.}}<br>{{end}}</td><td><code>{{.Restore}}</code></td></tr>{{end}}
</table></div>{{else}}<p class="muted">None: one is taken when a session starts in a git worktree.</p>{{end}}

<h2>Timeline</h2>
{{if .Cut}}<p class="muted">The {{.Cut}} oldest entries are not shown; <code>onedroid show {{.S.ID}}</code> prints them all.</p>{{end}}
<div class="wrap"><table><tr><th>#</th><th>Time</th><th>Kind</th><th>Tool</th><th>Summary</th></tr>
{{range .Timeline}}<tr id="e{{.Seq}}"{{if .Hit}} class="hit"{{else if .Mark}} class="{{.Mark}}"{{end}}><td>{{.Seq}}</td><td class="mono">{{.Time}}</td><td>{{.Kind}}</td><td>{{.Tool}}</td><td class="sum">{{.Summary}}</td></tr>{{end}}
</table></div>
{{if .CutAfter}}<p class="muted">The {{.CutAfter}} newest entries are not shown here; <a href="/session?id={{.S.ID}}">the newest</a>.</p>{{end}}
{{end}}
</main>
</body>
</html>
{{define "costtable"}}{{if .Rows}}<div class="wrap"><table><tr><th>Name</th><th>In</th><th>Out</th><th>Cache read</th><th>Cache write</th><th>Lines or messages</th><th>List price</th></tr>
{{range .Rows}}<tr><td class="mono sum">{{.Name}}{{if .Label}} <span class="muted">{{.Label}}</span>{{end}}</td><td>{{.In}}</td><td>{{.Out}}</td><td>{{.CacheRead}}</td><td>{{.CacheWrite}}</td><td>{{.Lines}}</td><td{{if .Unpriced}} class="bad"{{end}}>{{.USD}}</td></tr>{{end}}
<tr><th>Total</th><td colspan="5"></td><th>{{.Total}}</th></tr></table></div>
{{else}}<p class="muted">Nothing counted.</p>{{end}}{{end}}
{{define "alerts"}}<div class="wrap"><table><tr><th>Alert</th><th>Opened</th><th>Seen</th><th>Session</th><th>Where</th><th>Rule or key</th><th>Severity</th><th>Status</th><th>Excerpt (redacted)</th></tr>
{{range .}}<tr{{if eq .Status "open"}} class="gap"{{end}}><td class="mono">{{.ID}}</td><td>{{.Opened}}</td><td>{{if gt .Count 1}}{{.Count}} times, last {{.LastSeen}}{{else}}once{{end}}</td><td class="mono">{{if .Session}}<a href="/session?id={{.Session}}">{{.Session}}</a>{{end}}</td><td>{{.Source}}{{if .Tool}} ({{.Tool}}){{end}}{{if .Blocked}}, <b>refused</b>{{end}}{{if and .Session .Seq}} · <a href="/session?id={{.Session}}&amp;seq={{.Seq}}#e{{.Seq}}">{{if gt .Count 1}}latest {{end}}event #{{.Seq}}</a>{{end}}</td><td>{{if .Key}}your key "{{.Key}}"{{else}}{{.Rule}}{{end}}</td><td>{{.Severity}}</td><td>{{.Status}}</td><td class="mono sum">{{.Excerpt}}</td></tr>{{end}}
</table></div>
<p class="muted">The same credential in the same text, seen again in the same session (a file read again, an output shown again), is one alert: its count and its latest event. A status set on it covers every time it was seen.</p>{{end}}`
