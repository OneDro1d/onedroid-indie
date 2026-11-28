// SPDX-License-Identifier: Apache-2.0

package claimrecord

import (
	"strings"
	"testing"
	"time"
)

func checkPart(t *testing.T) RunPart {
	t.Helper()
	now := time.Date(2026, 11, 12, 3, 0, 0, 0, time.UTC)
	p, err := BuildRun(RunInput{
		Subject: RunSubject{ScenarioID: "B1", Repository: "github.com/example/service", Commit: "0874fa4838cc",
			EnvironmentName: "runner-laptop-1", RunnerID: "onedroid-laptop-1", MachineID: "laptop-1", StartedAt: now.Add(-time.Minute), FinishedAt: now},
		Scenario:    Artefact{Name: "B1.md", Data: []byte("# B1\n")},
		Environment: Artefact{Name: "environment.json", Data: []byte("{}\n")},
		Result:      Artefact{Name: "result.json", Data: []byte(`{"format":"onedroid-test-result/1","verdict":"pass","duration_ms":1,"checks":[{"name":"a","verdict":"held"}]}`)},
		Scope:       "At commit 0874fa48, B1 held once; a smoke test.",
		Locator:     Locator{HeldBy: "subject-org", Where: "runner laptop-1"},
		Recorder:    "test", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Review of plane #21: run.json fields outside the signature, edited after signing, were kept by the plane.
// RunMeta.Check refuses what BuildRun would not write, and ReadRunPart uses it.
func TestRunMetaCheckRefusesWhatBuildRunWouldNotWrite(t *testing.T) {
	if err := checkPart(t).Meta.Check(); err != nil {
		t.Fatalf("a part BuildRun wrote must pass: %v", err)
	}
	empty := ""
	cases := []struct {
		name string
		edit func(m *RunMeta)
		want string
	}{
		{"started after finished", func(m *RunMeta) { m.Subject.StartedAt = "2026-11-12T04:00:00Z" }, "after it finished"},
		{"environment name empty", func(m *RunMeta) { m.Subject.Environment.Name = "" }, "environment name"},
		{"runner id empty", func(m *RunMeta) { m.Subject.Runner.ID = "" }, "runner id"},
		{"machine id empty", func(m *RunMeta) { m.Subject.Runner.MachineID = "" }, "machine id"},
		{"held_by blob, where empty", func(m *RunMeta) { m.Locator.HeldBy = "blob"; m.Locator.Where = &empty }, "needs where"},
		{"held_by blob, where null", func(m *RunMeta) { m.Locator.HeldBy = "blob"; m.Locator.Where = nil }, "needs where"},
		{"held_by outside the vocabulary", func(m *RunMeta) { m.Locator.HeldBy = "cloud" }, "is not one of"},
		{"short commit", func(m *RunMeta) { m.Subject.SystemUnderTest.Commit = "0874fa" }, "shorter than seven"},
		{"time not RFC 3339", func(m *RunMeta) { m.Subject.FinishedAt = "yesterday" }, "RFC 3339"},
		{"another kind", func(m *RunMeta) { m.Subject.Kind = "web-page" }, "subject kind"},
		{"another format", func(m *RunMeta) { m.Format = "onedroid-run-part/0" }, "not a run part"},
	}
	for _, c := range cases {
		p := checkPart(t)
		c.edit(&p.Meta)
		if err := p.Meta.Check(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an error with %q, got %v", c.name, c.want, err)
		}
		files, _ := p.Files()
		if _, err := ReadRunPart(files); err == nil {
			t.Errorf("%s: ReadRunPart kept it", c.name)
		}
	}
}
