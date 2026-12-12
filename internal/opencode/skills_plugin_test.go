package opencode

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// @decision(DL-263)

func TestEntrypointWritesSkillsPluginByMode(t *testing.T) {
	tests := []struct {
		name      string
		entry     Entrypoint
		wantWrite bool
		wantDirs  []string
		omitDirs  []string
	}{
		{
			name: "multi-repo interactive at workspace",
			entry: Entrypoint{
				Port: DefaultPort,
				Clones: []Clone{
					{URL: "https://example.com/a.git", Dir: "api"},
					{URL: "https://example.com/b.git", Dir: "web"},
				},
			},
			wantWrite: true,
			wantDirs:  []string{`"dir":"api"`, `"dir":"web"`},
		},
		{
			name: "multi-repo interactive landed in one repo",
			entry: Entrypoint{
				Port:    DefaultPort,
				Landing: "api",
				Clones: []Clone{
					{URL: "https://example.com/a.git", Dir: "api"},
					{URL: "https://example.com/b.git", Dir: "web"},
				},
			},
			wantWrite: true,
			wantDirs:  []string{`"dir":"web"`},
			omitDirs:  []string{`"dir":"api"`},
		},
		{
			name: "workspace-landed job with one clone",
			entry: Entrypoint{
				Port:   DefaultPort,
				Clones: []Clone{{URL: "https://example.com/a.git", Dir: "api"}},
				Job:    &Plugin{Kind: "report", Goal: "check"},
			},
			wantWrite: true,
			wantDirs:  []string{`"dir":"api"`},
		},
		{
			name: "multi-repo snapshot resume still writes plugin",
			entry: Entrypoint{
				Port:   DefaultPort,
				Resume: ResumeSnapshot,
				Clones: []Clone{
					{URL: "https://example.com/a.git", Dir: "api"},
					{URL: "https://example.com/b.git", Dir: "web"},
				},
			},
			wantWrite: true,
			wantDirs:  []string{`"dir":"api"`, `"dir":"web"`},
		},
		{
			name: "single-repo interactive landed in repo",
			entry: Entrypoint{
				Port:    DefaultPort,
				Landing: "api",
				Clones:  []Clone{{URL: "https://example.com/a.git", Dir: "api"}},
			},
			wantWrite: false,
		},
		{
			name: "single-repo interactive at workspace (landing . or unproxied)",
			entry: Entrypoint{
				Port:   DefaultPort,
				Clones: []Clone{{URL: "https://example.com/a.git", Dir: "api"}},
			},
			wantWrite: false,
		},
		{
			name: "single-repo sync job working inside repo",
			entry: Entrypoint{
				Port:    DefaultPort,
				Landing: "api",
				Clones:  []Clone{{URL: "https://example.com/a.git", Dir: "api"}},
				Job:     &Plugin{Kind: "sync", Goal: "work"},
			},
			wantWrite: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			script, err := tt.entry.Script()
			if err != nil {
				t.Fatal(err)
			}
			has := strings.Contains(script, SkillsPluginFile)
			if has != tt.wantWrite {
				t.Fatalf("writes %s = %v, want %v", SkillsPluginFile, has, tt.wantWrite)
			}
			if !tt.wantWrite {
				return
			}
			pluginAt := strings.Index(script, "spov-skills.js")
			execAt := strings.Index(script, "exec ")
			if pluginAt < 0 || execAt < 0 || pluginAt >= execAt {
				t.Fatalf("skills plugin not written before exec (%d vs %d)", pluginAt, execAt)
			}
			for _, want := range tt.wantDirs {
				if !strings.Contains(script, want) {
					t.Errorf("script missing %s", want)
				}
			}
			for _, omit := range tt.omitDirs {
				if strings.Contains(script, omit) {
					t.Errorf("script unexpectedly contains %s", omit)
				}
			}
		})
	}
}

