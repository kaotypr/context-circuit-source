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

func TestVariantVersion(t *testing.T) {
	for _, tt := range []struct{ version, cli, want string }{
		{"3.0.0\n", "3.0.0", "3.0.0\n"},
		{"3.0.0\n", "3.0.0-acme.2", "3.0.0-acme.2\n"},
		{"3.0.0\n", "3.0.1-acme.1", "3.0.0-acme.1\n"},
		{"3.0.0\n", "3.0.0-rc.1", "3.0.0\n"},
		{"3.0.0\n", "3.0.0-dev", "3.0.0\n"},
		{"3.0.0-rc.1\n", "3.0.0-rc.1", "3.0.0-rc.1\n"},
	} {
		if got := string(variantVersion([]byte(tt.version), tt.cli)); got != tt.want {
			t.Errorf("version %q with CLI %s: got %q, want %q", tt.version, tt.cli, got, tt.want)
		}
	}
}
