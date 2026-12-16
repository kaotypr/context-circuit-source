package assets

import "testing"

func TestSkillHeadAcceptsCRLF(t *testing.T) {
	for name, data := range map[string]string{
		"lf":   "---\nname: cc-ask\ndescription: Ask the workspace\n---\n\nBody\n",
		"crlf": "---\r\nname: cc-ask\r\ndescription: Ask the workspace\r\n---\r\n\r\nBody\r\n",
	} {
		m := skillHead.FindStringSubmatch(data)
		if m == nil || m[1] != "cc-ask" || m[2] != "Ask the workspace" {
			t.Errorf("%s: got %q", name, m)
		}
	}
}