func TestSkillsPluginImportsNoOpenCodePackage(t *testing.T) {
	e := Entrypoint{
		Clones: []Clone{
			{URL: "https://example.com/a.git", Dir: "a"},
			{URL: "https://example.com/b.git", Dir: "b"},
		},
	}
	source, err := e.SkillsPluginSource()
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range []string{"@opencode/plugin", "@opencode-ai/plugin"} {
		if strings.Contains(source, pkg) {
			t.Errorf("the plugin imports %s", pkg)
		}
	}
	for _, line := range strings.Split(source, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "import ") && !strings.Contains(trimmed, "await import(") {
			continue
		}
		if !strings.Contains(trimmed, "node:") {
			t.Errorf("the plugin imports something other than a node built-in: %q", trimmed)
		}
	}
}

func TestSkillsPluginIsDeniedInJobPermissions(t *testing.T) {
	p := PermissionsForKind("pr")
	if !slices.Contains(p.Deny, resolvedSkillsPluginFile) {
		t.Errorf("resolvedSkillsPluginFile %q is not in job deny patterns: %v", resolvedSkillsPluginFile, p.Deny)
	}
}

func TestSkillsPluginEscapesConfigAndRejectsHeredocTerminator(t *testing.T) {
	e := Entrypoint{
		Clones: []Clone{
			{URL: "https://example.com/a.git", Dir: "a\u2028<script>"},
			{URL: "https://example.com/b.git", Dir: "b"},
		},
	}
	source, err := e.SkillsPluginSource()
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(source, '\u2028') || strings.Contains(source, "<script>") {
		t.Errorf("rendered plugin did not escape JS line terminator or angle bracket")
	}

	bad := Entrypoint{
		Clones: []Clone{
			{URL: "https://example.com/a.git", Dir: skillsPluginHeredocMarker},
			{URL: "https://example.com/b.git", Dir: "b"},
		},
	}
	var b strings.Builder
	// Force raw match check via direct placeholder substitution in skillsPluginSource.
	orig := skillsPluginSource
	skillsPluginSource = orig + "\n" + skillsPluginHeredocMarker
	defer func() { skillsPluginSource = orig }()
	if err := bad.writeSkillsPlugin(&b); err == nil {
		t.Error("expected error when skills plugin source contains heredoc terminator")
	}
}

type recordedSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
	Content     string `json:"content"`
	Autoinvoke  *bool  `json:"autoinvoke"`
}

func driveSkillsPlugin(t *testing.T, workRoot, location string, repos []string, initial []string, afterAction string) []recordedSkill {
	t.Helper()
	return driveSkillsPluginWithHome(t, t.TempDir(), workRoot, location, repos, initial, afterAction)
}

