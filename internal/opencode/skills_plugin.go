package opencode

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// SkillsPluginFile locates the spov-skills plugin inside the sandbox.
// Like PluginFile, the path carries $HOME for the shell to expand.
//
// @decision(DL-263)
const SkillsPluginFile = PluginDir + "/spov-skills.js"

// resolvedSkillsPluginFile is SkillsPluginFile as the agent sees it.
//
// @decision(DL-263) @decision(DL-040)
const resolvedSkillsPluginFile = SandboxHome + "/.config/opencode/plugins/spov-skills.js"

const skillsConfigPlaceholder = "SPOV_SKILLS_CONFIG"

const skillsPluginHeredocMarker = "SPOV_SKILLS_EOF"

//go:embed plugin/spov-skills.js
var skillsPluginSource string

type skillsPluginConfig struct {
	Repos []skillsPluginRepo `json:"repos"`
}

type skillsPluginRepo struct {
	Dir  string `json:"dir"`
	Path string `json:"path"`
}

// wantsSkillsPlugin reports whether the launch needs spov-skills.js to
// surface sibling repository skills. Multi-repo sessions and
// workspace-landed jobs with cloned repositories enable it; single-repo
// interactive sessions (including explicit landing: . and unproxied
// single-repo launches) and single-repo sync jobs do not.
//
// @decision(DL-263)
func (e Entrypoint) wantsSkillsPlugin() bool {
	return len(e.Clones) > 1 || (e.Job != nil && len(e.Clones) > 0 && e.worksIn() == "")
}

// SkillsPluginSource returns the spov-skills.js source with the
// launch's non-landing cloned repositories injected.
//
// @decision(DL-263)
func (e Entrypoint) SkillsPluginSource() (string, error) {
	worksIn := e.worksIn()
	repos := make([]skillsPluginRepo, 0, len(e.Clones))
	for _, c := range e.Clones {
		if c.Dir == "" || c.Dir == worksIn {
			continue
		}
		repos = append(repos, skillsPluginRepo{
			Dir:  c.Dir,
			Path: path.Join(WorkspaceRoot, c.Dir),
		})
	}
	encoded, err := json.Marshal(skillsPluginConfig{Repos: repos})
	if err != nil {
		return "", fmt.Errorf("opencode: rendering skills plugin config: %w", err)
	}
	if !strings.Contains(skillsPluginSource, skillsConfigPlaceholder) {
		return "", fmt.Errorf("opencode: skills plugin source has no %s placeholder", skillsConfigPlaceholder)
	}
	return strings.Replace(skillsPluginSource, skillsConfigPlaceholder, string(encoded), 1), nil
}

// writeSkillsPlugin writes spov-skills.js into $HOME/.config/opencode/plugins/
// for multi-repo and workspace-landed job sessions.
//
// @decision(DL-263)
func (e Entrypoint) writeSkillsPlugin(b *strings.Builder) error {
	if !e.wantsSkillsPlugin() {
		return nil
	}
	source, err := e.SkillsPluginSource()
	if err != nil {
		return err
	}
	if strings.Contains(source, skillsPluginHeredocMarker) {
		return fmt.Errorf("opencode: skills plugin source contains the heredoc terminator %q", skillsPluginHeredocMarker)
	}
	fmt.Fprintf(b, "mkdir -p \"%s\"\n", PluginDir)
	fmt.Fprintf(b, "cat > \"%s\" <<'%s'\n", SkillsPluginFile, skillsPluginHeredocMarker)
	b.WriteString(source)
	if !strings.HasSuffix(source, "\n") {
		b.WriteString("\n")
	}
	fmt.Fprintf(b, "%s\n", skillsPluginHeredocMarker)
	return nil
}
