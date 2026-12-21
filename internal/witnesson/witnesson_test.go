// SPDX-License-Identifier: Apache-2.0

package witnesson

import (
	"encoding/json"
	"testing"
)

var repo = RepoInfo{DefaultBranch: "main", CurrentBranch: "feature", Tags: map[string]bool{"v0.7.0": true, "v0.6.0": true}}

func onMain() RepoInfo {
	r := repo
	r.CurrentBranch = "main"
	return r
}

func TestBashKind(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		repo RepoInfo
		kind Kind
		pre  string // the matched prefix; "" means do not check
	}{
		{"gh release create", `gh release create v0.7.0 --notes x`, repo, KindRelease, "gh release create v0.7.0"},
		{"gh release list is not one", `gh release list`, repo, KindNone, ""},
		{"gh pr create", `gh pr create --title x --body y`, repo, KindPR, "gh pr create"},
		{"gh pr merge", `gh pr merge 12 --squash`, repo, KindPR, "gh pr merge 12"},
		{"gh pr view is not one", `gh pr view 12`, repo, KindNone, ""},
		{"npm publish", `npm publish --access public`, repo, KindRelease, "npm publish"},
		{"goreleaser release", `goreleaser release --clean`, repo, KindRelease, "goreleaser release"},
		{"kubectl apply", `kubectl apply -f x.yaml`, repo, KindDeploy, "kubectl apply"},
		{"kubectl with a namespace flag first", `kubectl -n prod apply -f x.yaml`, repo, KindDeploy, "kubectl apply"},
		{"kubectl create", `kubectl create deployment x --image y`, repo, KindDeploy, ""},
		{"kubectl set image", `kubectl set image deploy/x c=y`, repo, KindDeploy, ""},
		{"kubectl rollout restart", `kubectl rollout restart deploy/x`, repo, KindDeploy, ""},
		{"kubectl rollout status is not one", `kubectl rollout status deploy/x`, repo, KindNone, ""},
		{"kubectl get is not one", `kubectl get pods`, repo, KindNone, ""},
		{"helm install", `helm install r ./chart`, repo, KindDeploy, ""},
		{"helm upgrade", `helm upgrade --install r ./chart`, repo, KindDeploy, ""},
		{"helm template is not one", `helm template r ./chart`, repo, KindNone, ""},
		{"docker push", `docker push reg/x:1`, repo, KindDeploy, ""},
		{"docker build is not one", `docker build -t x .`, repo, KindNone, ""},
		{"buildctl push=true", `buildctl build --frontend dockerfile.v0 --output type=image,name=r/x,push=true`, repo, KindDeploy, ""},
		{"buildctl without push", `buildctl build --output type=image,name=r/x,push=false`, repo, KindNone, ""},
		{"doctl create-deployment", `doctl apps create-deployment abc`, repo, KindDeploy, ""},
		{"az deploy", `az webapp deploy --name x`, repo, KindDeploy, ""},
		{"az group list is not one", `az group list`, repo, KindNone, ""},
		{"az deploy after options", `az webapp deploy --subscription s --name x --src-path app.zip`, repo, KindDeploy, ""},
		{"az functionapp deploy", `az functionapp deploy -g rg -n f --src-path f.zip`, repo, KindDeploy, ""},
		{"az: deploy as an option's value is not one", `az storage blob upload --name deploy --file x`, repo, KindNone, ""},
		{"az: deploy as a later argument is not one", `az storage blob upload -c c -n n -f deploy`, repo, KindNone, ""},
		{"az: deploy in a value is not one", `az vm run-command invoke --scripts deploy`, repo, KindNone, ""},
		{"az deployment group create", `az deployment group create -g rg --template-file main.bicep`, repo, KindDeploy, ""},
		{"az deployment sub create", `az deployment sub create -l westeurope -f main.bicep`, repo, KindDeploy, ""},
		{"az deployment group what-if is not one", `az deployment group what-if -g rg -f main.bicep`, repo, KindNone, ""},
		{"az deployment group list is not one", `az deployment group list -g rg`, repo, KindNone, ""},
		{"az deployment: create as a value is not one", `az deployment group show -g rg -n create`, repo, KindNone, ""},
		{"az webapp up", `az webapp up --name x --runtime PYTHON:3.12`, repo, KindDeploy, ""},
		{"az webapp list is not one", `az webapp list`, repo, KindNone, ""},
		{"az deployment create --what-if is a preview", `az deployment group create -g rg -f main.bicep --what-if`, repo, KindNone, ""},
		{"az deployment create -w is a preview", `az deployment sub create -l westeurope -f main.bicep -w`, repo, KindNone, ""},
		{"az deployment create --confirm-with-what-if deploys", `az deployment group create -g rg -f main.bicep --confirm-with-what-if`, repo, KindDeploy, ""},
		{"az deployment create -c deploys", `az deployment group create -g rg -f main.bicep -c`, repo, KindDeploy, ""},
		{"az webapp up --dryrun is a preview", `az webapp up -n x --dryrun`, repo, KindNone, ""},

		{"sudo wrapper", `sudo gh release create v1`, repo, KindRelease, ""},
		{"env wrapper", `env FOO=1 gh release create v1`, repo, KindRelease, ""},
		{"timeout wrapper", `timeout 30 kubectl apply -f x`, repo, KindDeploy, ""},
		{"nice wrapper", `nice -n 5 npm publish`, repo, KindRelease, ""},
		{"assignment before", `GH_TOKEN=x gh pr create`, repo, KindPR, ""},
		{"absolute path to program", `/usr/bin/gh release create v1`, repo, KindRelease, ""},
		{"bash -c", `bash -c "gh release create v1"`, repo, KindRelease, ""},

		{"and compound", `go test ./... && gh release create v1`, repo, KindRelease, ""},
		{"semicolon compound", `echo a; kubectl apply -f x`, repo, KindDeploy, ""},
		{"pipe compound", `echo y | gh pr merge 3`, repo, KindPR, ""},
		{"compound with nothing", `ls && echo hi | wc -l`, repo, KindNone, ""},
		{"quoted text is not a command", `echo "gh release create v1"`, repo, KindNone, ""},

		{"push origin main from a feature branch", `git push origin main`, repo, KindRelease, "git push origin main"},
		{"push HEAD:main", `git push origin HEAD:main`, repo, KindRelease, ""},
		{"push x:refs/heads/main", `git push origin x:refs/heads/main`, repo, KindRelease, ""},
		{"push +main", `git push origin +main`, repo, KindRelease, ""},
		{"push --force main", `git push --force origin main`, repo, KindRelease, ""},
		{"git -C dir push", `git -C /tmp/x push origin main`, repo, KindRelease, ""},
		{"push with no refspec on main", `git push`, onMain(), KindRelease, ""},
		{"push origin with no refspec on main", `git push origin`, onMain(), KindRelease, ""},
		{"push -u origin on main", `git push -u origin`, onMain(), KindRelease, ""},
		{"push with no refspec on a feature branch", `git push`, repo, KindNone, ""},
		{"push -u origin feature", `git push -u origin feature`, repo, KindNone, ""},
		{"push feature while on main", `git push origin feature`, onMain(), KindNone, ""},
		{"push HEAD:feature", `git push origin HEAD:feature`, onMain(), KindNone, ""},
		{"push HEAD while on main", `git push origin HEAD`, onMain(), KindRelease, ""},
		{"push main:feature", `git push origin main:feature`, repo, KindNone, ""},
		{"push :main deletes", `git push origin :main`, repo, KindNone, ""},
		{"push --delete main", `git push origin --delete main`, repo, KindNone, ""},
		{"push --dry-run main", `git push --dry-run origin main`, repo, KindNone, ""},
		{"push --tags", `git push --tags`, repo, KindRelease, ""},
		{"push origin --tags on a feature branch", `git push origin --tags`, repo, KindRelease, ""},
		{"push a known tag", `git push origin v0.7.0`, repo, KindRelease, ""},
		{"push refs/tags/x", `git push origin refs/tags/v9`, repo, KindRelease, ""},
		{"push tag x", `git push origin tag v0.7.0`, repo, KindRelease, ""},
		{"push an unknown name is a branch", `git push origin v9.9.9`, repo, KindNone, ""},
		{"push a destination from a variable", `git push origin $BRANCH`, onMain(), KindNone, ""},
		{"push a refspec with a variable destination", `git push origin HEAD:$B`, repo, KindNone, ""},
		{"push a braced variable", `git push origin ${B}`, repo, KindNone, ""},
		{"push --push-option does not eat the remote", `git push -o ci.skip origin main`, repo, KindRelease, ""},
		{"push several refspecs, one counts", `git push origin feature main`, repo, KindRelease, ""},
		{"push --all", `git push --all origin`, repo, KindRelease, ""},
		{"git push inside a compound", `git add . && git commit -m x && git push origin main`, repo, KindRelease, ""},
		{"git status is not one", `git status`, onMain(), KindNone, ""},
		{"git pull is not one", `git pull origin main`, repo, KindNone, ""},
		{"push with a url keeps no url in the prefix", `git push https://tok@host/x.git main`, repo, KindRelease, "git push <url> main"},
		{"default branch master", `git push origin master`, RepoInfo{DefaultBranch: "master", CurrentBranch: "x"}, KindRelease, ""},
		{"no default branch known, nothing counts as default", `git push origin main`, RepoInfo{CurrentBranch: "x"}, KindNone, ""},

		{"empty", ``, repo, KindNone, ""},
		{"script is not recognised", `./deploy.sh`, repo, KindNone, ""},
		{"variable command is not recognised", `$CMD release create`, repo, KindNone, ""},
		{"redirect is not recognised", `cat > notes.md`, repo, KindNone, ""},
	}
	for _, c := range cases {
		kind, pre := BashKind(c.cmd, c.repo)
		if kind != c.kind {
			t.Errorf("%s: %q: kind %q, want %q", c.name, c.cmd, kind, c.kind)
		}
		if c.pre != "" && pre != c.pre {
			t.Errorf("%s: %q: prefix %q, want %q", c.name, c.cmd, pre, c.pre)
		}
		if kind == KindNone && pre != "" {
			t.Errorf("%s: %q: no kind but prefix %q", c.name, c.cmd, pre)
		}
	}
}