// driveSkillsPluginWithHome runs the plugin with HOME set to home, so no
// skill of the machine running the test is read as a global one.
func driveSkillsPluginWithHome(t *testing.T, home, workRoot, location string, repos []string, initial []string, afterAction string) []recordedSkill {
	t.Helper()
	runtime := jsRuntime(t)

	cfgRepos := make([]skillsPluginRepo, 0, len(repos))
	for _, d := range repos {
		cfgRepos = append(cfgRepos, skillsPluginRepo{Dir: d, Path: filepath.Join(workRoot, d)})
	}
	encoded, err := json.Marshal(skillsPluginConfig{Repos: cfgRepos})
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(skillsPluginSource, skillsConfigPlaceholder, string(encoded), 1)
	initJSON, err := json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	locJSON, err := json.Marshal(location)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	pluginPath := filepath.Join(dir, "spov-skills.mjs")
	if err := os.WriteFile(pluginPath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}

	harness := `
import plugin from ` + jsonString(t, pluginPath) + `;

const base = ` + string(initJSON) + `.map((id) => ({ id, name: id, path: "builtin", content: "" }));
let transformFn = null;
let lastSkills = [];
const runTransform = () => {
  const list = base.map((s) => ({ ...s }));
  const editor = {
    list: () => list,
    get: (id) => list.find((s) => s.id === id),
    add: (sk) => list.push(sk),
    update: () => {},
    remove: () => {},
  };
  if (transformFn) transformFn(editor);
  lastSkills = list.filter((s) => s.path !== "builtin");
};

const ctx = {
  location: { directory: ` + string(locJSON) + ` },
  skill: {
    async transform(fn) {
      transformFn = fn;
      runTransform();
      return { dispose: async () => {} };
    },
    async reload() {
      runTransform();
    },
  },
};

const cleanup = await plugin.setup(ctx);
` + afterAction + `
if (typeof cleanup === "function") cleanup();
process.stdout.write(JSON.stringify(lastSkills));
`
	harnessPath := filepath.Join(dir, "run.mjs")
	if err := os.WriteFile(harnessPath, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(runtime, harnessPath)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running skills plugin: %v\n%s", err, out)
	}
	var got []recordedSkill
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decoding plugin output %q: %v", out, err)
	}
	return got
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSkillsPluginDiscoveryPrecedenceAndDisambiguation(t *testing.T) {
	ws := t.TempDir()
	// repo-a:
	// - .claude/skills/deploy/SKILL.md (overridden by .opencode/skills/deploy/SKILL.md in repo-a)
	// - .agents/skills/dld-lookup/SKILL.md (unique across repos -> bare id)
	// - .opencode/skill/flat.md (flat markdown file at root)
	// - .opencode/skills/deep/a/b/c/d/e/nested/SKILL.md (depth 6, kept)
	// - .opencode/skills/deep/a/b/c/d/e/f/too-deep/SKILL.md (depth 7, skipped)
	// - .opencode/skills/report/SKILL.md (collides with builtin -> repo-a:report)
	// - .opencode/skills/review/SKILL.md (collides with editor.list() -> repo-a:review)
	// - .opencode/skills/.hidden/SKILL.md & node_modules/pkg/SKILL.md (skipped)
	writeTestFile(t, filepath.Join(ws, "repo-a/.claude/skills/deploy/SKILL.md"), "---\nname: Old Deploy\ndescription: Old\n---\nOLD")
	writeTestFile(t, filepath.Join(ws, "repo-a/.opencode/skills/deploy/SKILL.md"), "---\nname: Deploy A\ndescription: Deploy A\n---\nDEPLOY-A")
	writeTestFile(t, filepath.Join(ws, "repo-a/.agents/skills/dld-lookup/SKILL.md"), "---\nname: DLD Lookup\ndescription: Lookup\n---\nDLD-BODY")
	writeTestFile(t, filepath.Join(ws, "repo-a/.opencode/skill/flat.md"), "---\ndescription: Flat skill\n---\nFLAT")
	writeTestFile(t, filepath.Join(ws, "repo-a/.opencode/skills/deep/a/b/c/d/e/nested/SKILL.md"), "---\ndescription: Nested\n---\nNESTED")
	writeTestFile(t, filepath.Join(ws, "repo-a/.opencode/skills/deep/a/b/c/d/e/f/too-deep/SKILL.md"), "---\ndescription: Too deep\n---\nDEEP")
	writeTestFile(t, filepath.Join(ws, "repo-a/.opencode/skills/report/SKILL.md"), "---\ndescription: Repo report\n---\nREPORT-A")
	writeTestFile(t, filepath.Join(ws, "repo-a/.opencode/skills/review/SKILL.md"), "---\ndescription: Repo review\n---\nREVIEW-A")
	writeTestFile(t, filepath.Join(ws, "repo-a/.opencode/skills/.hidden/SKILL.md"), "HIDDEN")
	writeTestFile(t, filepath.Join(ws, "repo-a/.opencode/skills/node_modules/pkg/SKILL.md"), "NM")
	// Skill directory stops recursion inside itself.
	writeTestFile(t, filepath.Join(ws, "repo-a/.agents/skills/dld-lookup/sub/ignored/SKILL.md"), "IGNORED")
	// Symlinked skill dir is skipped.
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "SKILL.md"), "SECRET")
	if err := os.Symlink(outside, filepath.Join(ws, "repo-a/.opencode/skills/sym")); err != nil {
		t.Fatal(err)
	}

	// repo-b:
	// - .claude/skills/deploy/SKILL.md (collides with repo-a -> repo-b:deploy)
	// - .opencode/skills/lint/SKILL.md (unique, tests frontmatter autoinvoke precedence)
	writeTestFile(t, filepath.Join(ws, "repo-b/.claude/skills/deploy/SKILL.md"), "---\nname: Deploy B\ndescription: |\n  Deploy\n  service B\n---\nDEPLOY-B")
	writeTestFile(t, filepath.Join(ws, "repo-b/.opencode/skills/lint/SKILL.md"), "---\ndisable-model-invocation: true\nmetadata:\n  opencode/autoinvoke: true\n---\nLINT")
	writeTestFile(t, filepath.Join(ws, "repo-b/.opencode/skills/hidden-auto/SKILL.md"), "---\ndisable-model-invocation: true\n---\nHIDDEN-AUTO")
	// Oversized file > 64 KiB skipped.
	writeTestFile(t, filepath.Join(ws, "repo-b/.opencode/skills/huge/SKILL.md"), strings.Repeat("x", 65*1024))

	got := driveSkillsPlugin(t, ws, ws, []string{"repo-a", "repo-b"}, []string{"opencode", "report", "review"}, "")
	byID := map[string]recordedSkill{}
	for _, s := range got {
		byID[s.ID] = s
	}

	wantPresent := []string{"repo-a:deploy", "repo-b:deploy", "dld-lookup", "flat", "nested", "repo-a:report", "repo-a:review", "lint", "hidden-auto"}
	for _, id := range wantPresent {
		if _, ok := byID[id]; !ok {
			t.Errorf("missing skill %q; got %v", id, keysOf(byID))
		}
	}
	for _, id := range []string{"deploy", "too-deep", ".hidden", "pkg", "ignored", "sym", "huge", "report", "review"} {
		if _, ok := byID[id]; ok {
			t.Errorf("unexpected skill %q in %v", id, keysOf(byID))
		}
	}

	if byID["repo-a:deploy"].Name != "repo-a:Deploy A" || byID["repo-a:deploy"].Content != "DEPLOY-A" {
		t.Errorf("repo-a:deploy = %+v, want intra-repo .opencode/skills override with prefixed name", byID["repo-a:deploy"])
	}
	if byID["repo-b:deploy"].Name != "repo-b:Deploy B" || byID["repo-b:deploy"].Description != "Deploy service B" {
		t.Errorf("repo-b:deploy = %+v", byID["repo-b:deploy"])
	}
	if byID["dld-lookup"].Name != "DLD Lookup" {
		t.Errorf("dld-lookup name = %q, want DLD Lookup", byID["dld-lookup"].Name)
	}
	if byID["lint"].Autoinvoke == nil || !*byID["lint"].Autoinvoke {
		t.Errorf("lint autoinvoke = %v, want true (metadata.opencode/autoinvoke overrides disable-model-invocation)", byID["lint"].Autoinvoke)
	}
	if byID["hidden-auto"].Autoinvoke == nil || *byID["hidden-auto"].Autoinvoke {
		t.Errorf("hidden-auto autoinvoke = %v, want false", byID["hidden-auto"].Autoinvoke)
	}
}

