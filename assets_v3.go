package assets

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
)

//go:embed product/v3 scripts/release-manifest-v3.txt
var v3 embed.FS

// skillHead accepts LF or CRLF, so a checkout that converted line endings
// still yields the skill's name and description.
var skillHead = regexp.MustCompile(`^---\r?\nname: ([^\r\n]+)\r?\ndescription: ([^\r\n]+)\r?\n---\r?\n`)

// PointerHosts are the hosts that find skills only in their own folder. Each
// gets a pointer to every skill, whose one copy lives in .agents/skills/, the
// folder Codex, Antigravity and Muse Code read themselves.
var PointerHosts = []string{".claude", ".cursor"}

// releasedV3 is a version the installers accept: 3.0.0, 3.0.0-rc.1 or a
// variant's 3.0.0-acme.2. A source build's 3.0.0-dev is none of them.
var releasedV3 = regexp.MustCompile(`^3\.\d+\.\d+(-[a-z]+\.\d+)?$`)

// variantVersion gives the template's version the label and counter of the
// variant CLI that holds it, because VERSION in the source carries only the
// base: 3.0.0 beside CLI 3.0.0-acme.2 is template 3.0.0-acme.2, the tag that
// fork published. Both products of a variant share one counter.
func variantVersion(version []byte, cli string) []byte {
	base := strings.TrimSpace(string(version))
	_, label, found := strings.Cut(cli, "-")
	name, _, _ := strings.Cut(label, ".")
	if !found || !releasedV3.MatchString(cli) || strings.Contains(base, "-") || slices.Contains(reservedLabels, name) {
		return version
	}
	return []byte(base + "-" + label + "\n")
}

// reservedLabels mark a candidate or a build, never a variant, as in
// scripts/release-version.sh.
var reservedLabels = []string{"alpha", "beta", "rc", "dev", "test", "pre", "preview", "snapshot"}

// V3Files resolves the v3 blank workspace from its manifest, adding a
// pointer to each skill for every host that reads skills only from its own
// folder.
//
// The workspace pins cli, the version of the CLI that writes it, so a release
// candidate pins itself and not a 3.0.0 nobody can install yet. A source build
// is no release, so it pins product/v3/CLI_VERSION.
func V3Files(cli string) (map[string][]byte, error) {
	manifest, err := v3.ReadFile("scripts/release-manifest-v3.txt")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for line := range strings.SplitSeq(string(manifest), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || !fs.ValidPath(fields[0]) || !fs.ValidPath(fields[1]) {
			return nil, fmt.Errorf("invalid v3 manifest line: %q", line)
		}
		if _, exists := files[fields[1]]; exists {
			return nil, fmt.Errorf("duplicate v3 path: %s", fields[1])
		}
		var data []byte
		if strings.HasPrefix(fields[0], "product/v3/") {
			data, err = v3.ReadFile(fields[0])
		} else {
			data, err = bundled.ReadFile(fields[0])
		}
		if err != nil {
			return nil, err
		}
		switch {
		case fields[0] == "product/v3/CLI_VERSION" && releasedV3.MatchString(cli):
			data = []byte(cli + "\n")
		case fields[0] == "product/v3/VERSION":
			// Once the repository releases 3.x, its own version file decides.
			if v, err := bundled.ReadFile("VERSION"); err == nil && strings.HasPrefix(string(v), "3.") {
				data = variantVersion(v, cli)
			}
		}
		files[fields[1]] = data
		if name, ok := strings.CutPrefix(fields[1], ".agents/skills/"); ok && strings.HasSuffix(name, "/SKILL.md") {
			skill := strings.TrimSuffix(name, "/SKILL.md")
			m := skillHead.FindSubmatch(data)
			if m == nil || string(m[1]) != skill {
				return nil, fmt.Errorf("%s: front matter must start with name: %s and a description", fields[0], skill)
			}
			pointer := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\nRead and follow the workspace skill at `.agents/skills/%s/SKILL.md`.\n", m[1], m[2], skill)
			for _, host := range PointerHosts {
				files[host+"/skills/"+skill+"/SKILL.md"] = []byte(pointer)
			}
		}
	}
	files[V3Manifest] = v3Manifest(files)
	return files, nil
}

// V3Manifest lists every shipped file with the SHA-256 it shipped with, so a
// later upgrade can tell a file nobody touched, which it replaces, from one the
// workspace edited, which it keeps.
const V3Manifest = ".context-circuit/MANIFEST"

// v3Own are files a workspace starts from and then owns, and the version files,
// which every upgrade moves. Neither is in the manifest.
var v3Own = map[string]bool{
	"workspace.yaml": true, "roles.yaml": true, ".gitignore": true, ".claude/settings.json": true,
	".context-circuit/VERSION": true, ".context-circuit/CLI_VERSION": true,
}

// V3Hash is a shipped file's hash. Line endings do not count, because a
// checkout on Windows may convert them.
func V3Hash(data []byte) string {
	sum := sha256.Sum256(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")))
	return hex.EncodeToString(sum[:])
}

func v3Manifest(files map[string][]byte) []byte {
	var b bytes.Buffer
	b.WriteString("# Files this template shipped, as they were. Written by the CLI; upgrade reads it.\n")
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if !v3Own[p] {
			fmt.Fprintf(&b, "%s  %s\n", V3Hash(files[p]), p)
		}
	}
	return b.Bytes()
}