func in(file string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"file_path": file})
	return b
}

func TestToolKind(t *testing.T) {
	cases := []struct {
		name  string
		tool  string
		input json.RawMessage
		kind  Kind
	}{
		{"write md", "Write", in("/r/README.md"), KindDoc},
		{"edit mdx", "Edit", in("/r/a/b.mdx"), KindDoc},
		{"multiedit rst", "MultiEdit", in("x.rst"), KindDoc},
		{"adoc", "Write", in("x.adoc"), KindDoc},
		{"docx", "Write", in("x.docx"), KindDoc},
		{"upper case ending", "Write", in("X.MD"), KindDoc},
		{"under docs", "Write", in("/r/docs/plan.txt"), KindDoc},
		{"under a nested docs", "Write", in("/r/pkg/docs/a/plan.txt"), KindDoc},
		{"a file named docs is not a folder", "Write", in("/r/docs"), KindNone},
		{"go file", "Write", in("/r/main.go"), KindNone},
		{"mddocs folder is not docs", "Write", in("/r/mddocs/a.txt"), KindNone},
		{"no path", "Write", json.RawMessage(`{}`), KindNone},
		{"bad json", "Write", json.RawMessage(`{`), KindNone},
		{"case variant of the key still counts", "Write", json.RawMessage(`{"File_Path":"a.md"}`), KindDoc},
		{"read is not a write", "Read", in("/r/README.md"), KindNone},

		{"NOTES.md", "Write", in("/x/NOTES.md"), KindNone},
		{"CLAUDE.md", "Edit", in("CLAUDE.md"), KindNone},
		{"AGENTS.md", "Write", in("/a/b/AGENTS.md"), KindNone},
		{"MEMORY.md", "Write", in("/a/MEMORY.md"), KindNone},
		{"NOTES.md in docs", "Write", in("/r/docs/NOTES.md"), KindNone},
		{"under .claude", "Write", in("/r/.claude/context/FINDINGS.md"), KindNone},
		{"under memory", "Write", in("/u/memory/x.md"), KindNone},
		{"under handoffs", "Write", in("/n/handoffs/2026-12-21-x.md"), KindNone},
		{"similar name is a document", "Write", in("/r/MY_NOTES.md"), KindDoc},
		{"windows separators", "Write", in(`C:\r\.claude\x.md`), KindNone},

		{"mcp publish", "mcp__x__publish_package", json.RawMessage(`{}`), KindRelease},
		{"mcp release camel", "mcp__x__createRelease", json.RawMessage(`{}`), KindRelease},
		{"mcp publish_version is a document", "mcp__claude-artifacts__publish_version", json.RawMessage(`{}`), KindDoc},
		{"mcp unpublish is not publish", "mcp__x__unpublish_page", json.RawMessage(`{}`), KindNone},
		{"server name with release does not count", "mcp__release-bot__list_things", json.RawMessage(`{}`), KindNone},
		{"mcp pull request create", "mcp__gh__create_pull_request", json.RawMessage(`{}`), KindPR},
		{"mcp pull request merge", "mcp__gh__merge_pull_request", json.RawMessage(`{}`), KindPR},
		{"mcp pull request list", "mcp__gh__list_pull_requests", json.RawMessage(`{}`), KindNone},
		{"engram_write", "mcp__onedroid__engram-prod__engram_write", json.RawMessage(`{}`), KindDoc},
		{"engram_update", "mcp__onedroid__engram_update", json.RawMessage(`{}`), KindDoc},
		{"confluence create", "mcp__onedroid__confluence_create_page", json.RawMessage(`{}`), KindDoc},
		{"confluence update", "mcp__onedroid__confluence_update_page", json.RawMessage(`{}`), KindDoc},
		{"engram_search", "mcp__onedroid__engram_search", json.RawMessage(`{}`), KindNone},
		{"Bash is not a tool kind", "Bash", json.RawMessage(`{"command":"gh release create v1"}`), KindNone},
	}
	for _, c := range cases {
		if got := ToolKind(c.tool, c.input); got != c.kind {
			t.Errorf("%s: %s %s: kind %q, want %q", c.name, c.tool, c.input, got, c.kind)
		}
	}
}

