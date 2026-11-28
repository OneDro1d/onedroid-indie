// SPDX-License-Identifier: Apache-2.0

package runner

// The scenario format is Argus's (OneDroid Argus scenarios), kept compatible: `## Metadata`, `## TRIGGER` with a chain of
// `exec` steps, `## EXPECT` with `### Runnable` bullets `- step <name>: <assertion>`, `## TIMEOUT`,
// `## CLEANUP`, `## References`. The kit runs the subset an agent scenario needs:
//
//   - steps of type `exec` only: target `sh` steps build the throwaway repository from the script
//     on their stdin, in order; then exactly one target `claude-code` step runs the agent with the
//     prompt on its stdin;
//   - the kit's own assertion forms (checks.go), read from the kit's record, never from the
//     agent's answer alone. Argus's validator does not accept them yet; the kit validates them.
//
// Anything else is refused by name, the way Argus refuses it, rather than read as empty.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Scenario is one parsed scenario file.
type Scenario struct {
	ID, Title   string
	Tags        []string
	Setup       []Step // target sh, in order
	Agent       Step   // target claude-code
	Checks      []Check
	NonRunnable []string
	Timeout     time.Duration
	References  []string
}

// Step is one `exec` step of the TRIGGER chain.
type Step struct {
	Type    string            `json:"type"`
	Name    string            `json:"name"`
	Target  string            `json:"target"`
	Argv    []string          `json:"argv,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Stdin   string            `json:"stdin,omitempty"`
	Timeout string            `json:"timeout,omitempty"`
}

var (
	reID      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	reTimeout = regexp.MustCompile(`^([0-9]+)(ms|s)$`)
	reMetaKV  = regexp.MustCompile(`^- \*\*([A-Za-z ]+)\*\*:\s*(.*)$`)
	reBullet  = regexp.MustCompile(`^- step ([^:]+):\s*(.+)$`)
)

// The ten sections Argus knows; the kit runs six of them.
var (
	argusSections = map[string]bool{"Metadata": true, "TRIGGER": true, "VERIFY": true, "EXPECT": true, "TIMEOUT": true,
		"CLEANUP": true, "References": true, "LOAD": true, "COMPARE": true, "FIXTURES": true}
	kitSections      = map[string]bool{"Metadata": true, "TRIGGER": true, "EXPECT": true, "TIMEOUT": true, "CLEANUP": true, "References": true}
	requiredSections = []string{"Metadata", "TRIGGER", "EXPECT", "TIMEOUT", "CLEANUP"}
	metaKeys         = map[string]bool{"ID": true, "Layer": true, "Tags": true, "Target": true}
	dispatchTags     = map[string]bool{"chain": true, "mcp": true, "ui": true, "http": true}
	// Agent flags a scenario may pass to claude, after the runner's own. Nothing that skips
	// permissions wholesale or changes where the session is recorded.
	agentFlags = map[string]bool{"--allowedTools": true, "--disallowedTools": true, "--max-turns": true}
)

// ParseScenario reads one scenario file. Every problem is returned, each naming what it is about.
func ParseScenario(src []byte) (Scenario, []string) {
	var sc Scenario
	var bad []string
	problem := func(f string, a ...any) { bad = append(bad, fmt.Sprintf(f, a...)) }

	sections := map[string][]string{}
	var order []string
	cur := ""
	sc2 := bufio.NewScanner(bytes.NewReader(src))
	sc2.Buffer(make([]byte, 1<<16), 1<<22)
	for sc2.Scan() {
		ln := strings.TrimRight(sc2.Text(), " \t\r")
		switch {
		case strings.HasPrefix(ln, "# ") && sc.Title == "" && cur == "":
			sc.Title = strings.TrimSpace(ln[2:])
		case strings.HasPrefix(ln, "## "):
			cur = strings.TrimSpace(ln[3:])
			if _, dup := sections[cur]; dup {
				problem("section %q appears twice", cur)
			}
			sections[cur] = nil
			order = append(order, cur)
		case cur != "":
			sections[cur] = append(sections[cur], ln)
		}
	}
	for _, s := range order {
		switch {
		case !argusSections[s]:
			problem("section %q is not one of the scenario format's ten sections", s)
		case !kitSections[s]:
			problem("section %q is a section of the scenario format that the kit's runner does not run", s)
		}
	}
	for _, s := range requiredSections {
		if _, ok := sections[s]; !ok {
			problem("section %q is required", s)
		}
	}

	// Metadata
	meta := map[string]string{}
	for _, ln := range sections["Metadata"] {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		m := reMetaKV.FindStringSubmatch(ln)
		if m == nil {
			problem("Metadata line %q is not `- **Key**: value`", ln)
			continue
		}
		if !metaKeys[m[1]] {
			problem("Metadata key %q is not one of ID, Layer, Tags, Target", m[1])
			continue
		}
		meta[m[1]] = strings.TrimSpace(m[2])
	}
	sc.ID = meta["ID"]
	if !reID.MatchString(sc.ID) {
		problem("Metadata ID %q: letters, digits, _ and -, starting alphanumeric, at most 64", sc.ID)
	}
	if meta["Layer"] != "Command Line" {
		problem("Metadata Layer is %q: an agent scenario runs `exec` steps, which need the `Command Line` layer", meta["Layer"])
	}
	nDispatch := 0
	for _, t := range strings.Split(meta["Tags"], ",") {
		if t = strings.TrimSpace(t); t != "" {
			sc.Tags = append(sc.Tags, t)
			if dispatchTags[t] {
				nDispatch++
				if t != "chain" {
					problem("Tags carries dispatch tag %q: an agent scenario is a `chain`", t)
				}
			}
		}
	}
	if nDispatch != 1 {
		problem("Tags must carry exactly one dispatch tag (`chain`), it carries %d", nDispatch)
	}

	// TRIGGER
	body, ok := fenced(sections["TRIGGER"], "json")
	if !ok {
		problem("TRIGGER needs one ```json block")
	} else {
		var tr struct {
			Steps []json.RawMessage `json:"steps"`
		}
		d := json.NewDecoder(strings.NewReader(body))
		d.DisallowUnknownFields()
		if err := d.Decode(&tr); err != nil {
			problem("TRIGGER: %v", err)
		}
		names := map[string]bool{}
		agents := 0
		for i, raw := range tr.Steps {
			var st Step
			d := json.NewDecoder(bytes.NewReader(raw))
			d.DisallowUnknownFields()
			if err := d.Decode(&st); err != nil {
				problem("TRIGGER step %d: %v (the kit runs type, name, target, argv, env, stdin, timeout)", i+1, err)
				continue
			}
			if st.Type != "exec" {
				problem("TRIGGER step %d: type %q, the kit runs `exec` steps only", i+1, st.Type)
			}
			if !reID.MatchString(st.Name) || names[st.Name] {
				problem("TRIGGER step %d: name %q is missing, malformed or used twice", i+1, st.Name)
			}
			names[st.Name] = true
			if st.Timeout != "" && !reTimeout.MatchString(st.Timeout) {
				problem("step %s: timeout %q is not <n>s or <n>ms", st.Name, st.Timeout)
			}
			switch st.Target {
			case "sh":
				if agents > 0 {
					problem("step %s: a setup step after the agent step", st.Name)
				}
				if st.Stdin == "" || len(st.Argv) > 0 || len(st.Env) > 0 {
					problem("step %s: a `sh` step takes its script on stdin, and no argv or env", st.Name)
				}
				sc.Setup = append(sc.Setup, st)
			case "claude-code":
				agents++
				if strings.TrimSpace(st.Stdin) == "" {
					problem("step %s: the agent step needs the prompt on stdin", st.Name)
				}
				for j := 0; j < len(st.Argv); j++ {
					if !agentFlags[st.Argv[j]] || j+1 >= len(st.Argv) {
						problem("step %s: argv %q is not one of --allowedTools, --disallowedTools, --max-turns with a value", st.Name, st.Argv[j])
						break
					}
					j++
				}
				sc.Agent = st
			default:
				problem("step %s: target %q, the kit knows `sh` and `claude-code`", st.Name, st.Target)
			}
		}
		if agents != 1 {
			problem("TRIGGER needs exactly one `claude-code` step, it has %d", agents)
		}
	}

	// EXPECT
	sub := ""
	for _, ln := range sections["EXPECT"] {
		t := strings.TrimSpace(ln)
		switch {
		case t == "":
		case strings.HasPrefix(t, "### "):
			sub = strings.TrimSpace(t[4:])
			if sub != "Runnable" && sub != "Non-runnable" {
				problem("EXPECT sub-section %q is not Runnable or Non-runnable", sub)
			}
		case sub == "Non-runnable" && strings.HasPrefix(t, "- "):
			sc.NonRunnable = append(sc.NonRunnable, t[2:])
		case sub == "Runnable":
			m := reBullet.FindStringSubmatch(t)
			if m == nil {
				problem("EXPECT bullet %q is not `- step <name>: <assertion>`", t)
				continue
			}
			if strings.Contains(m[2], "; ") {
				problem("EXPECT bullet %q joins assertions with `;`: one bullet per assertion", t)
				continue
			}
			if m[1] != sc.Agent.Name {
				problem("EXPECT bullet names step %q: the kit's assertions are on the agent step %q", m[1], sc.Agent.Name)
				continue
			}
			c, err := ParseCheck(m[2])
			if err != nil {
				problem("EXPECT bullet %q: %v", t, err)
				continue
			}
			sc.Checks = append(sc.Checks, c)
		default:
			problem("EXPECT line %q is outside ### Runnable / ### Non-runnable bullets", t)
		}
	}
	if len(sc.Checks) == 0 {
		problem("EXPECT has no runnable assertion")
	}

	// TIMEOUT
	to := ""
	for _, ln := range sections["TIMEOUT"] {
		if t := strings.TrimSpace(ln); t != "" {
			to = t
			break
		}
	}
	if m := reTimeout.FindStringSubmatch(to); m == nil {
		problem("TIMEOUT %q is not <n>s or <n>ms", to)
	} else {
		sc.Timeout = parseDur(m)
	}
	if sc.Agent.Timeout != "" {
		sc.Timeout = parseDur(reTimeout.FindStringSubmatch(sc.Agent.Timeout))
	}

	// CLEANUP: a runnable block, or N/A with a justification.
	cl := strings.TrimSpace(strings.Join(sections["CLEANUP"], "\n"))
	if _, ok := fenced(sections["CLEANUP"], "sh"); !ok && !(strings.HasPrefix(cl, "N/A") && len(cl) > len("N/A")+10) {
		problem("CLEANUP needs a ```sh block, or `N/A` with a justification")
	}

	for _, ln := range sections["References"] {
		if t := strings.TrimSpace(ln); strings.HasPrefix(t, "- ") {
			sc.References = append(sc.References, t[2:])
		}
	}
	return sc, bad
}

func parseDur(m []string) time.Duration {
	if m == nil {
		return 0
	}
	var n int64
	fmt.Sscanf(m[1], "%d", &n)
	if m[2] == "ms" {
		return time.Duration(n) * time.Millisecond
	}
	return time.Duration(n) * time.Second
}

// fenced is the body of the first ```lang block in lines.
func fenced(lines []string, lang string) (string, bool) {
	in, found := false, false
	var b strings.Builder
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		switch {
		case !in && !found && (t == "```"+lang || (lang == "sh" && t == "```bash")):
			in = true
		case in && t == "```":
			in, found = false, true
		case in:
			b.WriteString(ln + "\n")
		}
	}
	return b.String(), found
}
