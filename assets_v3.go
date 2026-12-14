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

// V3Files resolves the v3 blank workspace from its manifest, adding a
// pointer to each skill for every host that discovers skills by folder.
func V3Files() (map[string][]byte, error) {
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