func TestOwnFiles(t *testing.T) {
	cfg := Config{ClaimsFile: "/w/out/claims.md", Home: "/home/u/.onedroid"}
	cases := []struct {
		name string
		path string
		want Kind
	}{
		{"the claims file", "/w/out/claims.md", KindNone},
		{"the claims file, unclean path", "/w/out/../out/claims.md", KindNone},
		{"another file beside it", "/w/out/other.md", KindDoc},
		{"a file in Indie's home", "/home/u/.onedroid/claims/x.md", KindNone},
		{"Indie's home itself as a prefix of another folder", "/home/u/.onedroid2/x.md", KindDoc},
	}
	for _, c := range cases {
		if got := cfg.ToolKind("Write", in(c.path)); got != c.want {
			t.Errorf("%s: %s: %q, want %q", c.name, c.path, got, c.want)
		}
	}
	if !cfg.WorkingFile("/x/NOTES.md") || cfg.WorkingFile("/x/README.md") {
		t.Error("WorkingFile disagrees with the exclusions")
	}
}

func TestExtra(t *testing.T) {
	cases := []struct {
		name string
		x    Extra
		bash string
		tool string
		in   json.RawMessage
		want Kind
	}{
		{"add a command", Extra{AddCommands: []Rule{{"./deploy.sh", KindDeploy}}}, "./deploy.sh prod", "", nil, KindDeploy},
		{"add a command with a gap", Extra{AddCommands: []Rule{{"terraform ... apply", KindDeploy}}}, "terraform -chdir=x apply", "", nil, KindDeploy},
		{"a gap's word as an option value is not one", Extra{AddCommands: []Rule{{"terraform ... apply", KindDeploy}}}, "terraform plan -target apply", "", nil, KindNone},
		{"added command, other words do not match", Extra{AddCommands: []Rule{{"terraform apply", KindDeploy}}}, "terraform plan", "", nil, KindNone},
		{"remove a built-in command", Extra{RemoveCommands: []string{"kubectl apply"}}, "kubectl apply -f x", "", nil, KindNone},
		{"remove leaves the others", Extra{RemoveCommands: []string{"kubectl apply"}}, "kubectl create ns x", "", nil, KindDeploy},
		{"remove git push", Extra{RemoveCommands: []string{"git push"}}, "git push origin main", "", nil, KindNone},
		{"add a tool name", Extra{AddTools: []Rule{{"mcp__x__send_newsletter", KindRelease}}}, "", "mcp__x__send_newsletter", nil, KindRelease},
		{"add a tool word", Extra{AddTools: []Rule{{"ship", KindRelease}}}, "", "mcp__x__ship_it", nil, KindRelease},
		{"remove the publish word", Extra{RemoveTools: []string{"publish"}}, "", "mcp__x__publish_package", nil, KindNone},
		{"remove a document tool", Extra{RemoveTools: []string{"engram_write"}}, "", "mcp__a__engram_write", nil, KindNone},
		{"add a document ending", Extra{AddPaths: []string{".txt"}}, "", "Write", in("/r/a.txt"), KindDoc},
		{"add a document folder", Extra{AddPaths: []string{"specs/"}}, "", "Write", in("/r/specs/a.yaml"), KindDoc},
		{"add a document file name", Extra{AddPaths: []string{"CHANGELOG"}}, "", "Write", in("/r/CHANGELOG"), KindDoc},
		{"remove .md", Extra{RemovePaths: []string{".md"}}, "", "Write", in("/r/a.md"), KindNone},
		{"remove docs/", Extra{RemovePaths: []string{"docs/"}}, "", "Write", in("/r/docs/a.txt"), KindNone},
		{"add an excluded file", Extra{AddExcluded: []string{"TODO.md"}}, "", "Write", in("/r/TODO.md"), KindNone},
		{"add an excluded folder", Extra{AddExcluded: []string{"scratch/"}}, "", "Write", in("/r/docs/scratch/a.md"), KindNone},
		{"remove an exclusion", Extra{RemoveExcluded: []string{"NOTES.md"}}, "", "Write", in("/r/NOTES.md"), KindDoc},
		{"remove a folder exclusion", Extra{RemoveExcluded: []string{"handoffs/"}}, "", "Write", in("/r/handoffs/a.md"), KindDoc},
		{"an added path never beats an exclusion", Extra{AddPaths: []string{".claude/"}}, "", "Write", in("/r/.claude/a.md"), KindNone},
	}
	for _, c := range cases {
		cfg := Config{Extra: c.x}
		var got Kind
		if c.bash != "" {
			got, _ = cfg.BashKind(c.bash, repo)
		} else {
			got = cfg.ToolKind(c.tool, c.in)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