func TestSkillsPluginSkipsLocationRepoAndReloadsOnEdit(t *testing.T) {
	ws := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "repo-a/.opencode/skills/shared/SKILL.md"), "A")
	writeTestFile(t, filepath.Join(ws, "repo-b/.opencode/skills/shared/SKILL.md"), "B")

	// When location is inside repo-a, repo-a is skipped and repo-b's "shared"
	// only collides if editor.list() already carries "shared".
	got := driveSkillsPlugin(t, ws, filepath.Join(ws, "repo-a/sub"), []string{"repo-a", "repo-b"}, []string{"opencode", "shared"}, "")
	if len(got) != 1 || got[0].ID != "repo-b:shared" {
		t.Fatalf("got %+v, want single repo-b:shared", got)
	}

	// Live watch triggers reload on file edit.
	target := filepath.Join(ws, "repo-b/.opencode/skills/shared/SKILL.md")
	after := `
await import("node:fs").then((fs) => fs.writeFileSync(` + jsonString(t, target) + `, "---\ndescription: Updated B\n---\nB2"));
await new Promise((r) => setTimeout(r, 450));
`
	reloaded := driveSkillsPlugin(t, ws, ws, []string{"repo-a", "repo-b"}, []string{"opencode"}, after)
	var b2 recordedSkill
	for _, s := range reloaded {
		if s.ID == "repo-b:shared" {
			b2 = s
		}
	}
	if b2.Content != "B2" || b2.Description != "Updated B" {
		t.Errorf("after live edit, repo-b:shared = %+v, want Updated B / B2", b2)
	}
}

