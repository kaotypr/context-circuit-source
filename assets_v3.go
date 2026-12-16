package assets

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
)

//go:embed product/v3 scripts/release-manifest-v3.txt
var v3 embed.FS

// skillHead accepts LF or CRLF, so a checkout that converted line endings
// still yields the skill's name and description.
var skillHead = regexp.MustCompile(`^---\r?\nname: ([^\r\n]+)\r?\ndescription: ([^\r\n]+)\r?\n---\r?\n`)

// releasedV3 is a version the installers accept: 3.0.0, 3.0.0-rc.1 or a
// variant's 3.0.0-acme.2. A source build's 3.0.0-dev is none of them.
var releasedV3 = regexp.MustCompile(`^3\.\d+\.\d+(-[a-z]+\.\d+)?$`)

// V3Files resolves the v3 blank workspace from its manifest, adding a
// pointer to each skill for every host that discovers skills by folder.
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
				data = v
			}
		}
		files[fields[1]] = data
		if name, ok := strings.CutPrefix(fields[1], ".cc/skills/"); ok && strings.HasSuffix(name, "/SKILL.md") {
			skill := strings.TrimSuffix(name, "/SKILL.md")
			m := skillHead.FindSubmatch(data)
			if m == nil || string(m[1]) != skill {
				return nil, fmt.Errorf("%s: front matter must start with name: %s and a description", fields[0], skill)
			}
			pointer := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\nRead and follow the workspace skill at `.cc/skills/%s/SKILL.md`.\n", m[1], m[2], skill)
			for _, host := range []string{".claude", ".agents", ".cursor"} {
				files[host+"/skills/"+skill+"/SKILL.md"] = []byte(pointer)
			}
		}
	}
	return files, nil
}