// OpenCode 2.4.4 runs the transform before it has added the location's
// own skills, so editor.list() holds only its built-ins there. A sibling's
// skill that shares an id with one of the location's, or with a global
// one, must still be prefixed, or OpenCode's copy replaces it under the
// bare id. The entrypoint leaves the landed repository out of the config.
//
// @decision(DL-263)
func TestSkillsPluginPrefixesWhatOpenCodeFindsItself(t *testing.T) {
	ws := t.TempDir()
	home := t.TempDir()
	writeTestFile(t, filepath.Join(ws, "landed/.claude/skills/shared/SKILL.md"), "LANDED")
	writeTestFile(t, filepath.Join(ws, "landed/.claude/skills/landed-only/SKILL.md"), "LANDED-ONLY")
	writeTestFile(t, filepath.Join(ws, ".agents/skills/above/SKILL.md"), "ABOVE")
	writeTestFile(t, filepath.Join(home, ".claude/skills/global/SKILL.md"), "GLOBAL")
	writeTestFile(t, filepath.Join(ws, "sibling/.agents/skills/shared/SKILL.md"), "SIBLING")
	writeTestFile(t, filepath.Join(ws, "sibling/.agents/skills/above/SKILL.md"), "SIBLING-ABOVE")
	writeTestFile(t, filepath.Join(ws, "sibling/.agents/skills/global/SKILL.md"), "SIBLING-GLOBAL")
	writeTestFile(t, filepath.Join(ws, "sibling/.agents/skills/sibling-only/SKILL.md"), "SIBLING-ONLY")

	got := driveSkillsPluginWithHome(t, home, ws, filepath.Join(ws, "landed"), []string{"sibling"}, []string{"opencode", "report"}, "")
	byID := map[string]recordedSkill{}
	for _, s := range got {
		byID[s.ID] = s
	}
	for _, id := range []string{"sibling:shared", "sibling:above", "sibling:global", "sibling-only"} {
		if _, ok := byID[id]; !ok {
			t.Errorf("missing %q; got %v", id, keysOf(byID))
		}
	}
	for _, id := range []string{"shared", "above", "global", "landed-only", "sibling:sibling-only"} {
		if _, ok := byID[id]; ok {
			t.Errorf("the plugin registered %q, which is OpenCode's own or needs no prefix; got %v", id, keysOf(byID))
		}
	}
	if byID["sibling:shared"].Content != "SIBLING" {
		t.Errorf("sibling:shared = %+v", byID["sibling:shared"])
	}
}

func keysOf(m map[string]recordedSkill) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
